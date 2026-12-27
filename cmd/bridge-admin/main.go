// The bridge admin service is deliberately separate from the OpenTodo server.
// It never reads raw task state, configuration secrets, or pending journals.
package main

import (
	"bufio"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed index.html app.css app.js
var assets embed.FS

type setting struct {
	Default string `json:"default"`
	Label   string `json:"label"`
	Type    string `json:"type"`
	Min     int    `json:"min,omitempty"`
	Max     int    `json:"max,omitempty"`
	Value   string `json:"value"`
	Locked  bool   `json:"locked"`
}

var settings = map[string]setting{
	"SYNC_INTERVAL_SECONDS":         {Default: "30", Label: "Sync-Intervall (Sekunden)", Type: "integer", Min: 5, Max: 86400},
	"TASKNOTES_DRY_RUN":             {Default: "true", Label: "Dauerhafter Dry-Run", Type: "boolean"},
	"TASKNOTES_MAX_DELETES":         {Default: "0", Label: "Max. unbestätigte aktive Entfernungen", Type: "integer", Min: 0, Max: 20000},
	"DELETE_PROTECTION": {Default: "false", Label: "Schutz vor endgültigen Löschungen", Type: "boolean"},
	"DELETE_MAX_COUNT": {Default: "50", Label: "Max. endgültige Löschungen (Anzahl)", Type: "integer", Min: 0, Max: 20000},
	"DELETE_MAX_PERCENT": {Default: "50", Label: "Max. endgültige Löschungen (%)", Type: "integer", Min: 0, Max: 100},
	"ARCHIVE_WARN_COUNT":            {Default: "10", Label: "Archivierungswarnung (Anzahl)", Type: "integer", Min: 0, Max: 20000},
	"ARCHIVE_WARN_PERCENT":          {Default: "20", Label: "Archivierungswarnung (%)", Type: "integer", Min: 0, Max: 100},
	"ARCHIVE_MAX_COUNT":             {Default: "100", Label: "Archivierungsgrenze (Anzahl)", Type: "integer", Min: 0, Max: 20000},
	"ARCHIVE_MAX_PERCENT":           {Default: "80", Label: "Archivierungsgrenze (%)", Type: "integer", Min: 0, Max: 100},
	"LOG_LEVEL":                     {Default: "INFO", Label: "Docker Log-Level", Type: "level"},
	"LOG_INCLUDE_TASK_TITLES":       {Default: "false", Label: "Docker: Aufgabentitel", Type: "boolean"},
	"LOG_INCLUDE_FIELD_CHANGES":     {Default: "false", Label: "Docker: Feldnamen", Type: "boolean"},
	"GOTIFY_LOG_LEVEL":              {Default: "WARNING", Label: "Gotify Log-Level", Type: "level"},
	"GOTIFY_NOTIFY_UNCHANGED":       {Default: "false", Label: "Gotify: unveränderte Syncs", Type: "boolean"},
	"GOTIFY_INCLUDE_TASK_TITLES":    {Default: "false", Label: "Gotify: Aufgabentitel", Type: "boolean"},
	"GOTIFY_INCLUDE_FIELD_CHANGES":  {Default: "false", Label: "Gotify: Feldnamen", Type: "boolean"},
	"GOTIFY_ERROR_AFTER":            {Default: "3", Label: "Fehlerbenachrichtigung nach Versuchen", Type: "integer", Min: 1, Max: 999999},
	"GOTIFY_REMINDER_SECONDS":       {Default: "3600", Label: "Gotify Erinnerungsintervall (Sekunden; 0 = aus)", Type: "integer", Min: 0, Max: 8640000},
	"NTFY_LOG_LEVEL":                {Default: "WARNING", Label: "ntfy Log-Level", Type: "level"},
	"NTFY_NOTIFY_UNCHANGED":         {Default: "false", Label: "ntfy: unveränderte Syncs", Type: "boolean"},
	"NTFY_INCLUDE_TASK_TITLES":      {Default: "false", Label: "ntfy: Aufgabentitel", Type: "boolean"},
	"NTFY_INCLUDE_FIELD_CHANGES":    {Default: "false", Label: "ntfy: Feldnamen", Type: "boolean"},
	"NTFY_ERROR_AFTER":              {Default: "3", Label: "ntfy: Fehlerbenachrichtigung nach Versuchen", Type: "integer", Min: 1, Max: 999999},
	"NTFY_REMINDER_SECONDS":         {Default: "3600", Label: "ntfy Erinnerungsintervall (Sekunden; 0 = aus)", Type: "integer", Min: 0, Max: 8640000},
	"HISTORY_RETENTION_DAYS":        {Default: "30", Label: "Verlauf aufbewahren (Tage)", Type: "integer", Min: 1, Max: 365},
	"HISTORY_INCLUDE_TASK_TITLES":   {Default: "true", Label: "Verlauf: Aufgabentitel speichern", Type: "boolean"},
	"HISTORY_INCLUDE_FIELD_CHANGES": {Default: "true", Label: "Verlauf: Feldnamen speichern", Type: "boolean"},
}

type Admin struct {
	Dir, User, Password string
	Env                 func(string) string
	mu                  sync.Mutex
}

func (a *Admin) path(name string) string { return filepath.Join(a.Dir, name) }
func readJSON(path string, target any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 2<<20))
	if err = dec.Decode(target); err != nil {
		return err
	}
	var extra any
	if err = dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("invalid trailing data")
	}
	return nil
}
func atomicJSON(path string, value any, exclusive bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".admin-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(value); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if exclusive {
		return os.Link(f.Name(), path)
	}
	return os.Rename(f.Name(), path)
}
func exists(path string) bool { _, err := os.Stat(path); return err == nil }
func jsonReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, msg string) {
	jsonReply(w, status, map[string]string{"error": msg})
}
func (a *Admin) saved() (map[string]string, error) {
	values := map[string]string{}
	err := readJSON(a.path("admin-settings.json"), &values)
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil || values == nil {
		return nil, errors.New("invalid saved settings")
	}
	for key, v := range values {
		s, ok := settings[key]
		if !ok || !valid(s, v) {
			return nil, errors.New("invalid saved settings")
		}
	}
	return values, nil
}
func valid(s setting, v string) bool {
	switch s.Type {
	case "boolean":
		return v == "true" || v == "false"
	case "level":
		return v == "ERROR" || v == "WARNING" || v == "INFO" || v == "DEBUG" || v == "TRACE"
	case "integer":
		n, err := strconv.Atoi(v)
		return err == nil && strconv.Itoa(n) == v && n >= s.Min && n <= s.Max
	}
	return false
}
func (a *Admin) effective(values map[string]string) map[string]setting {
	res := map[string]setting{}
	for key, s := range settings {
		s.Value = s.Default
		if v, ok := values[key]; ok {
			s.Value = v
		}
		if env := a.Env(key); env != "" {
			s.Value = env
			s.Locked = true
		}
		res[key] = s
	}
	return res
}
func (a *Admin) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		u, p, ok := r.BasicAuth()
		uh, ph := sha256.Sum256([]byte(u)), sha256.Sum256([]byte(p))
		wantU, wantP := sha256.Sum256([]byte(a.User)), sha256.Sum256([]byte(a.Password))
		if !ok || subtle.ConstantTimeCompare(uh[:], wantU[:])&subtle.ConstantTimeCompare(ph[:], wantP[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="TaskNotes Bridge", charset="UTF-8"`)
			fail(w, 401, "Authentication required")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			// A cross-origin page cannot set the custom header without a CORS
			// preflight; no CORS is offered. Reject browser cross-site metadata too.
			if r.Header.Get("X-Bridge-Request") != "1" || strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") || strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
				fail(w, 403, "Same-origin JSON request required")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 16384)
		}
		next(w, r)
	}
}
func (a *Admin) handleSettings(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	values, err := a.saved()
	if err != nil {
		fail(w, 500, "Saved settings invalid; review the data directory")
		return
	}
	if r.Method == "GET" {
		jsonReply(w, 200, a.effective(values))
		return
	}
	if r.Method != "PUT" {
		fail(w, 405, "Method not allowed")
		return
	}
	var update map[string]string
	if err = json.NewDecoder(r.Body).Decode(&update); err != nil || update == nil {
		fail(w, 400, "Invalid settings")
		return
	}
	for key, v := range update {
		s, ok := settings[key]
		if !ok || !valid(s, v) {
			fail(w, 400, "Invalid setting: "+key)
			return
		}
		if a.Env(key) != "" {
			fail(w, 409, "ENV-controlled setting: "+key)
			return
		}
		values[key] = v
	}
	if err = atomicJSON(a.path("admin-settings.json"), values, false); err != nil {
		fail(w, 500, "Unable to save settings")
		return
	}
	jsonReply(w, 200, a.effective(values))
}
func (a *Admin) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		fail(w, 405, "Method not allowed")
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		fail(w, 400, "Invalid command")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var err error
	switch req.Action {
	case "pause":
		err = atomicJSON(a.path("admin-paused.json"), map[string]bool{"paused": true}, false)
	case "resume":
		err = os.Remove(a.path("admin-paused.json"))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	case "sync", "dry-run", "test":
		err = atomicJSON(a.path("admin-request.json"), map[string]any{"action": req.Action, "requested_at": time.Now().Unix()}, true)
	default:
		fail(w, 400, "Unknown command")
		return
	}
	if errors.Is(err, os.ErrExist) {
		fail(w, 409, "A command is already queued")
		return
	}
	if err != nil {
		fail(w, 500, "Unable to queue command")
		return
	}
	jsonReply(w, 202, map[string]string{"status": "accepted", "action": req.Action})
}

// Allowlist the health object; never expose identity hashes or raw paths.
func safeObject(path string, keys []string) map[string]any {
	result := map[string]any{}
	var raw map[string]any
	if readJSON(path, &raw) != nil {
		return result
	}
	for _, k := range keys {
		if v, ok := raw[k]; ok {
			result[k] = v
		}
	}
	return result
}
func (a *Admin) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		fail(w, 405, "Method not allowed")
		return
	}
	health := safeObject(a.path("health.json"), []string{"reason", "quarantined", "mode", "last_attempt", "last_success", "last_real_sync", "consecutive_failures", "conflicts", "warnings", "locked_mutations", "pending_mutations", "next_retry_at", "compatibility", "compatibility_detail", "server_version", "compatibility_mode"})
	jsonReply(w, 200, map[string]any{"version": "0.3.0", "health_max_age": a.Env("HEALTH_MAX_AGE_SECONDS"), "profile": "default", "storage": a.Env("BRIDGE_STORAGE"), "health": health, "paused": exists(a.path("admin-paused.json")), "queued": safeObject(a.path("admin-request.json"), []string{"action", "requested_at"}), "running": safeObject(a.path("admin-running.json"), []string{"action", "started"}), "connections": safeObject(a.path("admin-test.json"), []string{"time", "opentodo", "webdav", "storage", "gotify", "ntfy"}), "gotify_configured": a.Env("GOTIFY_URL") != "", "ntfy_configured": a.Env("NTFY_URL") != "", "latest": safeObject(a.path("last-cycle.json"), []string{"started", "finished", "duration_seconds", "reason", "mode", "success", "tasks", "tracked", "created", "updated", "archived", "removed", "written", "conflicts", "warnings", "quarantined", "cursor", "archive_warning", "directions", "changes", "change_count", "level"})})
}

// Only known date-named files are read; latest first, with bounded output.
func (a *Admin) history(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		fail(w, 405, "Method not allowed")
		return
	}
	limit := 100
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 250 {
		limit = n
	}
	dir := a.path("history")
	files, _ := os.ReadDir(dir)
	sort.Slice(files, func(i, j int) bool { return files[i].Name() > files[j].Name() })
	result := []json.RawMessage{}
	totalBytes := 0
	for _, f := range files {
		if len(result) >= limit {
			break
		}
		name := f.Name()
		if !f.Type().IsRegular() || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		if _, err := time.Parse("2006-01-02", strings.TrimSuffix(name, ".jsonl")); err != nil {
			continue
		}
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		// Per-day files capped by scheduler. Keep only the most recent records.
		ring := make([]json.RawMessage, 0, limit)
		s := bufio.NewScanner(io.LimitReader(file, 17<<20))
		s.Buffer(make([]byte, 4096), 512<<10)
		for s.Scan() {
			b := s.Bytes()
			if !json.Valid(b) {
				continue
			}
			if len(ring) == limit {
				copy(ring, ring[1:])
				ring = ring[:limit-1]
			}
			ring = append(ring, append(json.RawMessage{}, b...))
		}
		file.Close()
		for i := len(ring) - 1; i >= 0 && len(result) < limit; i-- {
			if totalBytes+len(ring[i]) > 4<<20 {
				jsonReply(w, 200, result)
				return
			}
			totalBytes += len(ring[i])
			result = append(result, ring[i])
		}
	}
	jsonReply(w, 200, result)
}
func (a *Admin) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", a.auth(a.status))
	mux.HandleFunc("/api/history", a.auth(a.history))
	mux.HandleFunc("/api/settings", a.auth(a.handleSettings))
	mux.HandleFunc("/api/action", a.auth(a.handleAction))
	for _, name := range []string{"index.html", "app.css", "app.js"} {
		path := "/" + name
		if name == "index.html" {
			path = "/"
		}
		mux.HandleFunc(path, a.auth(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" {
				fail(w, 405, "Method not allowed")
				return
			}
			mime := map[string]string{"index.html": "text/html; charset=utf-8", "app.css": "text/css; charset=utf-8", "app.js": "text/javascript; charset=utf-8"}
			w.Header().Set("Content-Type", mime[name])
			b, _ := assets.ReadFile(name)
			_, _ = w.Write(b)
		}))
	}
	return mux
}
func main() {
	pass := os.Getenv("BRIDGE_WEB_PASSWORD")
	if file := os.Getenv("BRIDGE_WEB_PASSWORD_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			log.Fatal("Admin password file unavailable")
		}
		pass = strings.TrimRight(string(b), "\r\n")
	}
	if len(pass) < 16 {
		log.Fatal("Admin requires a password of at least 16 characters")
	}
	user := os.Getenv("BRIDGE_WEB_USERNAME")
	if user == "" {
		user = "admin"
	}
	dir := os.Getenv("BRIDGE_ADMIN_DATA_DIR")
	if dir == "" {
		dir = "/data/bridge"
	}
	addr := os.Getenv("BRIDGE_WEB_LISTEN")
	if addr == "" {
		addr = ":8081"
	}
	a := &Admin{Dir: dir, User: user, Password: pass, Env: os.Getenv}
	srv := http.Server{Addr: addr, Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	fmt.Println("TaskNotes Bridge: admin interface enabled")
	log.Fatal(srv.ListenAndServe())
}
