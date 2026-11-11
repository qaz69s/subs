package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/clash-sub/clash-sub/internal/model"
)

const subCols = `id, name, note, token, node_scope, node_ids_json, scope_tags_json, template_id, default_format, expire_at, traffic_total, traffic_used, enabled, created_at, updated_at`

func scanSub(sc scanner) (*model.Sub, error) {
	var (
		s                  model.Sub
		ids, tags          string
		exp                sql.NullInt64
		enabled            int
		createdAt, updated int64
	)
	if err := sc.Scan(&s.ID, &s.Name, &s.Note, &s.Token, &s.NodeScope, &ids, &tags, &s.TemplateID, &s.DefaultFormat, &exp, &s.TrafficTotal, &s.TrafficUsed, &enabled, &createdAt, &updated); err != nil {
		return nil, err
	}
	s.NodeIDs = []int64{}
	s.ScopeTags = []string{}
	_ = json.Unmarshal([]byte(ids), &s.NodeIDs)
	_ = json.Unmarshal([]byte(tags), &s.ScopeTags)
	s.ExpireAt = ptrTime(exp)
	s.Enabled = enabled == 1
	s.CreatedAt, s.UpdatedAt = fromUnix(createdAt), fromUnix(updated)
	return &s, nil
}

// ListSubs returns all subscriptions, newest first.
func (s *Store) ListSubs(ctx context.Context, q Querier) ([]*model.Sub, error) {
	if q == nil {
		q = s.DB
	}
	rows, err := q.QueryContext(ctx, `SELECT `+subCols+` FROM subs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*model.Sub{}
	for rows.Next() {
		sub, err := scanSub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetSub loads one subscription.
func (s *Store) GetSub(ctx context.Context, q Querier, id int64) (*model.Sub, error) {
	if q == nil {
		q = s.DB
	}
	sub, err := scanSub(q.QueryRowContext(ctx, `SELECT `+subCols+` FROM subs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sub, err
}

// InsertSub inserts sub and sets its ID.
func (s *Store) InsertSub(ctx context.Context, q Querier, sub *model.Sub) error {
	if q == nil {
		q = s.DB
	}
	ids, _ := json.Marshal(nonNilIDs(sub.NodeIDs))
	tags, _ := json.Marshal(nonNilTags(sub.ScopeTags))
	now := time.Now()
	if sub.CreatedAt.IsZero() {
		sub.CreatedAt = now.UTC().Truncate(time.Second)
	}
	sub.UpdatedAt = now.UTC().Truncate(time.Second)
	res, err := q.ExecContext(ctx, `INSERT INTO subs(name, note, token, node_scope, node_ids_json, scope_tags_json, template_id, default_format, expire_at, traffic_total, traffic_used, enabled, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		sub.Name, sub.Note, sub.Token, sub.NodeScope, string(ids), string(tags), sub.TemplateID, subFormat(sub.DefaultFormat), nullUnix(sub.ExpireAt), sub.TrafficTotal, sub.TrafficUsed, boolInt(sub.Enabled), unix(sub.CreatedAt), unix(now))
	if err != nil {
		return err
	}
	sub.ID, err = res.LastInsertId()
	return err
}

// UpdateSub writes every mutable field.
func (s *Store) UpdateSub(ctx context.Context, q Querier, sub *model.Sub) error {
	if q == nil {
		q = s.DB
	}
	ids, _ := json.Marshal(nonNilIDs(sub.NodeIDs))
	tags, _ := json.Marshal(nonNilTags(sub.ScopeTags))
	now := time.Now()
	sub.UpdatedAt = now.UTC().Truncate(time.Second)
	res, err := q.ExecContext(ctx, `UPDATE subs SET name=?, note=?, token=?, node_scope=?, node_ids_json=?, scope_tags_json=?, template_id=?, default_format=?, expire_at=?, traffic_total=?, traffic_used=?, enabled=?, updated_at=? WHERE id=?`,
		sub.Name, sub.Note, sub.Token, sub.NodeScope, string(ids), string(tags), sub.TemplateID, subFormat(sub.DefaultFormat), nullUnix(sub.ExpireAt), sub.TrafficTotal, sub.TrafficUsed, boolInt(sub.Enabled), unix(now), sub.ID)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSub removes a subscription and its access logs.
func (s *Store) DeleteSub(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM subs WHERE id=?`, id)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM access_logs WHERE sub_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// CountSubsUsingTemplate counts subscriptions bound to a template.
func (s *Store) CountSubsUsingTemplate(ctx context.Context, id int64) (int, error) {
	var c int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM subs WHERE template_id=?`, id).Scan(&c)
	return c, err
}

func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// subFormat maps an unset default format to "auto".
func subFormat(f string) string {
	if f == "" {
		return model.SubFormatAuto
	}
	return f
}
