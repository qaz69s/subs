package store

import (
	"context"
	"testing"
)

func TestDeleteNodesPrunesSubs(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO nodes(id, name, type, server, port, created_at, updated_at) VALUES(1,'a','ss','h',1,0,0),(2,'b','ss','h',1,0,0),(3,'c','ss','h',1,0,0)`,
		`INSERT INTO subs(id, name, token, node_scope, node_ids_json, created_at, updated_at) VALUES(1,'s','t1','manual','[3,1,2,99]',0,0),(2,'s2','t2','all','[]',0,0)`,
	} {
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DeleteNodes(ctx, st.DB, []int64{1}); err != nil {
		t.Fatal(err)
	}
	var got string
	_ = st.DB.QueryRow(`SELECT node_ids_json FROM subs WHERE id=1`).Scan(&got)
	if got != "[3,2]" {
		t.Fatalf("got %s", got)
	}
	_ = st.DB.QueryRow(`SELECT node_ids_json FROM subs WHERE id=2`).Scan(&got)
	if got != "[]" {
		t.Fatalf("sub2 %s", got)
	}
}
