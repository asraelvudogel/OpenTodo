package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ProbeBridge exercises the very same transport as WebDAV, but sends no
// task operations, no acknowledgements and never accesses the vault or journal.
// The distinct device cannot advance the real bridge's cursor or backfill.
func (h *HTTPTransport) ProbeBridge(ctx context.Context) error {
	if err := h.probeBridgeAPI(ctx); err != nil {
		return err
	}
	rep, err := h.Exchange(ctx, Request{
		Device: "tasknotes-bridge-compatibility", Ops: []Op{},
		Features: []string{"clock_skew", "invalid_ops"},
	})
	if err != nil {
		return err
	}
	if rep.Applied != 0 || rep.Duplicates != 0 || len(rep.Rejected) != 0 {
		return fmt.Errorf("incompatible OpenTodo sync contract: empty batch reported mutations")
	}
	return nil
}

// The public OpenAPI document describes the installed server's API, not
// the server container's unrelated CLI. Verify the request contract (including
// new required fields) as well as a real empty-op response.
type bridgeSchema struct {
	Type       string                  `json:"type"`
	Required   []string                `json:"required"`
	Properties map[string]bridgeSchema `json:"properties"`
	Items      *bridgeSchema           `json:"items"`
}

// OpenAPI can use a union type, e.g. ["number","null"], in unrelated fields.
// We decode only the type shape of the fields we actually consume.
func (s *bridgeSchema) UnmarshalJSON(b []byte) error {
	type alias bridgeSchema
	var raw struct {
		Type json.RawMessage `json:"type"`
		*alias
	}
	raw.alias = (*alias)(s)
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	_ = json.Unmarshal(raw.Type, &s.Type)
	return nil
}

func (h *HTTPTransport) probeBridgeAPI(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.URL, "/")+"/api/v1/openapi.json", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
	res, err := h.client().Do(req)
	if err != nil {
		return fmt.Errorf("incompatible OpenTodo API schema: document unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("incompatible OpenTodo API schema: document unavailable")
	}
	return checkBridgeAPI(io.LimitReader(res.Body, 8<<20))
}

func checkBridgeAPI(r io.Reader) error {
	type media struct {
		Schema bridgeSchema `json:"schema"`
	}
	type content struct {
		Content map[string]media `json:"content"`
	}
	var spec struct {
		Paths map[string]map[string]struct {
			RequestBody content            `json:"requestBody"`
			Responses   map[string]content `json:"responses"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(r).Decode(&spec); err != nil {
		return fmt.Errorf("incompatible OpenTodo API schema: invalid document")
	}
	sync := spec.Paths["/api/v1/sync"]["post"]
	req := sync.RequestBody.Content["application/json"].Schema
	rep := sync.Responses["200"].Content["application/json"].Schema
	check := func(schema bridgeSchema, fields map[string]string, request bool) bool {
		if schema.Type != "object" {
			return false
		}
		for field, kind := range fields {
			if actual := schema.Properties[field].Type; actual != kind && !(kind == "number" && actual == "integer") {
				return false
			}
		}
		if request {
			for _, required := range schema.Required {
				if _, exists := fields[required]; !exists && required != "value" {
					return false
				}
			}
		}
		return true
	}
	op := req.Properties["ops"].Items
	opFields := map[string]string{"id": "string", "entity": "string", "entityId": "string", "field": "string", "ts": "number", "device": "string"}
	if !check(req, map[string]string{"device": "string", "cursor": "number", "ops": "array", "features": "array"}, true) ||
		req.Properties["features"].Items == nil || req.Properties["features"].Items.Type != "string" ||
		(req.Properties["backfillAck"].Type != "number" && req.Properties["backfillAck"].Type != "integer") ||
		op == nil || !check(*op, opFields, true) {
		return fmt.Errorf("incompatible OpenTodo API schema: sync request")
	}
	if _, ok := op.Properties["value"]; !ok {
		return fmt.Errorf("incompatible OpenTodo API schema: op value")
	}
	// Value is arbitrary JSON. At the request level no such field is sent.
	for _, required := range req.Required {
		if required == "value" {
			return fmt.Errorf("incompatible OpenTodo API schema: sync request")
		}
	}
	if !check(rep, map[string]string{"ops": "array", "cursor": "number", "hasMore": "boolean", "serverTime": "number", "generation": "string", "rejected": "array", "memberships": "array", "purged": "array", "applied": "number", "duplicates": "number"}, false) {
		return fmt.Errorf("incompatible OpenTodo API schema: sync response")
	}
	for name, fields := range map[string]map[string]string{
		"ops":         opFields,
		"memberships": {"projectId": "string", "role": "string"},
		"purged":      {"entity": "string", "entityId": "string"},
		"rejected":    {"id": "string", "reason": "string"},
	} {
		item := rep.Properties[name].Items
		if item == nil || !check(*item, fields, false) {
			return fmt.Errorf("incompatible OpenTodo API schema: sync response")
		}
	}
	if _, ok := rep.Properties["ops"].Items.Properties["value"]; !ok {
		return fmt.Errorf("incompatible OpenTodo API schema: sync response")
	}
	return nil
}

func bridgeContractError(field string) error {
	// Never include remote task data in a compatibility error.
	return fmt.Errorf("incompatible OpenTodo sync contract: invalid or missing %s", field)
}

// Do not let missing properties silently become zero values and turn an
// incomplete response into a valid-looking empty inventory or cursor.
func decodeBridgeReply(r io.Reader) (Reply, error) {
	var raw map[string]json.RawMessage
	d := json.NewDecoder(r)
	if err := d.Decode(&raw); err != nil {
		return Reply{}, bridgeContractError("JSON response")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return Reply{}, bridgeContractError("JSON response")
	}
	for _, name := range []string{"ops", "cursor", "hasMore", "serverTime", "generation", "rejected", "memberships", "purged", "applied", "duplicates"} {
		value := raw[name]
		if len(value) == 0 || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return Reply{}, bridgeContractError(name)
		}
	}
	var rep Reply
	encoded, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(encoded, &rep) != nil {
		return Reply{}, bridgeContractError("response field types")
	}
	if rep.Cursor < 0 || rep.ServerTime <= 0 || rep.Generation == "" || rep.Applied < 0 || rep.Duplicates < 0 || rep.BackfillSeq < 0 {
		return Reply{}, bridgeContractError("cursor, generation, timestamp or counters")
	}
	for _, op := range rep.Ops {
		if op.ID == "" || op.Entity == "" || op.EntityID == "" || op.Field == "" || op.Device == "" || op.TS <= 0 || len(op.Value) == 0 {
			return Reply{}, bridgeContractError("operation")
		}
	}
	for _, m := range rep.Memberships {
		if m.ProjectID == "" || m.Role == "" {
			return Reply{}, bridgeContractError("membership")
		}
	}
	for _, p := range rep.Purged {
		if p.Entity == "" || p.EntityID == "" {
			return Reply{}, bridgeContractError("purged entity")
		}
	}
	for _, reject := range rep.Rejected {
		if reject.ID == "" || reject.Reason == "" {
			return Reply{}, bridgeContractError("rejection")
		}
	}
	return rep, nil
}
