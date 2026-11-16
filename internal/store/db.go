// Package store is the SQLite persistence layer. All queries are
// parameterised. Schema changes are applied through numbered migrations
// recorded in schema_migrations; nothing is ever dropped at startup.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, CGO_ENABLED=0 friendly
)

// Store wraps the database handle.
type Store struct {
	DB *sql.DB
}

// Open opens (creating if needed) dataDir/app.db with WAL enabled and runs
// pending migrations.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	path := filepath.Join(dataDir, "app.db")
	return OpenPath(path)
}

// OpenPath opens the database at an explicit path (":memory:" not supported
// because WAL and multiple connections are used; use a temp dir in tests).
func OpenPath(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		_ = db.Close()
		return nil, fmt.Errorf("enable WAL: mode=%q err=%w", mode, err)
	}
	_ = os.Chmod(path, 0o600)
	s := &Store{DB: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Close checkpoints the WAL and closes the database.
func (s *Store) Close() error {
	_, _ = s.DB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return s.DB.Close()
}

// migrations are applied in order; never edit an applied migration, append
// a new one instead.
var migrations = []string{
	// 1: initial schema
	`
CREATE TABLE admin (
	id            INTEGER PRIMARY KEY,
	username      TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL
);
CREATE TABLE sessions (
	id_hash    TEXT PRIMARY KEY,
	admin_id   INTEGER NOT NULL REFERENCES admin(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);
CREATE TABLE sources (
	id           INTEGER PRIMARY KEY,
	name         TEXT NOT NULL,
	url          TEXT NOT NULL,
	tags         TEXT NOT NULL DEFAULT '[]',
	enabled      INTEGER NOT NULL DEFAULT 1,
	last_sync_at INTEGER,
	last_error   TEXT NOT NULL DEFAULT '',
	last_count   INTEGER NOT NULL DEFAULT 0,
	created_at   INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL
);
CREATE TABLE nodes (
	id          INTEGER PRIMARY KEY,
	name        TEXT NOT NULL UNIQUE,
	type        TEXT NOT NULL,
	server      TEXT NOT NULL,
	port        INTEGER NOT NULL,
	params_json TEXT NOT NULL DEFAULT '{}',
	raw         TEXT NOT NULL DEFAULT '',
	tags        TEXT NOT NULL DEFAULT '[]',
	enabled     INTEGER NOT NULL DEFAULT 1,
	sort        INTEGER NOT NULL DEFAULT 0,
	source_id   INTEGER REFERENCES sources(id) ON DELETE CASCADE,
	created_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_nodes_sort ON nodes(sort, id);
CREATE INDEX idx_nodes_source ON nodes(source_id);
CREATE TABLE templates (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL,
	content    TEXT NOT NULL,
	builtin    INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE subs (
	id              INTEGER PRIMARY KEY,
	name            TEXT NOT NULL,
	note            TEXT NOT NULL DEFAULT '',
	token           TEXT NOT NULL,
	node_scope      TEXT NOT NULL DEFAULT 'all',
	node_ids_json   TEXT NOT NULL DEFAULT '[]',
	scope_tags_json TEXT NOT NULL DEFAULT '[]',
	template_id     INTEGER NOT NULL REFERENCES templates(id),
	expire_at       INTEGER,
	traffic_total   INTEGER NOT NULL DEFAULT 0,
	traffic_used    INTEGER NOT NULL DEFAULT 0,
	enabled         INTEGER NOT NULL DEFAULT 1,
	created_at      INTEGER NOT NULL,
	updated_at      INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_subs_token ON subs(token);
CREATE TABLE access_logs (
	id         INTEGER PRIMARY KEY,
	sub_id     INTEGER NOT NULL,
	ip         TEXT NOT NULL,
	ua         TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX idx_access_logs_created ON access_logs(created_at);
CREATE INDEX idx_access_logs_sub ON access_logs(sub_id);
CREATE TABLE pull_stats (
	hour  INTEGER PRIMARY KEY,
	count INTEGER NOT NULL
);
CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`,
	// 2: per-subscription default output format (1.2.0). Existing rows get
	// 'auto', which keeps the pre-1.2.0 behaviour (flag / User-Agent).
	`
ALTER TABLE subs ADD COLUMN default_format TEXT NOT NULL DEFAULT 'auto'
	CHECK (default_format IN ('auto', 'clash', 'base64'));
`,
	// 3: sing-box templates (1.5.0).
	`
ALTER TABLE templates ADD COLUMN kind TEXT NOT NULL DEFAULT 'clash' CHECK (kind IN ('clash', 'singbox'));
ALTER TABLE subs ADD COLUMN singbox_template_id INTEGER NOT NULL DEFAULT 0;
`,
	// 4: sing-box support removed (1.6.0); the columns stay but are unused.
	`
UPDATE subs SET singbox_template_id = 0;
DELETE FROM templates WHERE kind = 'singbox';
`,
	// 5: hosted configs (1.7.0). Templates get a format; subs.template_id
	// becomes optional (0 = nodes only), so both tables are rebuilt without
	// the template foreign key and the unused sing-box columns.
	`
CREATE TABLE subs_new (
	id              INTEGER PRIMARY KEY,
	name            TEXT NOT NULL,
	note            TEXT NOT NULL DEFAULT '',
	token           TEXT NOT NULL,
	node_scope      TEXT NOT NULL DEFAULT 'all',
	node_ids_json   TEXT NOT NULL DEFAULT '[]',
	scope_tags_json TEXT NOT NULL DEFAULT '[]',
	template_id     INTEGER NOT NULL DEFAULT 0,
	expire_at       INTEGER,
	traffic_total   INTEGER NOT NULL DEFAULT 0,
	traffic_used    INTEGER NOT NULL DEFAULT 0,
	enabled         INTEGER NOT NULL DEFAULT 1,
	created_at      INTEGER NOT NULL,
	updated_at      INTEGER NOT NULL,
	default_format  TEXT NOT NULL DEFAULT 'auto' CHECK (default_format IN ('auto', 'clash', 'base64'))
);
INSERT INTO subs_new(id, name, note, token, node_scope, node_ids_json, scope_tags_json, template_id, expire_at, traffic_total, traffic_used, enabled, created_at, updated_at, default_format)
	SELECT id, name, note, token, node_scope, node_ids_json, scope_tags_json, template_id, expire_at, traffic_total, traffic_used, enabled, created_at, updated_at, default_format FROM subs;
DROP TABLE subs;
ALTER TABLE subs_new RENAME TO subs;
CREATE UNIQUE INDEX idx_subs_token ON subs(token);
CREATE TABLE templates_new (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL,
	format     TEXT NOT NULL DEFAULT 'mihomo' CHECK (format IN ('mihomo', 'dae', 'text')),
	content    TEXT NOT NULL,
	builtin    INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
INSERT INTO templates_new(id, name, content, builtin, created_at, updated_at)
	SELECT id, name, content, builtin, created_at, updated_at FROM templates;
DROP TABLE templates;
ALTER TABLE templates_new RENAME TO templates;
UPDATE subs SET template_id = 0 WHERE template_id IN (SELECT id FROM templates WHERE trim(content) IN ('proxies: []', 'proxies: [ ]', 'proxies:'));
DELETE FROM templates WHERE builtin = 0 AND trim(content) IN ('proxies: []', 'proxies: [ ]', 'proxies:') AND id NOT IN (SELECT template_id FROM subs);
`,
	// 6: configs are independent of subscriptions (1.8.0): each has its own
	// share token; subscriptions serve nodes only.
	`
ALTER TABLE templates ADD COLUMN token TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_templates_token ON templates(token);
UPDATE subs SET template_id = 0;
`,
	// 7: drop subs.default_format (ignored since 1.4.0's one-link output).
	`
ALTER TABLE subs DROP COLUMN default_format;
`,
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	var cur int
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&cur); err != nil {
		return err
	}
	if cur > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than this binary supports (%d); refusing to start", cur, len(migrations))
	}
	for v := cur + 1; v <= len(migrations); v++ {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[v-1]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d: %w", v, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`, v, time.Now().Unix()); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion returns the applied migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&v)
	return v, err
}

// helpers

func unix(t time.Time) int64 { return t.Unix() }

func fromUnix(v int64) time.Time { return time.Unix(v, 0).UTC() }

func nullUnix(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

func ptrTime(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := fromUnix(v.Int64)
	return &t
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
