package demo

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/h-tsuboi918/astrolis/examples"
	"github.com/h-tsuboi918/astrolis/internal/api"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/store/postgres"
)

const (
	workspaceID = "00000000-0000-4000-8000-000000000001"
	workingID   = "00000000-0000-4000-8000-000000000002"
)

var workspace = postgres.Workspace{
	ID: workspaceID, Slug: "default", Name: "東京・マルチクラウド検証ワークスペース",
}

type Engine struct {
	mu      sync.Mutex
	store   memoryStore
	handler http.Handler
}

func New() *Engine {
	e := &Engine{}
	e.reset()
	e.handler = api.DemoHandler(&e.store)
	return e
}

func (e *Engine) reset() {
	doc, err := model.Decode(strings.NewReader(examples.HybridOverlappingNAT))
	if err != nil {
		panic(err)
	}
	doc, err = postgres.InMemorySnapshot(workingID, doc)
	if err != nil {
		panic(err)
	}
	e.store.snapshots = []snapshot{{
		info: postgres.Snapshot{ID: workingID, WorkspaceID: workspaceID, Name: "working", Kind: "working"},
		doc:  doc, layouts: make(map[string]json.RawMessage),
	}}
}

func (e *Engine) Handle(method, path, body, accept string) (status int, contentType string, responseBody string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if method == http.MethodPost && path == "/demo/reset" {
		e.reset()
		return http.StatusNoContent, "", ""
	}
	req, err := http.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if err != nil {
		return http.StatusBadRequest, "application/problem+json", `{"type":"about:blank","title":"入力が不正です","status":400,"detail":"指定された URL を確認してください。"}`
	}
	req.Header.Set("Accept", accept)
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	return res.Code, res.Header().Get("Content-Type"), res.Body.String()
}

type snapshot struct {
	info    postgres.Snapshot
	doc     *model.Snapshot
	layouts map[string]json.RawMessage
}

// memoryStore is accessed under Engine.mu. Stored documents are replaced as a unit.
type memoryStore struct {
	snapshots []snapshot
}

func (s *memoryStore) ListWorkspaces(context.Context, ...string) ([]postgres.Workspace, error) {
	return []postgres.Workspace{workspace}, nil
}

func (s *memoryStore) CreateWorkspace(context.Context, string, string) (postgres.Workspace, error) {
	return postgres.Workspace{}, postgres.ErrInvalid
}

func (s *memoryStore) Workspace(_ context.Context, w string) (postgres.Workspace, error) {
	if w != workspaceID {
		return postgres.Workspace{}, postgres.ErrNotFound
	}
	return workspace, nil
}

func (s *memoryStore) ListSnapshots(_ context.Context, w string) ([]postgres.Snapshot, error) {
	if w != workspaceID {
		return nil, postgres.ErrNotFound
	}
	rows := make([]postgres.Snapshot, 0, len(s.snapshots))
	for _, item := range s.snapshots {
		rows = append(rows, item.info)
	}
	return rows, nil
}

func (s *memoryStore) find(w, id string) (*snapshot, error) {
	if w == workspaceID {
		for i := range s.snapshots {
			if s.snapshots[i].info.ID == id {
				return &s.snapshots[i], nil
			}
		}
	}
	return nil, postgres.ErrNotFound
}

func (s *memoryStore) CreateSnapshot(_ context.Context, w, name, kind, base string) (postgres.Snapshot, error) {
	if w != workspaceID {
		return postgres.Snapshot{}, postgres.ErrNotFound
	}
	info := postgres.Snapshot{ID: uuid.NewString(), WorkspaceID: w, Name: name, Kind: kind, IsImmutable: kind != "working"}
	doc := &model.Snapshot{APIVersion: "astrolis.io/v1alpha1", Kind: "NetworkSnapshot", Metadata: model.Metadata{Name: name}}
	layouts := make(map[string]json.RawMessage)
	if base != "" {
		original, err := s.find(w, base)
		if err != nil {
			return postgres.Snapshot{}, err
		}
		doc = original.doc
		maps.Copy(layouts, original.layouts)
	}
	doc, err := postgres.InMemorySnapshot(info.ID, doc)
	if err != nil {
		return postgres.Snapshot{}, err
	}
	s.snapshots = append(s.snapshots, snapshot{info: info, doc: doc, layouts: layouts})
	return info, nil
}

func (s *memoryStore) Snapshot(_ context.Context, w, id string) (postgres.Snapshot, error) {
	item, err := s.find(w, id)
	if err != nil {
		return postgres.Snapshot{}, err
	}
	return item.info, nil
}

func (s *memoryStore) Load(_ context.Context, w, id string) (*model.Snapshot, error) {
	item, err := s.find(w, id)
	if err != nil {
		return nil, err
	}
	return item.doc, nil
}

func (s *memoryStore) Replace(ctx context.Context, w, id string, doc *model.Snapshot) error {
	return s.Update(ctx, w, id, func(*model.Snapshot) (*model.Snapshot, error) { return doc, nil })
}

func (s *memoryStore) Update(_ context.Context, w, id string, edit func(*model.Snapshot) (*model.Snapshot, error)) error {
	item, err := s.find(w, id)
	if err != nil {
		return err
	}
	if item.info.IsImmutable {
		return postgres.ErrConflict
	}
	doc, err := edit(item.doc)
	if err != nil {
		return err
	}
	doc, err = postgres.InMemorySnapshot(id, doc)
	if err == nil {
		item.doc = doc
	}
	return err
}

func (s *memoryStore) Layout(_ context.Context, w, id, kind string) (json.RawMessage, error) {
	item, err := s.find(w, id)
	if err != nil {
		return nil, err
	}
	return item.layouts[kind], nil
}

func (s *memoryStore) SaveLayout(_ context.Context, w, id, kind string, layout json.RawMessage) error {
	item, err := s.find(w, id)
	if err != nil {
		return err
	}
	item.layouts[kind] = layout
	return nil
}
