package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/h-tsuboi918/astrolis/internal/api"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/simulation"
	"github.com/h-tsuboi918/astrolis/internal/store/postgres"
	"github.com/h-tsuboi918/astrolis/internal/topology"
	"github.com/jackc/pgx/v5"
)

func TestSnapshotIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = os.Getenv("DATABASE_URL")
	}
	if url == "" {
		t.Skip("TEST_DATABASE_URL と DATABASE_URL が未設定です")
	}
	ctx := t.Context()
	store, err := postgres.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 0; i < 2; i++ {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	suffix := uuid.NewString()
	ws, err := store.CreateWorkspace(ctx, "test-"+suffix, "統合テスト")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { deleteWorkspace(t, url, ws.ID) })
	other, err := store.CreateWorkspace(ctx, "other-"+suffix, "別のワークスペース")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { deleteWorkspace(t, url, other.ID) })

	source, err := os.ReadFile("../../../examples/hybrid-overlapping-nat.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := model.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := store.Import(ctx, ws.ID, "統合テスト構成", doc)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := api.New(store, api.Config{Address: "127.0.0.1:8080", AuthMode: "none", AllowNoAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/workspaces/" + ws.ID + "/snapshots/" + snap.ID
	call := func(method, path, accept string, body []byte, expected int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Accept", accept)
		req.RemoteAddr = "127.0.0.1:43210"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Fatalf("%s %s の HTTP ステータスは %d、期待値は %d", method, path, rec.Code, expected)
		}
		return rec.Body.Bytes()
	}

	var exported struct {
		Document    model.Snapshot               `json:"document"`
		ResourceIDs map[string]map[string]string `json:"resourceIds"`
	}
	before := call("GET", base+"/export", "application/json", nil, http.StatusOK)
	decodeResponse(t, before, &exported)
	yamlExport := call("GET", base+"/export", "application/yaml", nil, http.StatusOK)
	call("POST", base+"/import", "", yamlExport, http.StatusNoContent)
	after := call("GET", base+"/export", "application/json", nil, http.StatusOK)
	var first, second any
	decodeResponse(t, before, &first)
	decodeResponse(t, after, &second)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("再インポート後の構成またはリソース ID が変化しました")
	}

	var view topology.View
	decodeResponse(t, call("GET", base+"/views/logical", "", nil, http.StatusOK), &view)
	if !slices.ContainsFunc(view.Nodes, func(n topology.Node) bool { return n.ID == "fn:tgw" && n.Data.Isolated }) ||
		!slices.ContainsFunc(view.Edges, func(e topology.Edge) bool { return e.ID == "attach:att-dev" && e.Data.EdgeKind == "isolated" }) ||
		!slices.ContainsFunc(view.Edges, func(e topology.Edge) bool { return e.ID == "conn:tokyo-vpn" && e.Data.BGPAdvertisement != "" }) {
		t.Fatal("論理ビューに隔離と BGP 経路広告が反映されていません")
	}

	var overlaps []topology.Overlap
	decodeResponse(t, call("GET", base+"/ipam/overlaps", "", nil, http.StatusOK), &overlaps)
	if len(overlaps) == 0 || overlaps[0].Left.AddressSpaceID == "" || overlaps[0].Right.PrefixID == "" {
		t.Fatal("重複プレフィックスの識別子が返されませんでした")
	}
	var lookup topology.LookupResult
	decodeResponse(t, call("GET", base+"/ipam/lookup?ip=10.0.1.25", "", nil, http.StatusOK), &lookup)
	if !slices.ContainsFunc(lookup.Aliases, func(a topology.Alias) bool {
		return a.Direction == "forward" && a.TranslatedIP == "172.20.1.25"
	}) {
		t.Fatal("東京側の NAT 順引きが見つかりません")
	}
	decodeResponse(t, call("GET", base+"/ipam/lookup?ip=172.20.1.25", "", nil, http.StatusOK), &lookup)
	if !slices.ContainsFunc(lookup.Aliases, func(a topology.Alias) bool {
		return a.Direction == "reverse" && a.OriginalIP == "10.0.1.25"
	}) {
		t.Fatal("東京側の NAT 逆引きが見つかりません")
	}

	req := simulation.Request{
		SrcSpaceID: exported.ResourceIDs["addressSpaces"]["onprem-prod"], SrcIP: "10.0.1.25", SrcPort: 51000,
		DstSpaceID: exported.ResourceIDs["addressSpaces"]["aws-prod"], DstIP: "10.0.10.10", DstPort: 443, Protocol: "tcp",
	}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal("トレースリクエストを生成できません")
	}
	var trace simulation.Result
	decodeResponse(t, call("POST", base+"/simulate/trace", "", body, http.StatusOK), &trace)
	if trace.Status != "indeterminate" || trace.ResolvedInitialDst == nil {
		t.Fatal("構成例のトレース結果とエイリアス解決が期待と異なります")
	}

	layout := []byte(`{"nodePositions":{"net:aws-prod":{"x":30,"y":40}},"collapsedNodes":["net:aws-prod"],"viewport":{"x":0,"y":0,"zoom":1}}`)
	call("PUT", base+"/views/logical/layout", "", layout, http.StatusNoContent)
	decodeResponse(t, call("GET", base+"/views/logical", "", nil, http.StatusOK), &view)
	if !slices.ContainsFunc(view.Nodes, func(n topology.Node) bool {
		return n.ID == "net:aws-prod" && n.Pinned && n.Collapsed && n.Position == (model.Position{X: 30, Y: 40})
	}) {
		t.Fatal("保存したレイアウトがビューに反映されていません")
	}
	call("PUT", base+"/views/overview/layout", "", layout, http.StatusNoContent)
	design, err := store.CreateSnapshot(ctx, ws.ID, "設計構成", "design", snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !design.IsImmutable {
		t.Fatal("設計スナップショットが不変ではありません")
	}
	original, err := store.Load(ctx, ws.ID, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := store.Load(ctx, ws.ID, design.ID)
	if err != nil {
		t.Fatal(err)
	}
	original.ResourceIDs, copied.ResourceIDs = nil, nil
	if !reflect.DeepEqual(original, copied) {
		t.Fatal("構成が複製されていません")
	}
	for _, kind := range []string{"logical", "overview"} {
		originalLayout, err := store.Layout(ctx, ws.ID, snap.ID, kind)
		if err != nil {
			t.Fatal(err)
		}
		copiedLayout, err := store.Layout(ctx, ws.ID, design.ID, kind)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(originalLayout, copiedLayout) {
			t.Fatalf("%s のレイアウトが複製されていません", kind)
		}
	}
	if err := store.Replace(ctx, ws.ID, design.ID, doc); !errors.Is(err, postgres.ErrConflict) {
		t.Fatal("設計スナップショットの編集が拒否されませんでした")
	}
	otherBase := "/api/v1/workspaces/" + other.ID + "/snapshots/" + snap.ID
	call("GET", otherBase+"/views/logical", "", nil, http.StatusNotFound)
	if _, err := store.Load(ctx, other.ID, snap.ID); !errors.Is(err, postgres.ErrNotFound) {
		t.Fatal("別のワークスペースから構成を取得できました")
	}
	checkRLS(t, url, other.ID, snap.ID)
}

func decodeResponse(t *testing.T, body []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatal("JSON 応答を読み取れません")
	}
}

func deleteWorkspace(t *testing.T, url, workspaceID string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Error("テスト用ワークスペース削除時に接続できません")
		return
	}
	defer conn.Close(ctx)
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.current_workspace_id',$1,true)`, workspaceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM collection_jobs WHERE workspace_id=$1`, workspaceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM snapshots WHERE workspace_id=$1`, workspaceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id=$1`, workspaceID)
		return err
	})
	if err != nil {
		t.Error("テスト用ワークスペースを削除できません")
	}
}

func checkRLS(t *testing.T, url, otherWorkspace, snapshotID string) {
	t.Helper()
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal("RLS 検証用データベースに接続できません")
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal("RLS 検証用トランザクションを開始できません")
	}
	defer tx.Rollback(ctx)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal("RLS 検証用トランザクションを設定できません")
		}
	}
	var bypass bool
	if err := tx.QueryRow(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&bypass); err != nil {
		t.Fatal("現在のロールの RLS 設定を確認できません")
	}
	if bypass {
		run(`SELECT pg_advisory_xact_lock($1)`, int64(3284389107782873))
		run(`CREATE ROLE astrolis_integration_rls NOLOGIN NOSUPERUSER NOBYPASSRLS`)
		run(`GRANT astrolis_integration_rls TO CURRENT_USER`)
		run(`GRANT USAGE ON SCHEMA public TO astrolis_integration_rls`)
		run(`GRANT SELECT ON snapshots, address_spaces TO astrolis_integration_rls`)
		run(`SELECT set_config('role',$1,true)`, "astrolis_integration_rls")
	}
	for _, scope := range []string{otherWorkspace, ""} {
		run(`SELECT set_config('app.current_workspace_id',$1,true)`, scope)
		var found bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM address_spaces WHERE snapshot_id=$1)`, snapshotID).Scan(&found)
		if err != nil || found {
			t.Fatalf("RLS が構成リソースの取得を拒否しませんでした（空スコープ=%t）", strings.TrimSpace(scope) == "")
		}
	}
}
