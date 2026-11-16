package store

import (
	"context"
	"testing"
)

func TestMigrationsIdempotentAndWAL(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := s.SchemaVersion(context.Background())
	if v != len(migrations) {
		t.Fatalf("version %d", v)
	}
	_ = s.Close()
	s, err = Open(dir) // reopen must not re-run or drop anything
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	var mode string
	_ = s.DB.QueryRow("PRAGMA journal_mode").Scan(&mode)
	if mode != "wal" {
		t.Fatalf("journal_mode=%s", mode)
	}
	if _, err := s.DB.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(999, 0)`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(dir); err == nil {
		t.Fatal("newer schema must refuse to start")
	}
}

// TestUpgradeFromV1 upgrades a schema-1 database with a subscription through
// every migration; migration 7 drops subs.default_format.
func TestUpgradeFromV1(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	saved := migrations
	migrations = saved[:1]
	s, err := Open(dir)
	migrations = saved
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO templates(id, name, content, created_at, updated_at) VALUES(1,'t','mode: rule',0,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO subs(id, name, token, template_id, created_at, updated_at) VALUES(7,'old','tok-old-0123456789abcdef0123456789',1,0,0)`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if v, _ := s.SchemaVersion(ctx); v != len(migrations) {
		t.Fatalf("after upgrade: version %d", v)
	}
	sub, err := s.GetSub(ctx, nil, 7)
	if err != nil || sub.Name != "old" {
		t.Fatalf("existing row: %+v %v", sub, err)
	}
	if err := s.UpdateSub(ctx, nil, sub); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('subs') WHERE name='default_format'`).Scan(&n)
	if n != 0 {
		t.Fatal("default_format column should be gone")
	}
}

func TestMigration5HostedConfigs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	saved := migrations
	migrations = saved[:4]
	s, err := Open(dir)
	migrations = saved
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO templates(id, name, content, created_at, updated_at) VALUES(4,'空白','proxies: []',0,0)`,
		`INSERT INTO templates(id, name, content, created_at, updated_at) VALUES(6,'full','mode: rule',0,0)`,
		`INSERT INTO subs(id, name, token, template_id, created_at, updated_at) VALUES(1,'a','tok-a-0123456789abcdef0123456789',4,0,0)`,
		`INSERT INTO subs(id, name, token, template_id, created_at, updated_at) VALUES(2,'b','tok-b-0123456789abcdef0123456789',6,0,0)`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	a, _ := s.GetSub(ctx, nil, 1)
	b, _ := s.GetSub(ctx, nil, 2)
	if a == nil || b == nil || a.TemplateID != 0 || b.TemplateID != 0 || a.Token != "tok-a-0123456789abcdef0123456789" {
		t.Fatalf("subs after migration: %+v %+v", a, b)
	}
	ts, _ := s.ListTemplates(ctx, nil)
	if len(ts) != 1 || ts[0].ID != 6 || ts[0].Format != "mihomo" {
		t.Fatalf("templates after migration: %+v", ts)
	}
	if _, err := s.GetTemplate(ctx, nil, 4); err == nil {
		t.Fatal("blank template should be gone")
	}
}
