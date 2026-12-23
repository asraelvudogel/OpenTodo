package vault

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDAVQuarantineKeepsTaskAndUnrelatedSync(t *testing.T) {
	d := &testDAV{files: map[string]davFile{}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	f := &fake{log: append(task("hold", "Held", "", nil), task("other", "Other", "", nil)...)}
	opt := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC, MaxDeletes: 5}}
	run := func() *Report {
		t.Helper()
		r, err := SyncDAV(context.Background(), opt)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	run()
	good := d.files["Held.md"]
	other := d.files["Other.md"]
	bad := []byte("---\nstatus: offen\ntags: [not-task]\nopentodo-id: hold\n---\n")
	d.files["Held.md"] = davFile{ETag: `"held-bad"`, Data: bad}
	d.files["Other.md"] = davFile{ETag: `"other-edited"`, Data: []byte(strings.Replace(string(other.Data), "Other", "Edited", 1))}
	rep := run()
	if rep.Quarantined != 1 || rep.Trashed != 0 || rep.Created != 0 || fieldsSent(f, "other")["title"] != `"Edited"` || !bytes.Equal(d.files["Held.md"].Data, bad) {
		t.Fatalf("incorrect containment: %+v", rep)
	}
	st, err := LoadState(opt.DataDir)
	if err != nil || st.TaskNotes.Notes["hold"] != "Held.md" || st.TaskNotes.Quarantined["hold"] == "" || st.Held.Get("task", "hold") == nil {
		t.Fatalf("hold lost: %v, %v", st, err)
	}
	// Simulate OpenTodo change during the hold and then missing file. No
	// deletion, recreation, or losing the original merge base is allowed.
	f.log = append(f.log, Op{ID: "remote-edit", Entity: "task", EntityID: "hold", Field: "title", Value: []byte(`"Remote update"`), TS: time.Now().UnixMilli() + 1000, Device: "server"})
	delete(d.files, "Held.md")
	rep = run()
	if rep.Quarantined != 1 || rep.Created != 0 || rep.Trashed != 0 {
		t.Fatalf("missing held path: %+v", rep)
	}
	if _, ok := d.files["Held.md"]; ok {
		t.Fatal("held note recreated")
	}
	st, err = LoadState(opt.DataDir)
	if err != nil || st.Held.Get("task", "hold").Str("title") != "Held" {
		t.Fatal("original merge base lost")
	}
	d.files["Held.md"] = davFile{ETag: `"recovered"`, Data: good.Data}
	rep = run()
	if rep.Quarantined != 0 || rep.Conflicts != 0 || !strings.Contains(string(d.files["Held.md"].Data), "Remote update") {
		t.Fatalf("recovery failed: %+v, %s", rep, d.files["Held.md"].Data)
	}
	st, err = LoadState(opt.DataDir)
	if err != nil || len(st.TaskNotes.Quarantined) != 0 || st.TaskNotes.Notes["hold"] != "Held.md" {
		t.Fatal("did not release hold")
	}
}

func TestDAVQuarantineChecksIdentity(t *testing.T) {
	tn := NewTaskNotesState("default", "fixture").TaskNotes
	tn.Notes["id"] = "Beispielaufgabe.md"
	set := DefaultTNSettings()
	set.TaskTag = "todo"
	p := "Beispielaufgabe.md"
	for _, tc := range []struct {
		name, content string
		hold          bool
	}{
		{"German fields", "---\nstatus: offen\npriorität: 2-mittel\ngeplant: 2026-12-28\ntags:\n  - todo\nopentodo-id: id\n---\n", false},
		{"missing tag", "---\ntags: [other]\nopentodo-id: id\n---\n", true},
		{"missing id", "---\ntags: [todo]\n---\n", true},
		{"partial", "---\ntags: [todo]\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, err := taskNoteHolds(tn, set, davSnapshot{p: {Data: []byte(tc.content)}})
			if err != nil || (len(h) > 0) != tc.hold {
				t.Fatalf("holds=%v err=%v", h, err)
			}
		})
	}
	if _, err := taskNoteHolds(tn, set, davSnapshot{p: {Data: []byte("---\ntags: [todo]\nopentodo-id: different\n---\n")}}); err == nil {
		t.Fatal("changed ID should fail closed")
	}
}

func TestDAVReadRetriesNoWriteRetry(t *testing.T) {
	for _, method := range []string{"GET", "PROPFIND", "PUT", "MOVE", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			hits := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				if hits < 3 {
					w.WriteHeader(503)
					return
				}
				fmt.Fprint(w, "ok")
			}))
			defer s.Close()
			d := DAV{allowHTTP: true}
			reqBody := []byte("body")
			res, err := d.request(context.Background(), method, s.URL, reqBody, nil)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			want := 1
			if method == "GET" || method == "PROPFIND" {
				want = 3
			}
			if hits != want {
				t.Fatalf("hits=%d want=%d", hits, want)
			}
		})
	}
}
