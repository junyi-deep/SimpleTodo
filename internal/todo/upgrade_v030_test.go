package todo

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestUpgradeV030KeepsTasksNotesAndPreMigrationBackup(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "simpletodo.db"))
	if err != nil {
		t.Fatal(err)
	}
	scripts, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range scripts[:5] {
		b, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(string(b)); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO schema_migrations VALUES(?,?,1)", i+1, fmt.Sprintf("%x", sha256.Sum256(b))); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO tasks(id,root_id,title,status,sort_order,version,created_at,updated_at,starts_at,logical_id,tags_json)
 VALUES('first','first','旧任务','pending',1,1,1788220800000,1788220800000,1788220800000,'first','["urgent"]');
 INSERT INTO notes(id,title,content,created_at,updated_at) VALUES('note','旧笔记','重要的记录',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		e, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err = e.UpgradeTaskPeriods(); err != nil {
			t.Fatal(err)
		}
		tree, err := e.ReadTree("first")
		if err != nil || len(tree) != 1 || tree[0].Date != nil || tree[0].Title != "旧任务" || len(tree[0].TagIDs) != 1 || tree[0].TagIDs[0] != "urgent" {
			t.Fatal(tree, err)
		}
		var body string
		if err = e.db.QueryRow("SELECT content FROM notes WHERE id='note'").Scan(&body); err != nil || body != "重要的记录" {
			t.Fatal(body, err)
		}
		if err = e.Close(); err != nil {
			t.Fatal(err)
		}
	}
	backups, err := filepath.Glob(filepath.Join(dir, "backups", "pre-schema-*.db"))
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	old, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var v int
	if err = old.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&v); err != nil || v != 5 {
		t.Fatal(v, err)
	}
}
