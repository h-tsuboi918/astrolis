package demo

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/simulation"
	"github.com/h-tsuboi918/astrolis/internal/store/postgres"
	"github.com/h-tsuboi918/astrolis/internal/topology"
)

func call(t *testing.T, e *Engine, method, path, body, accept string, want int) (string, string) {
	t.Helper()
	status, contentType, response := e.Handle(method, path, body, accept)
	if status != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, status, want, response)
	}
	return contentType, response
}

func getJSON[T any](t *testing.T, e *Engine, method, path, body string, want int) T {
	t.Helper()
	contentType, response := call(t, e, method, path, body, "", want)
	var result T
	if contentType != "application/json" {
		t.Fatalf("content type = %s", contentType)
	}
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func start(t *testing.T) (*Engine, string, string) {
	t.Helper()
	e := New()
	identity := getJSON[map[string]string](t, e, "GET", "/auth/me", "", 200)
	if identity["role"] != "admin" || identity["id"] == "" {
		t.Fatalf("identity = %+v", identity)
	}
	workspaces := getJSON[[]postgres.Workspace](t, e, "GET", "/workspaces", "", 200)
	if len(workspaces) != 1 || workspaces[0].Slug != "default" {
		t.Fatalf("workspaces = %+v", workspaces)
	}
	snapshots := "/workspaces/" + workspaces[0].ID + "/snapshots"
	rows := getJSON[[]postgres.Snapshot](t, e, "GET", snapshots, "", 200)
	if len(rows) != 1 || rows[0].Kind != "working" {
		t.Fatalf("snapshots = %+v", rows)
	}
	return e, snapshots, snapshots + "/" + rows[0].ID
}

func TestViewLookupAndTrace(t *testing.T) {
	e, _, path := start(t)
	view := getJSON[topology.View](t, e, "GET", path+"/views/logical", "", 200)
	if view.ViewKind != "logical" || len(view.Nodes) == 0 || len(view.Edges) == 0 {
		t.Fatalf("view = %+v", view)
	}
	call(t, e, "PUT", path+"/views/logical/layout",
		`{"nodePositions":{},"collapsedNodes":["demo-node"],"viewport":{"x":0,"y":0,"zoom":1}}`, "", 204)
	view = getJSON[topology.View](t, e, "GET", path+"/views/logical", "", 200)
	if len(view.CollapsedNodes) != 1 || view.CollapsedNodes[0] != "demo-node" {
		t.Fatalf("collapsed nodes = %v", view.CollapsedNodes)
	}
	lookup := getJSON[topology.LookupResult](t, e, "GET", path+"/ipam/lookup?ip=10.0.1.25", "", 200)
	if lookup.QueryIP != "10.0.1.25" || len(lookup.Prefixes) == 0 || len(lookup.Aliases) == 0 {
		t.Fatalf("lookup = %+v", lookup)
	}
	export := getJSON[struct {
		ResourceIDs map[string]map[string]string
	}](t, e, "GET", path+"/export", "", 200)
	spaces := export.ResourceIDs["addressSpaces"]
	for _, ids := range [][2]string{{"onprem-prod", "aws-prod"}, {spaces["onprem-prod"], spaces["aws-prod"]}} {
		req, err := json.Marshal(simulation.Request{
			SrcSpaceID: ids[0], SrcIP: "10.0.1.25", SrcPort: 49152,
			DstSpaceID: ids[1], DstIP: "10.0.10.10", DstPort: 443, Protocol: "tcp",
		})
		if err != nil {
			t.Fatal(err)
		}
		trace := getJSON[simulation.Result](t, e, "POST", path+"/simulate/trace", string(req), 200)
		if trace.Status != "indeterminate" || trace.ForwardHops.Root == nil {
			t.Fatalf("trace = %+v", trace)
		}
	}
	call(t, e, "POST", path+"/simulate/trace",
		`{"srcSpaceId":"unknown","srcIp":"10.0.1.25","dstSpaceId":"aws-prod","dstIp":"10.0.10.10","protocol":"tcp"}`, "", 400)
}

func TestResourceEditsYAMLRoundTripAndReset(t *testing.T) {
	type resource struct {
		ID   string
		Spec json.RawMessage
	}
	e, snapshots, path := start(t)
	original := getJSON[[]resource](t, e, "GET", path+"/prefixes", "", 200)
	prefix := getJSON[resource](t, e, "POST", path+"/prefixes",
		`{"logicalKey":"demo-prefix","addressSpaceRef":"onprem-prod","cidr":"192.0.2.0/24","role":"subnet","status":"planned"}`, 201)
	address := getJSON[resource](t, e, "POST", path+"/ip-addresses",
		`{"logicalKey":"demo-ip","addressSpaceRef":"onprem-prod","prefixRef":"demo-prefix","address":"192.0.2.10","status":"active"}`, 201)
	if _, err := uuid.Parse(prefix.ID); err != nil {
		t.Fatal(err)
	}
	getJSON[resource](t, e, "PATCH", path+"/prefixes/"+prefix.ID, `{"status":"active"}`, 200)
	contentType, data := call(t, e, "GET", path+"/export", "", "application/yaml", 200)
	doc, err := model.Decode(strings.NewReader(data))
	if err != nil || contentType != "application/yaml" {
		t.Fatalf("YAML export: %s, %v", contentType, err)
	}
	if len(doc.Spec.Prefixes) != len(original)+1 {
		t.Fatalf("prefix count = %d", len(doc.Spec.Prefixes))
	}
	design := getJSON[postgres.Snapshot](t, e, "POST", snapshots,
		`{"name":"design","kind":"design","baseSnapshotId":"`+workingID+`"}`, 201)
	if !design.IsImmutable {
		t.Fatal("design snapshot is mutable")
	}
	call(t, e, "POST", snapshots+"/"+design.ID+"/import", data, "", 409)
	call(t, e, "DELETE", path+"/ip-addresses/"+address.ID, "", "", 204)
	call(t, e, "DELETE", path+"/prefixes/"+prefix.ID, "", "", 204)
	call(t, e, "POST", path+"/import", data, "", 204)
	row := getJSON[resource](t, e, "GET", path+"/ip-addresses/"+address.ID, "", 200)
	if row.ID != address.ID || !strings.Contains(string(row.Spec), "192.0.2.10") {
		t.Fatalf("reimported address = %+v", row)
	}
	call(t, e, http.MethodPost, "/demo/reset", "", "", 204)
	rows := getJSON[[]postgres.Snapshot](t, e, "GET", snapshots, "", 200)
	if len(rows) != 1 || rows[0].ID != workingID {
		t.Fatalf("reset snapshots = %+v", rows)
	}
	after := getJSON[[]resource](t, e, "GET", path+"/prefixes", "", 200)
	if len(after) != len(original) {
		t.Fatalf("reset prefix count = %d, want %d", len(after), len(original))
	}
	call(t, e, "GET", path+"/ip-addresses/"+address.ID, "", "", 404)
}
