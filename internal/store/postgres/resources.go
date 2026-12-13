package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/jackc/pgx/v5"
)

type record map[string]any

type parentRef struct {
	collection string
	field      string
	column     string
}

type field struct {
	name             string
	column           string
	reference        string
	portRange        bool
	defaultValue     any
	inferredFromPool string
}

type resource struct {
	name       string
	insert     string
	remove     string
	selectRows string
	parent     parentRef
	fields     []field
}

func decodeJSON(raw []byte, v any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(v)
}

func unpack(v any) []any {
	items, _ := v.([]any)
	return items
}

type resourceIndex map[string]map[any]record

func normalize(snapshotID string, spec map[string][]record) (map[string][]record, error) {
	id := uuid.MustParse(snapshotID)
	index := make(resourceIndex, len(resources))
	items := make(map[string][]record, len(resources))
	for _, entity := range resources {
		index[entity.name] = make(map[any]record)
		add := func(item record, parent record) error {
			key, _ := item["logicalKey"].(string)
			if entity.name == "securityRules" {
				key = parent["logicalKey"].(string) + "/" + key
			}
			if key == "" || index[entity.name][key] != nil {
				return fmt.Errorf("%w: 無効または重複する論理キーです (%s)", ErrInvalid, entity.name)
			}
			item["id"] = uuid.NewSHA1(id, []byte(entity.name+"/"+key)).String()
			item["parent"] = parent
			items[entity.name] = append(items[entity.name], item)
			index[entity.name][key] = item
			return nil
		}
		if entity.parent.collection == "" {
			for _, item := range spec[entity.name] {
				if err := add(item, nil); err != nil {
					return nil, err
				}
			}
		} else {
			for _, parent := range items[entity.parent.collection] {
				for _, item := range unpack(parent[entity.parent.field]) {
					if err := add(item.(map[string]any), parent); err != nil {
						return nil, err
					}
				}
			}
		}
	}

	normalized := make(map[string][]record, len(resources))
	for _, entity := range resources {
		for _, item := range items[entity.name] {
			row := record{"id": item["id"], "snapshot_id": snapshotID}
			parent, _ := item["parent"].(record)
			if parent != nil {
				row[entity.parent.column] = parent["id"]
				if entity.name == "natPoolMembers" {
					row["address_space_id"] = index["addressSpaces"][parent["addressSpaceRef"]]["id"]
				}
			}
			for _, field := range entity.fields {
				value := item[field.name]
				if value == nil && field.inferredFromPool != "" {
					value = index["natPools"][item[field.inferredFromPool]]["addressSpaceRef"]
				}
				if value == nil {
					value = field.defaultValue
				}
				if value != nil && field.reference != "" {
					referenced := index[field.reference][value]
					if referenced == nil {
						return nil, fmt.Errorf("%w: %s の参照先が見つかりません (%s)", ErrInvalid, field.name, item["logicalKey"])
					}
					value = referenced["id"]
				}
				if value != nil && field.portRange {
					ports := value.(map[string]any)
					value = fmt.Sprintf("[%s,%s]", ports["from"], ports["to"])
				}
				row[field.column] = value
			}
			normalized[entity.name] = append(normalized[entity.name], row)
		}
	}
	for _, network := range items["networks"] {
		for i, key := range unpack(network["prefixRefs"]) {
			prefix := index["prefixes"][key]
			if prefix == nil {
				return nil, fmt.Errorf("%w: ネットワークのプレフィックス参照先が見つかりません", ErrInvalid)
			}
			normalized["networkPrefixes"] = append(normalized["networkPrefixes"], record{
				"snapshot_id": snapshotID, "network_id": network["id"], "prefix_id": prefix["id"],
				"address_space_id": index["addressSpaces"][network["addressSpaceRef"]]["id"], "is_primary": i == 0,
			})
		}
	}
	for _, attachment := range items["attachments"] {
		for _, key := range unpack(attachment["propagateTo"]) {
			table := index["routeTables"][key]
			if table == nil {
				return nil, fmt.Errorf("%w: 伝播先の経路テーブルが見つかりません", ErrInvalid)
			}
			normalized["routePropagations"] = append(normalized["routePropagations"], record{
				"snapshot_id": snapshotID, "attachment_id": attachment["id"], "route_table_id": table["id"],
				"enabled": true, "filter_policy": record{},
			})
		}
	}
	return normalized, nil
}

func snapshotRows(id string, doc *model.Snapshot) (map[string][]record, error) {
	if doc == nil || doc.Metadata.Name == "" {
		return nil, ErrInvalid
	}
	data, err := json.Marshal(doc.Spec)
	if err != nil {
		return nil, ErrInvalid
	}
	var spec map[string][]record
	if err := decodeJSON(data, &spec); err != nil {
		return nil, ErrInvalid
	}
	return normalize(id, spec)
}

// InMemorySnapshot applies the same reference checks and resource IDs as the database store.
func InMemorySnapshot(id string, source *model.Snapshot) (*model.Snapshot, error) {
	rows, err := snapshotRows(id, source)
	if err != nil {
		return nil, err
	}
	index := make(map[any]record)
	for _, entries := range rows {
		for _, row := range entries {
			if id := row["id"]; id != nil {
				index[id] = row
			}
		}
	}
	doc := *source
	doc.ResourceIDs = nil
	for _, entity := range resources {
		if len(entity.fields) == 0 {
			continue
		}
		for _, row := range rows[entity.name] {
			key := row["logical_key"].(string)
			if entity.parent.collection != "" {
				parent := index[row[entity.parent.column]]
				key = parent["logical_key"].(string) + "/" + key
			}
			doc.SetResourceID(entity.name, key, row["id"].(string))
		}
	}
	return &doc, nil
}

func replace(ctx context.Context, tx pgx.Tx, target Snapshot, doc *model.Snapshot) error {
	if target.IsImmutable {
		return ErrConflict
	}
	rows, err := snapshotRows(target.ID, doc)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE snapshots SET metadata = jsonb_set(metadata, '{document}', $2::jsonb)
		WHERE id = $1`, target.ID, doc.Metadata); err != nil {
		return err
	}
	for i := len(resources) - 1; i >= 0; i-- {
		if _, err := tx.Exec(ctx, resources[i].remove, target.ID); err != nil {
			return err
		}
	}
	for _, entity := range resources {
		if len(rows[entity.name]) > 0 {
			if _, err := tx.Exec(ctx, entity.insert, rows[entity.name]); err != nil {
				return err
			}
		}
	}
	return nil
}

func decodePortRange(value string) (model.PortRange, error) {
	from, end, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(value, "["), ")"), ",")
	if !ok {
		return model.PortRange{}, ErrDatabase
	}
	first, err := strconv.Atoi(from)
	if err != nil {
		return model.PortRange{}, ErrDatabase
	}
	last, err := strconv.Atoi(end)
	if err != nil {
		return model.PortRange{}, ErrDatabase
	}
	return model.PortRange{From: first, To: last - 1}, nil
}

func load(ctx context.Context, tx pgx.Tx, workspaceID, snapshotID string) (*model.Snapshot, error) {
	var metadata model.Metadata
	err := tx.QueryRow(ctx, `SELECT COALESCE(metadata -> 'document', jsonb_build_object('name', name, 'description', description))
		FROM snapshots WHERE workspace_id = $1 AND id = $2 FOR SHARE`, workspaceID, snapshotID).Scan(&metadata)
	if err != nil {
		return nil, err
	}
	normalized := make(map[string][]record, len(resources))
	index := make(map[any]record)
	for _, entity := range resources {
		rows, err := tx.Query(ctx, entity.selectRows, snapshotID)
		if err != nil {
			return nil, err
		}
		normalized[entity.name], err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (record, error) {
			var data []byte
			if err := row.Scan(&data); err != nil {
				return nil, err
			}
			var item record
			if err := decodeJSON(data, &item); err != nil {
				return nil, err
			}
			if id := item["id"]; id != nil {
				index[id] = item
			}
			return item, nil
		})
		if err != nil {
			return nil, err
		}
	}
	doc := &model.Snapshot{APIVersion: "astrolis.io/v1alpha1", Kind: "NetworkSnapshot", Metadata: metadata}
	spec, err := denormalize(doc, normalized, index)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	if err := decodeJSON(data, &doc.Spec); err != nil {
		return nil, err
	}
	return doc, nil
}

func denormalize(doc *model.Snapshot, normalized map[string][]record, index map[any]record) (map[string][]record, error) {
	spec := make(map[string][]record)
	converted := make(map[any]record)
	for _, entity := range resources {
		for _, row := range normalized[entity.name] {
			if len(entity.fields) == 0 {
				continue
			}
			item := make(record, len(entity.fields))
			for _, field := range entity.fields {
				value := row[field.column]
				if value == nil {
					continue
				}
				if field.reference != "" {
					value = index[value]["logical_key"]
					if value == nil {
						return nil, ErrDatabase
					}
				}
				if field.portRange {
					ports, err := decodePortRange(value.(string))
					if err != nil {
						return nil, err
					}
					value = ports
				}
				if field.name == "address" || strings.HasSuffix(field.name, "Ip") {
					value, _, _ = strings.Cut(value.(string), "/")
				}
				item[field.name] = value
			}
			key := item["logicalKey"].(string)
			if entity.parent.collection == "" {
				spec[entity.name] = append(spec[entity.name], item)
			} else {
				parent := converted[row[entity.parent.column]]
				parent[entity.parent.field] = append(unpack(parent[entity.parent.field]), item)
				key = parent["logicalKey"].(string) + "/" + key
			}
			doc.SetResourceID(entity.name, key, row["id"].(string))
			converted[row["id"]] = item
		}
	}
	for _, row := range normalized["networkPrefixes"] {
		network := converted[row["network_id"]]
		items := unpack(network["prefixRefs"])
		key := index[row["prefix_id"]]["logical_key"]
		if row["is_primary"] == true {
			items = append([]any{key}, items...)
		} else {
			items = append(items, key)
		}
		network["prefixRefs"] = items
	}
	for _, row := range normalized["routePropagations"] {
		if row["enabled"] != true {
			continue
		}
		attachment := converted[row["attachment_id"]]
		attachment["propagateTo"] = append(unpack(attachment["propagateTo"]), index[row["route_table_id"]]["logical_key"])
	}
	return spec, nil
}
