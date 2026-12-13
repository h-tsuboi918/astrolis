package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/store/postgres"
)

type resource struct {
	ID   string          `json:"id"`
	Spec json.RawMessage `json:"spec"`
}

type documentParts struct {
	APIVersion string                       `json:"apiVersion"`
	Kind       string                       `json:"kind"`
	Metadata   model.Metadata               `json:"metadata"`
	Spec       map[string][]json.RawMessage `json:"spec"`
}

func splitDocument(doc *model.Snapshot) (documentParts, error) {
	parts := documentParts{
		APIVersion: doc.APIVersion, Kind: doc.Kind, Metadata: doc.Metadata,
		Spec: make(map[string][]json.RawMessage),
	}
	data, err := json.Marshal(doc.Spec)
	if err == nil {
		err = json.Unmarshal(data, &parts.Spec)
	}
	return parts, err
}

func logicalKey(raw json.RawMessage) string {
	var row struct {
		Key string `json:"logicalKey"`
	}
	_ = json.Unmarshal(raw, &row)
	return row.Key
}

func (s *server) listResources(group string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		doc := s.document(w, r)
		if doc == nil {
			return
		}
		parts, err := splitDocument(doc)
		if err != nil {
			handleError(w, err)
			return
		}
		rows := make([]resource, 0, len(parts.Spec[group]))
		for _, entry := range parts.Spec[group] {
			rows = append(rows, resource{ID: doc.ResourceID(group, logicalKey(entry)), Spec: entry})
		}
		writeJSON(w, http.StatusOK, rows)
	}
}

func (s *server) getResource(group string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("resourceId")
		if !validID(id) {
			invalid(w, "リソースの識別子に UUID を指定してください。")
			return
		}
		doc := s.document(w, r)
		if doc == nil {
			return
		}
		parts, err := splitDocument(doc)
		if err != nil {
			handleError(w, err)
			return
		}
		for _, row := range parts.Spec[group] {
			if doc.ResourceID(group, logicalKey(row)) == id {
				writeJSON(w, http.StatusOK, resource{ID: id, Spec: row})
				return
			}
		}
		handleError(w, postgres.ErrNotFound)
	}
}

func (s *server) editResource(group string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("resourceId")
		if r.Method != http.MethodPost && !validID(id) {
			invalid(w, "リソースの識別子に UUID を指定してください。")
			return
		}
		var change map[string]json.RawMessage
		if r.Method != http.MethodDelete {
			if !readJSON(w, r, &change) {
				return
			}
			if len(change) == 0 {
				invalid(w, "変更するフィールドを指定してください。")
				return
			}
		}
		var result resource
		err := s.store.Update(r.Context(), workspaceID(r), snapshotID(r), func(doc *model.Snapshot) (*model.Snapshot, error) {
			parts, err := splitDocument(doc)
			if err != nil {
				return nil, err
			}
			rows := parts.Spec[group]
			index := slices.IndexFunc(rows, func(row json.RawMessage) bool {
				return doc.ResourceID(group, logicalKey(row)) == id
			})
			if r.Method != http.MethodPost && index < 0 {
				return nil, postgres.ErrNotFound
			}
			switch r.Method {
			case http.MethodPost:
				result.Spec, err = json.Marshal(change)
				rows = append(rows, result.Spec)
			case http.MethodPatch:
				var embedded map[string]json.RawMessage
				if err := json.Unmarshal(rows[index], &embedded); err != nil {
					return nil, err
				}
				for field, value := range change {
					embedded[field] = value
				}
				result.Spec, err = json.Marshal(embedded)
				rows[index] = result.Spec
			case http.MethodDelete:
				rows = slices.Delete(rows, index, index+1)
			}
			if err != nil {
				return nil, err
			}
			if len(rows) == 0 {
				delete(parts.Spec, group)
			} else {
				parts.Spec[group] = rows
			}
			payload, err := json.Marshal(parts)
			if err != nil {
				return nil, err
			}
			updated, err := model.Decode(bytes.NewReader(payload))
			if err != nil {
				return nil, postgres.ErrInvalid
			}
			updated.ResourceIDs = doc.ResourceIDs
			return updated, nil
		})
		if err != nil {
			handleError(w, err)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		doc := s.document(w, r)
		if doc == nil {
			return
		}
		result.ID = doc.ResourceID(group, logicalKey(result.Spec))
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		writeJSON(w, status, result)
	}
}

type difference struct {
	Key    string `json:"logicalKey"`
	Group  string `json:"resourceType"`
	Change string `json:"change"`
}

func (s *server) diff(w http.ResponseWriter, r *http.Request) {
	compare := r.URL.Query().Get("compareWith")
	if !validID(compare) {
		invalid(w, "比較先のスナップショットの識別子に UUID を指定してください。")
		return
	}
	doc := s.document(w, r)
	if doc == nil {
		return
	}
	other, err := s.store.Load(r.Context(), workspaceID(r), compare)
	if err != nil {
		handleError(w, err)
		return
	}
	current, err := splitDocument(doc)
	if err != nil {
		handleError(w, err)
		return
	}
	previous, err := splitDocument(other)
	if err != nil {
		handleError(w, err)
		return
	}
	type key struct{ group, resource string }
	before := make(map[key]json.RawMessage)
	for group, rows := range previous.Spec {
		for _, row := range rows {
			before[key{group, logicalKey(row)}] = row
		}
	}
	changes := []difference{}
	for group, rows := range current.Spec {
		for _, row := range rows {
			id := key{group, logicalKey(row)}
			old, exists := before[id]
			switch {
			case !exists:
				changes = append(changes, difference{id.resource, group, "added"})
			case !bytes.Equal(row, old):
				changes = append(changes, difference{id.resource, group, "modified"})
			}
			delete(before, id)
		}
	}
	for id := range before {
		changes = append(changes, difference{id.resource, id.group, "removed"})
	}
	slices.SortFunc(changes, func(a, b difference) int {
		if a.Group == b.Group {
			return bytes.Compare([]byte(a.Key), []byte(b.Key))
		}
		return bytes.Compare([]byte(a.Group), []byte(b.Group))
	})
	writeJSON(w, http.StatusOK, changes)
}
