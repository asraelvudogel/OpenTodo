package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdministration(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"LOG_LEVEL": "INFO", "GOTIFY_URL": "https://private-gotify.example", "GOTIFY_TOKEN": "secret", "NTFY_URL": "https://private-ntfy.example", "NTFY_TOPIC": "private-topic", "NTFY_TOKEN": "secret", "NTFY_ERROR_AFTER": "4", "WEBDAV_PASSWORD": "secret"}
	a := &Admin{Dir: dir, User: "admin", Password: "a very long random password", Env: func(k string) string { return env[k] }}
	h := a.Handler()
	req := func(method, path, body string, auth, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if auth {
			r.SetBasicAuth(a.User, a.Password)
		}
		if csrf {
			r.Header.Set("X-Bridge-Request", "1")
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("expected %d, got %d: %s", status, w.Code, w.Body.String())
		}
	}
	check(req("GET", "/", "", false, false), 401)
	check(req("GET", "/api/history", "", false, false), 401)
	w := req("GET", "/", "", true, false)
	check(w, 200)
	if !strings.Contains(w.Body.String(), "TaskNotes Bridge") || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing UI or security header")
	}
	check(req("POST", "/api/action", `{"action":"sync"}`, true, false), 403)
	if exists(a.path("admin-request.json")) {
		t.Fatal("unauthorized mutation")
	}
	r := httptest.NewRequest("POST", "/api/action", strings.NewReader(`{"action":"sync"}`))
	r.SetBasicAuth(a.User, a.Password)
	r.Header.Set("X-Bridge-Request", "1")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	check(w, 403)
	w = req("GET", "/api/settings", "", true, false)
	check(w, 200)
	var conf map[string]setting
	if json.Unmarshal(w.Body.Bytes(), &conf) != nil || !conf["LOG_LEVEL"].Locked || conf["LOG_LEVEL"].Value != "INFO" || conf["ARCHIVE_MAX_COUNT"].Locked {
		t.Fatal("ENV precedence")
	}
	check(req("PUT", "/api/settings", `{"LOG_LEVEL":"DEBUG"}`, true, true), 409)
	check(req("PUT", "/api/settings", `{"ARCHIVE_MAX_COUNT":"-1"}`, true, true), 400)
	check(req("PUT", "/api/settings", `{"GOTIFY_TOKEN":"new secret"}`, true, true), 400)
	check(req("PUT", "/api/settings", `{"NTFY_TOKEN":"new secret"}`, true, true), 400)
	check(req("PUT", "/api/settings", `{"NTFY_TOPIC":"new topic"}`, true, true), 400)
	check(req("PUT", "/api/settings", `{"NTFY_ERROR_AFTER":"2"}`, true, true), 409)
	check(req("PUT", "/api/settings", `{"NTFY_LOG_LEVEL":"invalid"}`, true, true), 400)
	check(req("PUT", "/api/settings", `{"NTFY_LOG_LEVEL":"DEBUG","NTFY_NOTIFY_UNCHANGED":"true"}`, true, true), 200)
	check(req("PUT", "/api/settings", `{"ARCHIVE_MAX_COUNT":"150","GOTIFY_LOG_LEVEL":"DEBUG"}`, true, true), 200)
	w = req("GET", "/api/settings", "", true, false)
	check(w, 200)
	if !strings.Contains(w.Body.String(), `"value":"150"`) {
		t.Fatal("settings not persisted")
	}
	check(req("POST", "/api/action", `{"action":"pause"}`, true, true), 202)
	if !exists(a.path("admin-paused.json")) {
		t.Fatal("pause not persisted")
	}
	check(req("POST", "/api/action", `{"action":"dry-run"}`, true, true), 202)
	check(req("POST", "/api/action", `{"action":"sync"}`, true, true), 409)
	check(req("POST", "/api/action", `{"action":"resume"}`, true, true), 202)
	if exists(a.path("admin-paused.json")) {
		t.Fatal("resume failed")
	}
	if err := os.WriteFile(a.path("health.json"), []byte(`{"reason":"ok","server_version":"1.26.0","compatibility_key":"secret","some_token":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	w = req("GET", "/api/status", "", true, false)
	check(w, 200)
	if strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "private-gotify") || strings.Contains(w.Body.String(), "private-ntfy") || strings.Contains(w.Body.String(), "private-topic") {
		t.Fatal("secrets leaked")
	}
	if !strings.Contains(w.Body.String(), `"ntfy_configured":true`) || !strings.Contains(w.Body.String(), `"version":"0.2.2"`) {
		t.Fatal("ntfy configuration or version missing")
	}
	if err := os.Mkdir(a.path("history"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.path("history"), "2026-12-25.jsonl"), []byte("{\"cursor\":1}\n{\"cursor\":2}\npartial"), 0600); err != nil {
		t.Fatal(err)
	}
	w = req("GET", "/api/history?limit=1", "", true, false)
	check(w, 200)
	if !strings.Contains(w.Body.String(), `"cursor":2`) {
		t.Fatal("history is not newest first")
	}
	check(req("GET", "/pending.json", "", true, false), http.StatusNotFound)
}
