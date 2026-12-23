package vault

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const bridgeReply = `{"ops":[],"cursor":1,"hasMore":false,"serverTime":1,"generation":"g","rejected":[],"memberships":[],"purged":[],"applied":0,"duplicates":0,"additive":true}`

func TestBridgeCompatibilityReply(t *testing.T) {
	if _, err := decodeBridgeReply(strings.NewReader(bridgeReply)); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"missing ops":        strings.Replace(bridgeReply, `"ops":[],`, "", 1),
		"null ops":           strings.Replace(bridgeReply, `"ops":[]`, `"ops":null`, 1),
		"wrong cursor":       strings.Replace(bridgeReply, `"cursor":1`, `"cursor":"1"`, 1),
		"missing generation": strings.Replace(bridgeReply, `"generation":"g",`, "", 1),
		"missing rejected":   strings.Replace(bridgeReply, `"rejected":[],`, "", 1),
		"wrong hasMore":      strings.Replace(bridgeReply, `"hasMore":false`, `"hasMore":null`, 1),
		"malformed op":       strings.Replace(bridgeReply, `"ops":[]`, `"ops":[{"id":"s"}]`, 1),
		"trailing JSON":      bridgeReply + "{}",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeBridgeReply(strings.NewReader(value)); err == nil {
				t.Fatal("accepted malformed reply")
			}
		})
	}
}

func TestBridgeCompatibilityProbe(t *testing.T) {
	schema, err := os.ReadFile("../../docs/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBridgeAPI(strings.NewReader(string(schema))); err != nil {
		t.Fatal(err)
	}
	var broken map[string]any
	if err := json.Unmarshal(schema, &broken); err != nil {
		t.Fatal(err)
	}
	paths := broken["paths"].(map[string]any)
	post := paths["/api/v1/sync"].(map[string]any)["post"].(map[string]any)
	request := post["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	request["required"] = append(request["required"].([]any), "futureRequiredField")
	changed, _ := json.Marshal(broken)
	if err := checkBridgeAPI(strings.NewReader(string(changed))); err == nil {
		t.Fatal("new required request property accepted")
	}
	delete(paths, "/api/v1/sync")
	bad, _ := json.Marshal(broken)
	if err := checkBridgeAPI(strings.NewReader(string(bad))); err == nil {
		t.Fatal("missing sync endpoint accepted")
	}
	reply := bridgeReply
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/api/v1/openapi.json" {
			w.Write(schema)
			return
		}
		calls++
		var req Request
		if r.Method != "POST" || r.URL.Path != "/api/v1/sync" ||
			json.NewDecoder(r.Body).Decode(&req) != nil ||
			req.Device != "tasknotes-bridge-compatibility" || req.Ops == nil ||
			len(req.Ops) != 0 || req.Cursor != 0 || req.BackfillAck != 0 {
			t.Error("probe attempted unexpected request")
		}
		w.Write([]byte(reply))
	}))
	defer s.Close()
	h := &HTTPTransport{URL: s.URL, BridgeContract: true}
	if err := h.ProbeBridge(context.Background()); err != nil {
		t.Fatal(err)
	}
	reply = strings.Replace(bridgeReply, `"applied":0`, `"applied":1`, 1)
	if err := h.ProbeBridge(context.Background()); err == nil {
		t.Fatal("probe accepted applied operation")
	}
	if calls != 2 {
		t.Fatalf("unexpected calls: %d", calls)
	}
}
