package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const nodeCols = `id, name, type, server, port, params_json, raw, tags, enabled, sort, source_id, created_at, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanNode(sc scanner) (*model.Node, error) {
	var (
		n                   model.Node
		params, tags        string
		enabled             int
		src                 sql.NullInt64
		createdAt, updateAt int64
	)
	if err := sc.Scan(&n.ID, &n.Name, &n.Type, &n.Server, &n.Port, &params, &n.Raw, &tags, &enabled, &n.Sort, &src, &createdAt, &updateAt); err != nil {
		return nil, err
	}
	n.Params = map[string]any{}
	if err := json.Unmarshal([]byte(params), &n.Params); err != nil {
		return nil, fmt.Errorf("node %d params: %w", n.ID, err)
	}
	n.Params = parser.NormalizeMap(n.Params)
	n.Tags = []string{}
	_ = json.Unmarshal([]byte(tags), &n.Tags)
	n.Enabled = enabled == 1
	if src.Valid {
		v := src.Int64
		n.SourceID = &v
	}
	n.CreatedAt, n.UpdatedAt = fromUnix(createdAt), fromUnix(updateAt)
	return &n, nil
}

// NodeFilter narrows ListNodes.
type NodeFilter struct {
	Q       string
	Group   string
	Enabled *bool
	OnlyIDs []int64
}

// ListNodes returns nodes ordered by sort, id.
func (s *Store) ListNodes(ctx context.Context, q Querier, f NodeFilter) ([]*model.Node, error) {
	if q == nil {
		q = s.DB
	}
	var (
		where []string
		args  []any
	)
	if f.Q != "" {
		where = append(where, `(name LIKE ? ESCAPE '\' OR server LIKE ? ESCAPE '\' OR type = ?)`)
		like := "%" + escapeLike(f.Q) + "%"
		args = append(args, like, like, strings.ToLower(f.Q))
	}
	if f.Group != "" {
		where = append(where, `EXISTS (SELECT 1 FROM json_each(nodes.tags) WHERE json_each.value = ? COLLATE NOCASE)`)
		args = append(args, f.Group)
	}
	if f.Enabled != nil {
		where = append(where, `enabled = ?`)
		args = append(args, boolInt(*f.Enabled))
	}
	if f.OnlyIDs != nil {
		if len(f.OnlyIDs) == 0 {
			return []*model.Node{}, nil
		}
		where = append(where, `id IN (SELECT value FROM json_each(?))`)
		b, _ := json.Marshal(f.OnlyIDs)
		args = append(args, string(b))
	}
	query := `SELECT ` + nodeCols + ` FROM nodes`
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}
	query += ` ORDER BY sort, id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*model.Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// GetNode loads one node.
func (s *Store) GetNode(ctx context.Context, q Querier, id int64) (*model.Node, error) {
	if q == nil {
		q = s.DB
	}
	n, err := scanNode(q.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return n, err
}

// NodeNames returns every node name (for de-duplication).
func (s *Store) NodeNames(ctx context.Context, q Querier) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name FROM nodes`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[name] = id
	}
	return out, rows.Err()
}

// MaxNodeSort returns the largest sort value.
func (s *Store) MaxNodeSort(ctx context.Context, q Querier) (int64, error) {
	var v int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort), 0) FROM nodes`).Scan(&v)
	return v, err
}

// InsertNode inserts n and sets n.ID.
func (s *Store) InsertNode(ctx context.Context, q Querier, n *model.Node) error {
	params, err := json.Marshal(n.Params)
	if err != nil {
		return err
	}
	tags, _ := json.Marshal(nonNilTags(n.Tags))
	now := time.Now()
	n.CreatedAt, n.UpdatedAt = now.UTC().Truncate(time.Second), now.UTC().Truncate(time.Second)
	var src any
	if n.SourceID != nil {
		src = *n.SourceID
	}
	res, err := q.ExecContext(ctx, `INSERT INTO nodes(name, type, server, port, params_json, raw, tags, enabled, sort, source_id, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		n.Name, n.Type, n.Server, n.Port, string(params), n.Raw, string(tags), boolInt(n.Enabled), n.Sort, src, unix(now), unix(now))
	if err != nil {
		return err
	}
	n.ID, err = res.LastInsertId()
	return err
}

// UpdateNode writes every mutable field of n.
func (s *Store) UpdateNode(ctx context.Context, q Querier, n *model.Node) error {
	params, err := json.Marshal(n.Params)
	if err != nil {
		return err
	}
	tags, _ := json.Marshal(nonNilTags(n.Tags))
	now := time.Now()
	n.UpdatedAt = now.UTC().Truncate(time.Second)
	res, err := q.ExecContext(ctx, `UPDATE nodes SET name=?, type=?, server=?, port=?, params_json=?, raw=?, tags=?, enabled=?, sort=?, updated_at=? WHERE id=?`,
		n.Name, n.Type, n.Server, n.Port, string(params), n.Raw, string(tags), boolInt(n.Enabled), n.Sort, unix(now), n.ID)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteNodes deletes nodes by id and returns how many were removed.
func (s *Store) DeleteNodes(ctx context.Context, q Querier, ids []int64) (int64, error) {
	b, _ := json.Marshal(ids)
	res, err := q.ExecContext(ctx, `DELETE FROM nodes WHERE id IN (SELECT value FROM json_each(?))`, string(b))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n > 0 {
		if _, err := s.PruneSubNodeIDs(ctx, q); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// PruneSubNodeIDs drops ids of nodes that no longer exist from every
// subscription's manual selection. Returns the number of subs changed.
func (s *Store) PruneSubNodeIDs(ctx context.Context, q Querier) (int64, error) {
	res, err := q.ExecContext(ctx, `UPDATE subs SET node_ids_json = COALESCE((
		SELECT json_group_array(j.value) FROM json_each(subs.node_ids_json) j
		WHERE j.value IN (SELECT id FROM nodes)), '[]')
	WHERE EXISTS (SELECT 1 FROM json_each(subs.node_ids_json) j WHERE j.value NOT IN (SELECT id FROM nodes))`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetNodesEnabled toggles nodes by id.
func (s *Store) SetNodesEnabled(ctx context.Context, q Querier, ids []int64, enabled bool) (int64, error) {
	b, _ := json.Marshal(ids)
	res, err := q.ExecContext(ctx, `UPDATE nodes SET enabled=?, updated_at=? WHERE id IN (SELECT value FROM json_each(?))`, boolInt(enabled), time.Now().Unix(), string(b))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReorderNodes assigns sort = position for the given ids.
func (s *Store) ReorderNodes(ctx context.Context, q Querier, ids []int64) error {
	for i, id := range ids {
		if _, err := q.ExecContext(ctx, `UPDATE nodes SET sort=? WHERE id=?`, (i+1)*10, id); err != nil {
			return err
		}
	}
	return nil
}

// AllTags returns distinct tags with node counts.
func (s *Store) AllTags(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT json_each.value, COUNT(*) FROM nodes, json_each(nodes.tags) GROUP BY json_each.value ORDER BY json_each.value`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var c int
		if err := rows.Scan(&t, &c); err != nil {
			return nil, err
		}
		out[t] = c
	}
	return out, rows.Err()
}

// CountNodes returns total and enabled node counts.
func (s *Store) CountNodes(ctx context.Context) (total, enabled int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(enabled),0) FROM nodes`).Scan(&total, &enabled)
	return
}

func nonNilTags(t []string) []string {
	if t == nil {
		return []string{}
	}
	return t
}

// IDsToString renders ids for logging.
func IDsToString(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}
