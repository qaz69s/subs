package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.8.2", "1.8.1", true}, {"1.10.0", "1.9.9", true}, {"1.8.1", "1.8.1", false},
		{"1.8.0", "1.8.1", false}, {"2.0", "1.99.99", true}, {"1.9.0", "dev", true}, {"x", "1.0.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q,%q)=%v", c.a, c.b, got)
		}
	}
}

func TestStage(t *testing.T) {
	bin := []byte("\x7fELF fake binary")
	sum := sha256.Sum256(bin)
	sums := hex.EncodeToString(sum[:]) + "  " + AssetName() + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			fmt.Fprintf(w, `{"tag_name":"v9.9.9","assets":[{"id":1,"name":%q},{"id":2,"name":"SHA256SUMS"}]}`, AssetName())
		case strings.HasSuffix(r.URL.Path, "/assets/1"):
			w.Write(bin)
		case strings.HasSuffix(r.URL.Path, "/assets/2"):
			w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	c := &Client{Repo: "o/r"}
	r, err := c.Latest(context.Background(), "")
	if err != nil || r.Version != "9.9.9" || !r.HasAsset {
		t.Fatalf("latest: %+v %v", r, err)
	}
	dir := t.TempDir()
	err = c.Stage(context.Background(), dir, "1.0.0", r, func(p string) error { return os.WriteFile(p, []byte("db"), 0o600) })
	if err != nil {
		t.Fatal(err)
	}
	rd := Pending(dir)
	if rd == nil || rd.To != "9.9.9" || rd.From != "1.0.0" {
		t.Fatalf("pending %+v", rd)
	}
	if b, _ := os.ReadFile(filepath.Join(Dir(dir), stagedFile)); string(b) != string(bin) {
		t.Fatal("staged content")
	}
	// Tampered checksum is rejected.
	sums = strings.Repeat("0", 64) + "  " + AssetName() + "\n"
	if err := c.Stage(context.Background(), dir, "1.0.0", r, func(string) error { return nil }); err == nil {
		t.Fatal("expected checksum failure")
	}
	if Pending(dir) != nil {
		t.Fatal("ready.json must be gone after a failed stage")
	}
}

func TestPruneBackups(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, fmt.Sprintf("backup-before-1.%d.0.db", i))
		os.WriteFile(p, nil, 0o600)
		ts := time.Unix(int64(1000+i), 0)
		os.Chtimes(p, ts, ts)
	}
	os.WriteFile(filepath.Join(dir, "backup-mine.db"), nil, 0o600)
	rm := PruneBackups(DBBackupGlob(dir), 3)
	if len(rm) != 2 {
		t.Fatalf("removed %v", rm)
	}
	for _, keep := range []string{"backup-before-1.4.0.db", "backup-before-1.2.0.db", "backup-mine.db"} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("%s should stay", keep)
		}
	}
}
