package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound = errors.New("対象が見つかりません")
	ErrConflict = errors.New("既存のデータと競合しています")
	ErrInvalid  = errors.New("データが保存条件を満たしていません")
	ErrDatabase = errors.New("データベースの操作に失敗しました")
)

type Workspace struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type Snapshot struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	IsImmutable bool   `json:"isImmutable"`
}

type Store struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, errors.New("データベース接続先が設定されていません")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, errors.New("データベース接続設定が無効です")
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

func publicError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrConflict), errors.Is(err, ErrInvalid), errors.Is(err, ErrDatabase):
		return err
	case errors.As(err, &pgErr):
		switch pgErr.Code {
		case "23505":
			return ErrConflict
		case "23502", "23503", "23514", "22P02", "22003", "22000", "22023":
			return ErrInvalid
		}
	}
	return ErrDatabase
}

func (s *Store) Migrate(ctx context.Context) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(4726762016042586)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		up, _, _ := strings.Cut(migrations.InitialSchema, "-- +goose Down")
		steps := []string{up, migrations.WorkspaceDirectoryAndSecurityRuleKeys}
		for index, sql := range steps {
			version := index + 1
			var applied bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&applied)
			if err != nil {
				return err
			}
			if applied {
				continue
			}
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("マイグレーションに失敗しました: %w", publicError(err))
	}
	return nil
}

func (s *Store) scoped(ctx context.Context, workspaceID string, fn func(pgx.Tx) error) error {
	if _, err := uuid.Parse(workspaceID); err != nil {
		return ErrNotFound
	}
	return publicError(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.current_workspace_id', $1, true)`, workspaceID); err != nil {
			return err
		}
		return fn(tx)
	}))
}

func (s *Store) CreateWorkspace(ctx context.Context, slug, name string) (Workspace, error) {
	if strings.TrimSpace(slug) == "" || strings.TrimSpace(name) == "" {
		return Workspace{}, ErrInvalid
	}
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("astrolis:workspace:"+slug)).String()
	result := Workspace{ID: id, Slug: slug, Name: name}
	err := s.scoped(ctx, id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO workspaces (id, slug, name) VALUES ($1, $2, $3)`, id, slug, name); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO astrolis_workspace_directory (workspace_id) VALUES ($1)`, id)
		return err
	})
	return result, err
}

func (s *Store) WorkspaceBySlug(ctx context.Context, slug string) (Workspace, error) {
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("astrolis:workspace:"+slug)).String()
	workspace, err := s.Workspace(ctx, id)
	if err == nil && workspace.Slug != slug {
		return Workspace{}, ErrNotFound
	}
	return workspace, err
}

func (s *Store) Workspace(ctx context.Context, id string) (Workspace, error) {
	var result Workspace
	err := s.scoped(ctx, id, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id::text, slug, name FROM workspaces WHERE id = $1`, id).Scan(&result.ID, &result.Slug, &result.Name)
	})
	return result, err
}

func (s *Store) ListWorkspaces(ctx context.Context, ids ...string) ([]Workspace, error) {
	if ids == nil {
		rows, err := s.pool.Query(ctx, `SELECT workspace_id::text FROM astrolis_workspace_directory ORDER BY workspace_id`)
		if err != nil {
			return nil, publicError(err)
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, publicError(err)
		}
	}
	result := make([]Workspace, 0, len(ids))
	for _, id := range ids {
		workspace, err := s.Workspace(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result = append(result, workspace)
	}
	return result, nil
}

func readSnapshot(row pgx.Row) (Snapshot, error) {
	var result Snapshot
	err := row.Scan(&result.ID, &result.WorkspaceID, &result.Name, &result.Kind, &result.IsImmutable)
	return result, err
}

func snapshot(ctx context.Context, tx pgx.Tx, workspaceID, snapshotID string) (Snapshot, error) {
	return readSnapshot(tx.QueryRow(ctx, `SELECT id::text, workspace_id::text, name, kind, is_immutable
		FROM snapshots WHERE workspace_id = $1 AND id = $2`, workspaceID, snapshotID))
}

func (s *Store) Snapshot(ctx context.Context, workspaceID, snapshotID string) (Snapshot, error) {
	if _, err := uuid.Parse(snapshotID); err != nil {
		return Snapshot{}, ErrNotFound
	}
	var result Snapshot
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		result, err = snapshot(ctx, tx, workspaceID, snapshotID)
		return err
	})
	return result, err
}

func (s *Store) SnapshotByName(ctx context.Context, workspaceID, name string) (Snapshot, error) {
	var result Snapshot
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		result, err = readSnapshot(tx.QueryRow(ctx, `SELECT id::text, workspace_id::text, name, kind, is_immutable
			FROM snapshots WHERE workspace_id = $1 AND name = $2
			ORDER BY (kind = 'working') DESC, created_at DESC, id LIMIT 1`, workspaceID, name))
		return err
	})
	return result, err
}

func (s *Store) ListSnapshots(ctx context.Context, workspaceID string) ([]Snapshot, error) {
	result := []Snapshot{}
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, workspace_id::text, name, kind, is_immutable
			FROM snapshots WHERE workspace_id = $1 ORDER BY created_at, id`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := readSnapshot(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	return result, err
}

func createSnapshot(ctx context.Context, tx pgx.Tx, workspaceID, name, kind, baseSnapshotID string) (Snapshot, error) {
	return readSnapshot(tx.QueryRow(ctx, `INSERT INTO snapshots (workspace_id, name, kind, is_immutable, base_snapshot_id)
		VALUES ($1, $2, $3, $3 <> 'working', NULLIF($4,'')::uuid)
		RETURNING id::text, workspace_id::text, name, kind, is_immutable`, workspaceID, name, kind, baseSnapshotID))
}

func (s *Store) CreateSnapshot(ctx context.Context, workspaceID, name, kind, baseSnapshotID string) (Snapshot, error) {
	if strings.TrimSpace(name) == "" {
		return Snapshot{}, ErrInvalid
	}
	var result Snapshot
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		result, err = createSnapshot(ctx, tx, workspaceID, name, kind, baseSnapshotID)
		if err != nil || baseSnapshotID == "" {
			return err
		}
		doc, err := load(ctx, tx, workspaceID, baseSnapshotID)
		if err != nil {
			return err
		}
		target := result
		target.IsImmutable = false
		if err := replace(ctx, tx, target, doc); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO diagram_layouts (snapshot_id, logical_key, view_kind, node_positions, collapsed_nodes, viewport)
			SELECT $1, logical_key, view_kind, node_positions, collapsed_nodes, viewport
			FROM diagram_layouts WHERE snapshot_id = $2`, result.ID, baseSnapshotID)
		return err
	})
	return result, err
}

func (s *Store) Import(ctx context.Context, workspaceID, name string, doc *model.Snapshot) (Snapshot, error) {
	if strings.TrimSpace(name) == "" {
		return Snapshot{}, ErrInvalid
	}
	var result Snapshot
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		var workspace string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE id = $1 FOR UPDATE`, workspaceID).Scan(&workspace); err != nil {
			return err
		}
		var err error
		result, err = readSnapshot(tx.QueryRow(ctx, `SELECT id::text, workspace_id::text, name, kind, is_immutable
			FROM snapshots WHERE workspace_id = $1 AND name = $2 AND kind = 'working'
			ORDER BY created_at, id LIMIT 1 FOR UPDATE`, workspaceID, name))
		if errors.Is(err, pgx.ErrNoRows) {
			result, err = createSnapshot(ctx, tx, workspaceID, name, "working", "")
		}
		if err != nil {
			return err
		}
		return replace(ctx, tx, result, doc)
	})
	return result, err
}

func lockSnapshot(ctx context.Context, tx pgx.Tx, workspaceID, snapshotID string) (Snapshot, error) {
	if _, err := uuid.Parse(snapshotID); err != nil {
		return Snapshot{}, ErrNotFound
	}
	return readSnapshot(tx.QueryRow(ctx, `SELECT id::text, workspace_id::text, name, kind, is_immutable
		FROM snapshots WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, workspaceID, snapshotID))
}

func (s *Store) Replace(ctx context.Context, workspaceID, snapshotID string, doc *model.Snapshot) error {
	return s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		target, err := lockSnapshot(ctx, tx, workspaceID, snapshotID)
		if err != nil {
			return err
		}
		return replace(ctx, tx, target, doc)
	})
}

func (s *Store) Update(ctx context.Context, workspaceID, snapshotID string, edit func(*model.Snapshot) (*model.Snapshot, error)) error {
	var editErr error
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		target, err := lockSnapshot(ctx, tx, workspaceID, snapshotID)
		if err != nil {
			return err
		}
		if target.IsImmutable {
			return ErrConflict
		}
		doc, err := load(ctx, tx, workspaceID, snapshotID)
		if err != nil {
			return err
		}
		doc, editErr = edit(doc)
		if editErr != nil {
			return editErr
		}
		return replace(ctx, tx, target, doc)
	})
	if editErr != nil {
		return editErr
	}
	return err
}

func (s *Store) Load(ctx context.Context, workspaceID, snapshotID string) (*model.Snapshot, error) {
	var result *model.Snapshot
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		result, err = load(ctx, tx, workspaceID, snapshotID)
		return err
	})
	return result, err
}

func (s *Store) Layout(ctx context.Context, workspaceID, snapshotID, kind string) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT jsonb_build_object('nodePositions', COALESCE(l.node_positions, '{}'::jsonb),
			'collapsedNodes', COALESCE(l.collapsed_nodes, '[]'::jsonb), 'viewport', COALESCE(l.viewport, '{}'::jsonb))
			FROM snapshots s LEFT JOIN diagram_layouts l ON l.snapshot_id = s.id AND l.view_kind = $3
			WHERE s.workspace_id = $1 AND s.id = $2`, workspaceID, snapshotID, kind).Scan(&result)
	})
	return result, err
}

func (s *Store) SaveLayout(ctx context.Context, workspaceID, snapshotID, kind string, layout json.RawMessage) error {
	return s.scoped(ctx, workspaceID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO diagram_layouts (snapshot_id, logical_key, view_kind, node_positions, collapsed_nodes, viewport)
			SELECT id, $3, $3, $4::jsonb -> 'nodePositions', $4::jsonb -> 'collapsedNodes', $4::jsonb -> 'viewport'
			FROM snapshots WHERE workspace_id = $1 AND id = $2
			ON CONFLICT (snapshot_id, view_kind) DO UPDATE SET node_positions = EXCLUDED.node_positions,
			collapsed_nodes = EXCLUDED.collapsed_nodes, viewport = EXCLUDED.viewport, updated_at = now()`,
			workspaceID, snapshotID, kind, layout)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}
