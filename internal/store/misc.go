package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/clash-sub/clash-sub/internal/model"
)

// ---------- templates ----------

const tplCols = `id, name, format, content, token, builtin, created_at, updated_at`

func scanTemplate(sc scanner) (*model.Template, error) {
	var (
		t       model.Template
		builtin int
		c, u    int64
	)
	if err := sc.Scan(&t.ID, &t.Name, &t.Format, &t.Content, &t.Token, &builtin, &c, &u); err != nil {
		return nil, err
	}
	t.Builtin = builtin == 1
	t.CreatedAt, t.UpdatedAt = fromUnix(c), fromUnix(u)
	return &t, nil
}

// ListTemplates returns all templates (builtin first).
func (s *Store) ListTemplates(ctx context.Context, q Querier) ([]*model.Template, error) {
	if q == nil {
		q = s.DB
	}
	rows, err := q.QueryContext(ctx, `SELECT `+tplCols+` FROM templates ORDER BY builtin DESC, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*model.Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetTemplate loads one template.
func (s *Store) GetTemplate(ctx context.Context, q Querier, id int64) (*model.Template, error) {
	if q == nil {
		q = s.DB
	}
	t, err := scanTemplate(q.QueryRowContext(ctx, `SELECT `+tplCols+` FROM templates WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

// InsertTemplate inserts t and sets its ID.
func (s *Store) InsertTemplate(ctx context.Context, q Querier, t *model.Template) error {
	if q == nil {
		q = s.DB
	}
	now := time.Now()
	t.CreatedAt, t.UpdatedAt = now.UTC().Truncate(time.Second), now.UTC().Truncate(time.Second)
	res, err := q.ExecContext(ctx, `INSERT INTO templates(name, format, content, token, builtin, created_at, updated_at) VALUES(?,?,?,?,?,?,?)`, t.Name, cfgFormat(t.Format), t.Content, t.Token, boolInt(t.Builtin), unix(now), unix(now))
	if err != nil {
		return err
	}
	t.ID, err = res.LastInsertId()
	return err
}

// UpdateTemplate updates name and content.
func (s *Store) UpdateTemplate(ctx context.Context, t *model.Template) error {
	now := time.Now()
	t.UpdatedAt = now.UTC().Truncate(time.Second)
	res, err := s.DB.ExecContext(ctx, `UPDATE templates SET name=?, format=?, content=?, updated_at=? WHERE id=?`, t.Name, cfgFormat(t.Format), t.Content, unix(now), t.ID)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTemplate removes a template.
func (s *Store) DeleteTemplate(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM templates WHERE id=?`, id)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- settings ----------

// GetSettings returns all settings.
func (s *Store) GetSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings upserts settings.
func (s *Store) SetSettings(ctx context.Context, q Querier, kv map[string]string) error {
	if q == nil {
		q = s.DB
	}
	for k, v := range kv {
		if _, err := q.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}
	return nil
}

// ---------- admin & sessions ----------

// Admin is the single administrator account.
type Admin struct {
	ID           int64
	Username     string
	PasswordHash string
}

// GetAdmin returns the admin (ErrNotFound when not initialised).
func (s *Store) GetAdmin(ctx context.Context) (*Admin, error) {
	var a Admin
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, password_hash FROM admin ORDER BY id LIMIT 1`).Scan(&a.ID, &a.Username, &a.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &a, err
}

// UpsertAdmin creates or replaces the single admin account.
func (s *Store) UpsertAdmin(ctx context.Context, username, hash string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM admin ORDER BY id LIMIT 1`).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, `INSERT INTO admin(id, username, password_hash) VALUES(1, ?, ?)`, username, hash)
	case err == nil:
		if _, err = tx.ExecContext(ctx, `UPDATE admin SET username=?, password_hash=? WHERE id=?`, username, hash, id); err == nil {
			_, err = tx.ExecContext(ctx, `DELETE FROM sessions`)
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateAdminPassword sets a new hash and drops every session except keep.
func (s *Store) UpdateAdminPassword(ctx context.Context, id int64, hash, keepSessionHash string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE admin SET password_hash=? WHERE id=?`, hash, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash <> ?`, keepSessionHash); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateSession stores a session by hashed id.
func (s *Store) CreateSession(ctx context.Context, idHash string, adminID int64, ttl time.Duration) error {
	now := time.Now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions(id_hash, admin_id, created_at, expires_at) VALUES(?,?,?,?)`, idHash, adminID, now.Unix(), now.Add(ttl).Unix())
	return err
}

// SessionAdmin returns the admin for a valid, unexpired session.
func (s *Store) SessionAdmin(ctx context.Context, idHash string) (*Admin, error) {
	var a Admin
	err := s.DB.QueryRowContext(ctx, `SELECT a.id, a.username, a.password_hash FROM sessions s JOIN admin a ON a.id = s.admin_id WHERE s.id_hash=? AND s.expires_at > ?`, idHash, time.Now().Unix()).Scan(&a.ID, &a.Username, &a.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &a, err
}

// DeleteSession removes one session.
func (s *Store) DeleteSession(ctx context.Context, idHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash=?`, idHash)
	return err
}

// PurgeSessions deletes expired sessions.
func (s *Store) PurgeSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, time.Now().Unix())
	return err
}

// ---------- access logs ----------

// InsertAccessLogs writes a batch of logs and bumps hourly counters.
func (s *Store) InsertAccessLogs(ctx context.Context, logs []model.AccessLog) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, l := range logs {
		ts := l.CreatedAt.Unix()
		if _, err := tx.ExecContext(ctx, `INSERT INTO access_logs(sub_id, ip, ua, created_at) VALUES(?,?,?,?)`, l.SubID, l.IP, l.UA, ts); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO pull_stats(hour, count) VALUES(?, 1) ON CONFLICT(hour) DO UPDATE SET count = count + 1`, ts-ts%3600); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TrimAccessLogs keeps the newest keep rows and 8 days of hourly stats.
func (s *Store) TrimAccessLogs(ctx context.Context, keep int) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM access_logs WHERE id <= (SELECT id FROM access_logs ORDER BY id DESC LIMIT 1 OFFSET ?)`, keep); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM pull_stats WHERE hour < ?`, time.Now().Add(-8*24*time.Hour).Unix())
	return err
}

// ListAccessLogs returns the newest logs, optionally for one subscription.
func (s *Store) ListAccessLogs(ctx context.Context, subID int64, limit int) ([]model.AccessLog, error) {
	query := `SELECT l.id, l.sub_id, COALESCE(s.name, ''), l.ip, l.ua, l.created_at FROM access_logs l LEFT JOIN subs s ON s.id = l.sub_id`
	args := []any{}
	if subID > 0 {
		query += ` WHERE l.sub_id = ?`
		args = append(args, subID)
	}
	query += ` ORDER BY l.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []model.AccessLog{}
	for rows.Next() {
		var l model.AccessLog
		var ts int64
		if err := rows.Scan(&l.ID, &l.SubID, &l.SubName, &l.IP, &l.UA, &ts); err != nil {
			return nil, err
		}
		l.CreatedAt = fromUnix(ts)
		out = append(out, l)
	}
	return out, rows.Err()
}

// HourlyPulls returns pull counts per hour since `since`.
func (s *Store) HourlyPulls(ctx context.Context, since time.Time) (map[int64]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT hour, count FROM pull_stats WHERE hour >= ?`, since.Unix()-since.Unix()%3600)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]int{}
	for rows.Next() {
		var h int64
		var c int
		if err := rows.Scan(&h, &c); err != nil {
			return nil, err
		}
		out[h] = c
	}
	return out, rows.Err()
}

// LastAccessPerSub returns the most recent fetch time for each subscription.
func (s *Store) LastAccessPerSub(ctx context.Context) (map[int64]time.Time, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT sub_id, MAX(created_at) FROM access_logs GROUP BY sub_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]time.Time{}
	for rows.Next() {
		var id, ts int64
		if err := rows.Scan(&id, &ts); err != nil {
			return nil, err
		}
		out[id] = fromUnix(ts)
	}
	return out, rows.Err()
}

// ---------- sources ----------

const srcCols = `id, name, url, tags, enabled, last_sync_at, last_error, last_count, created_at, updated_at`

func scanSource(sc scanner) (*model.Source, error) {
	var (
		src     model.Source
		tags    string
		enabled int
		last    sql.NullInt64
		c, u    int64
	)
	if err := sc.Scan(&src.ID, &src.Name, &src.URL, &tags, &enabled, &last, &src.LastError, &src.LastCount, &c, &u); err != nil {
		return nil, err
	}
	src.Tags = []string{}
	_ = json.Unmarshal([]byte(tags), &src.Tags)
	src.Enabled = enabled == 1
	src.LastSyncAt = ptrTime(last)
	src.CreatedAt, src.UpdatedAt = fromUnix(c), fromUnix(u)
	return &src, nil
}

// ListSources returns all remote sources.
func (s *Store) ListSources(ctx context.Context, q Querier) ([]*model.Source, error) {
	if q == nil {
		q = s.DB
	}
	rows, err := q.QueryContext(ctx, `SELECT `+srcCols+` FROM sources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*model.Source{}
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// GetSource loads one source.
func (s *Store) GetSource(ctx context.Context, id int64) (*model.Source, error) {
	src, err := scanSource(s.DB.QueryRowContext(ctx, `SELECT `+srcCols+` FROM sources WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return src, err
}

// InsertSource inserts src and sets its ID.
func (s *Store) InsertSource(ctx context.Context, q Querier, src *model.Source) error {
	if q == nil {
		q = s.DB
	}
	tags, _ := json.Marshal(nonNilTags(src.Tags))
	now := time.Now()
	src.CreatedAt, src.UpdatedAt = now.UTC().Truncate(time.Second), now.UTC().Truncate(time.Second)
	res, err := q.ExecContext(ctx, `INSERT INTO sources(name, url, tags, enabled, last_sync_at, last_error, last_count, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		src.Name, src.URL, string(tags), boolInt(src.Enabled), nullUnix(src.LastSyncAt), src.LastError, src.LastCount, unix(now), unix(now))
	if err != nil {
		return err
	}
	src.ID, err = res.LastInsertId()
	return err
}

// UpdateSource writes mutable fields.
func (s *Store) UpdateSource(ctx context.Context, q Querier, src *model.Source) error {
	if q == nil {
		q = s.DB
	}
	tags, _ := json.Marshal(nonNilTags(src.Tags))
	now := time.Now()
	src.UpdatedAt = now.UTC().Truncate(time.Second)
	res, err := q.ExecContext(ctx, `UPDATE sources SET name=?, url=?, tags=?, enabled=?, last_sync_at=?, last_error=?, last_count=?, updated_at=? WHERE id=?`,
		src.Name, src.URL, string(tags), boolInt(src.Enabled), nullUnix(src.LastSyncAt), src.LastError, src.LastCount, unix(now), src.ID)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSource removes a source; its nodes are removed by cascade.
func (s *Store) DeleteSource(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sources WHERE id=?`, id)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNotFound
	}
	return nil
}

func cfgFormat(f string) string {
	switch f {
	case "dae", "text":
		return f
	}
	return "mihomo"
}

// SetTemplateToken replaces a config's share token.
func (s *Store) SetTemplateToken(ctx context.Context, id int64, token string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE templates SET token=? WHERE id=?`, token, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
