package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/simulation"
	"github.com/h-tsuboi918/astrolis/internal/store/postgres"
	"github.com/h-tsuboi918/astrolis/internal/topology"
	"gopkg.in/yaml.v3"
)

const maxBodySize = model.MaxImportBytes

type Store interface {
	ListWorkspaces(context.Context, ...string) ([]postgres.Workspace, error)
	CreateWorkspace(context.Context, string, string) (postgres.Workspace, error)
	Workspace(context.Context, string) (postgres.Workspace, error)
	ListSnapshots(context.Context, string) ([]postgres.Snapshot, error)
	CreateSnapshot(context.Context, string, string, string, string) (postgres.Snapshot, error)
	Snapshot(context.Context, string, string) (postgres.Snapshot, error)
	Load(context.Context, string, string) (*model.Snapshot, error)
	Replace(context.Context, string, string, *model.Snapshot) error
	Update(context.Context, string, string, func(*model.Snapshot) (*model.Snapshot, error)) error
	Layout(context.Context, string, string, string) (json.RawMessage, error)
	SaveLayout(context.Context, string, string, string, json.RawMessage) error
}

type server struct {
	store      Store
	config     Config
	addresses  limiter
	principals limiter
}

func New(store Store, config Config) (http.Handler, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	s := &server{store: store, config: config}
	api := s.routes(false)

	router := http.NewServeMux()
	router.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	router.Handle("/api/", s.authenticate(api))
	if config.Static != nil {
		static := s.authenticate(config.Static)
		router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				problem(w, http.StatusMethodNotAllowed, "許可されていないメソッドです", "GET または HEAD を指定してください。")
				return
			}
			static.ServeHTTP(w, r)
		})
	} else {
		router.HandleFunc("/", notFound)
	}
	return securityHeaders(s.limitIP(router)), nil
}

// DemoHandler exposes REST handlers for in-process demo requests.
func DemoHandler(store Store) http.Handler {
	s := &server{store: store, config: Config{AuthMode: "none"}}
	return s.routes(true)
}

func (s *server) routes(demo bool) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if demo {
			writeJSON(w, http.StatusOK, map[string]string{
				"id": "demo", "displayName": "デモユーザー", "csrfToken": "", "authMode": "none", "role": "admin",
			})
			return
		}
		who := identity(r)
		writeJSON(w, http.StatusOK, map[string]string{
			"id": who.ID, "displayName": who.DisplayName, "csrfToken": who.CSRFToken, "authMode": s.config.AuthMode,
		})
	})
	api.HandleFunc("POST /api/v1/auth/logout", s.logout)
	api.HandleFunc("GET /api/v1/workspaces", s.listWorkspaces)
	if !demo {
		api.HandleFunc("POST /api/v1/workspaces", s.createWorkspace)
	}
	workspace := "/api/v1/workspaces/{workspaceId}"
	snapshot := workspace + "/snapshots/{snapshotId}"
	ws := func(method, path string, fn http.HandlerFunc) {
		api.Handle(method+" "+workspace+path, s.authorizeWorkspace(fn))
	}
	snap := func(method, path string, fn http.HandlerFunc) {
		api.Handle(method+" "+snapshot+path, s.authorizeWorkspace(validateSnapshotID(fn)))
	}
	ws("GET", "", s.getWorkspace)
	ws("GET", "/snapshots", s.listSnapshots)
	ws("POST", "/snapshots", s.createSnapshot)
	snap("GET", "", s.getSnapshot)
	snap("GET", "/diff", s.diff)
	for _, group := range []struct{ path, key string }{
		{"address-spaces", "addressSpaces"}, {"prefixes", "prefixes"}, {"ip-addresses", "ipAddresses"}, {"networks", "networks"},
		{"network-functions", "networkFunctions"}, {"attachments", "attachments"}, {"connections", "connections"},
		{"route-tables", "routeTables"}, {"nat-policies", "natPolicies"},
	} {
		snap("GET", "/"+group.path, s.listResources(group.key))
		if demo {
			snap("GET", "/"+group.path+"/{resourceId}", s.getResource(group.key))
		}
		snap("POST", "/"+group.path, s.editResource(group.key))
		snap("PATCH", "/"+group.path+"/{resourceId}", s.editResource(group.key))
		snap("DELETE", "/"+group.path+"/{resourceId}", s.editResource(group.key))
	}
	snap("GET", "/views/{viewKind}", s.view)
	snap("PUT", "/views/{viewKind}/layout", s.saveLayout)
	snap("GET", "/ipam/overlaps", s.overlaps)
	snap("GET", "/ipam/lookup", s.lookup)
	snap("POST", "/simulate/trace", s.trace)
	snap("POST", "/import", s.importSnapshot)
	export := s.exportSnapshot
	if demo {
		export = func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.Header.Get("Accept"), "yaml") {
				r.Header.Set("Accept", "application/json")
			} else {
				r.Header.Set("Accept", "application/yaml")
			}
			s.exportSnapshot(w, r)
		}
	}
	snap("GET", "/export", export)
	api.HandleFunc("/", notFound)

	return api
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	problem(w, http.StatusNotFound, "対象が見つかりません", "指定された URL を確認してください。")
}

func workspaceID(r *http.Request) string { return r.PathValue("workspaceId") }
func snapshotID(r *http.Request) string  { return r.PathValue("snapshotId") }

func validateSnapshotID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validID(snapshotID(r)) {
			invalid(w, "スナップショットの識別子に UUID を指定してください。")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func validID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value
}

func (s *server) authorizeWorkspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := workspaceID(r)
		if !validID(id) {
			invalid(w, "ワークスペースの識別子に UUID を指定してください。")
			return
		}
		if s.config.AuthMode != "none" {
			role := identity(r).WorkspaceRoles[id]
			if role != "viewer" && role != "editor" && role != "collector" && role != "admin" {
				forbidden(w)
				return
			}
			reading := safeMethod(r.Method) || (r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/simulate/trace"))
			creatingSnapshot := r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/snapshots")
			if !reading && role != "admin" && role != "editor" && !(role == "collector" && creatingSnapshot) {
				forbidden(w)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if s.config.AuthMode != "none" {
		if err := s.config.Authenticator.Logout(r); err != nil {
			handleError(w, err)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if s.config.AuthMode != "none" {
		for id, role := range identity(r).WorkspaceRoles {
			if validID(id) && (role == "viewer" || role == "editor" || role == "collector" || role == "admin") {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			writeJSON(w, http.StatusOK, []postgres.Workspace{})
			return
		}
	}
	rows, err := s.store.ListWorkspaces(r.Context(), ids...)
	respond(w, http.StatusOK, nonNil(rows), err)
}

func (s *server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	if s.config.AuthMode != "none" {
		forbidden(w)
		return
	}
	var req struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Slug) == "" || strings.TrimSpace(req.Name) == "" {
		invalid(w, "ワークスペースの名前とスラッグを指定してください。")
		return
	}
	ws, err := s.store.CreateWorkspace(r.Context(), req.Slug, req.Name)
	respond(w, http.StatusCreated, ws, err)
}

func (s *server) getWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.Workspace(r.Context(), workspaceID(r))
	respond(w, http.StatusOK, ws, err)
}

func (s *server) listSnapshots(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.ListSnapshots(r.Context(), workspaceID(r))
	respond(w, http.StatusOK, nonNil(rows), err)
}

func (s *server) createSnapshot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name           string `json:"name"`
		Kind           string `json:"kind"`
		BaseSnapshotID string `json:"baseSnapshotId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" || (req.BaseSnapshotID != "" && !validID(req.BaseSnapshotID)) {
		invalid(w, "名前と有効な基準スナップショットの識別子を指定してください。")
		return
	}
	switch req.Kind {
	case "working", "design", "discovered", "plan":
	default:
		invalid(w, "有効なスナップショットの種類を指定してください。")
		return
	}
	if s.config.AuthMode != "none" {
		role := identity(r).WorkspaceRoles[workspaceID(r)]
		collected := req.Kind == "discovered" || req.Kind == "plan"
		if (role == "editor" && collected) || (role == "collector" && !collected) {
			forbidden(w)
			return
		}
	}
	snap, err := s.store.CreateSnapshot(r.Context(), workspaceID(r), req.Name, req.Kind, req.BaseSnapshotID)
	respond(w, http.StatusCreated, snap, err)
}

func (s *server) getSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := s.store.Snapshot(r.Context(), workspaceID(r), snapshotID(r))
	respond(w, http.StatusOK, snap, err)
}

func (s *server) document(w http.ResponseWriter, r *http.Request) *model.Snapshot {
	doc, err := s.store.Load(r.Context(), workspaceID(r), snapshotID(r))
	if err != nil {
		handleError(w, err)
		return nil
	}
	return doc
}

func (s *server) overlaps(w http.ResponseWriter, r *http.Request) {
	if doc := s.document(w, r); doc != nil {
		writeJSON(w, http.StatusOK, nonNil(topology.Overlaps(doc)))
	}
}

func (s *server) lookup(w http.ResponseWriter, r *http.Request) {
	ip, err := netip.ParseAddr(r.URL.Query().Get("ip"))
	if err != nil || ip.Zone() != "" {
		invalid(w, "検索する IP アドレスを指定してください。")
		return
	}
	if doc := s.document(w, r); doc != nil {
		writeJSON(w, http.StatusOK, topology.Lookup(doc, ip))
	}
}

func (s *server) trace(w http.ResponseWriter, r *http.Request) {
	var req simulation.Request
	if !readJSON(w, r, &req) {
		return
	}
	src, srcErr := netip.ParseAddr(req.SrcIP)
	dst, dstErr := netip.ParseAddr(req.DstIP)
	if !validSpaceKey(req.SrcSpaceID) || !validSpaceKey(req.DstSpaceID) || srcErr != nil || dstErr != nil ||
		src.Zone() != "" || dst.Zone() != "" || req.SrcPort < 0 || req.SrcPort > 65535 || req.DstPort < 0 || req.DstPort > 65535 ||
		(req.Protocol != "tcp" && req.Protocol != "udp" && req.Protocol != "icmp") {
		invalid(w, "送信元と宛先の空間、IP アドレス、ポート、プロトコルを確認してください。")
		return
	}
	if doc := s.document(w, r); doc != nil {
		var srcFound, dstFound bool
		for _, space := range doc.Spec.AddressSpaces {
			id := doc.ResourceID("addressSpaces", space.LogicalKey)
			srcFound = srcFound || req.SrcSpaceID == space.LogicalKey || req.SrcSpaceID == id
			dstFound = dstFound || req.DstSpaceID == space.LogicalKey || req.DstSpaceID == id
		}
		if !srcFound {
			invalid(w, "送信元のアドレス空間が見つかりません。スナップショット内の空間を指定してください。")
			return
		}
		if !dstFound {
			invalid(w, "宛先のアドレス空間が見つかりません。スナップショット内の空間を指定してください。")
			return
		}
		writeJSON(w, http.StatusOK, simulation.Trace(doc, req))
	}
}

func validSpaceKey(value string) bool {
	// 論理キーの上限はスナップショットのスキーマに合わせる。
	return len(value) <= 63 && strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) == -1
}

func viewKind(w http.ResponseWriter, r *http.Request) string {
	kind := r.PathValue("viewKind")
	switch kind {
	case "overview", "logical", "ipam", "routing", "trace":
		return kind
	default:
		invalid(w, "有効なビューの種類を指定してください。")
		return ""
	}
}

func (s *server) view(w http.ResponseWriter, r *http.Request) {
	kind := viewKind(w, r)
	if kind == "" {
		return
	}
	doc := s.document(w, r)
	if doc == nil {
		return
	}
	raw, err := s.store.Layout(r.Context(), workspaceID(r), snapshotID(r), kind)
	if err != nil && !errors.Is(err, postgres.ErrNotFound) {
		handleError(w, err)
		return
	}
	var layout model.Layout
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &layout); err != nil {
			handleError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, topology.Project(doc, kind, layout))
}

func (s *server) saveLayout(w http.ResponseWriter, r *http.Request) {
	kind := viewKind(w, r)
	if kind == "" {
		return
	}
	var layout struct {
		NodePositions map[string]struct {
			X *float64 `json:"x"`
			Y *float64 `json:"y"`
		} `json:"nodePositions"`
		CollapsedNodes []string `json:"collapsedNodes"`
		Viewport       *struct {
			X    *float64 `json:"x"`
			Y    *float64 `json:"y"`
			Zoom float64  `json:"zoom"`
		} `json:"viewport"`
	}
	if !readJSON(w, r, &layout) {
		return
	}
	if layout.NodePositions == nil || layout.CollapsedNodes == nil || layout.Viewport == nil ||
		layout.Viewport.X == nil || layout.Viewport.Y == nil || layout.Viewport.Zoom <= 0 {
		invalid(w, "座標、折りたたみノード、表示範囲を指定してください。")
		return
	}
	for id, pos := range layout.NodePositions {
		if id == "" || pos.X == nil || pos.Y == nil {
			invalid(w, "各ノードの識別子と座標を指定してください。")
			return
		}
	}
	raw, err := json.Marshal(layout)
	if err == nil {
		err = s.store.SaveLayout(r.Context(), workspaceID(r), snapshotID(r), kind, raw)
	}
	respond(w, http.StatusNoContent, nil, err)
}

func (s *server) importSnapshot(w http.ResponseWriter, r *http.Request) {
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err != nil {
		bodyError(w, err)
		return
	}
	doc, err := model.Decode(bytes.NewReader(payload))
	if err != nil {
		invalid(w, "構成ファイルの形式または内容が不正です。")
		return
	}
	err = s.store.Replace(r.Context(), workspaceID(r), snapshotID(r), doc)
	respond(w, http.StatusNoContent, nil, err)
}

func (s *server) exportSnapshot(w http.ResponseWriter, r *http.Request) {
	doc := s.document(w, r)
	if doc == nil {
		return
	}
	if acceptsJSON(r.Header.Get("Accept")) {
		w.Header().Set("Content-Disposition", `attachment; filename="topology.json"`)
		writeJSON(w, http.StatusOK, struct {
			Document    *model.Snapshot              `json:"document"`
			ResourceIDs map[string]map[string]string `json:"resourceIds"`
		}{doc, doc.ResourceIDs})
		return
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		handleError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="topology.yaml"`)
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(data)
}

func acceptsJSON(accept string) bool {
	for item := range strings.SplitSeq(accept, ",") {
		media, _, _ := strings.Cut(item, ";")
		if strings.TrimSpace(media) == "application/json" {
			return true
		}
	}
	return false
}

func nonNil[T any](rows []T) []T {
	if rows == nil {
		return []T{}
	}
	return rows
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodySize))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		bodyError(w, err)
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		bodyError(w, err)
		return false
	}
	return true
}

func bodyError(w http.ResponseWriter, err error) {
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		problem(w, http.StatusRequestEntityTooLarge, "要求が大きすぎます", "取込データを 5 MiB 以下にしてください。")
		return
	}
	invalid(w, "要求本文の形式を確認してください。")
}

func respond(w http.ResponseWriter, status int, value any, err error) {
	switch {
	case err != nil:
		handleError(w, err)
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		writeJSON(w, status, value)
	}
}

func handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		problem(w, http.StatusNotFound, "対象が見つかりません", "指定したリソースは見つかりませんでした。")
	case errors.Is(err, postgres.ErrInvalid):
		invalid(w, "データが保存条件を満たしていません。")
	case errors.Is(err, postgres.ErrConflict):
		problem(w, http.StatusConflict, "操作が競合しました", "リソースの状態または参照関係を確認してください。")
	default:
		problem(w, http.StatusInternalServerError, "処理に失敗しました", "要求を完了できませんでした。")
	}
}

func forbidden(w http.ResponseWriter) {
	problem(w, http.StatusForbidden, "操作が拒否されました", "この操作を行う権限がありません。")
}

func invalid(w http.ResponseWriter, detail string) {
	problem(w, http.StatusBadRequest, "入力が不正です", detail)
}

func problem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
		Detail string `json:"detail"`
	}{"about:blank", title, status, detail})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		handleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
