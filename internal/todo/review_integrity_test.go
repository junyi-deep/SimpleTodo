package todo

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReviewMigrationFromVersionFiveAndBackup(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", sqliteURI(filepath.Join(dir, "simpletodo.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, name := range []string{"001_init.sql", "002_interaction_calendar.sql", "003_workspace.sql", "004_tag_colors.sql", "005_task_plans.sql"} {
		data, er := migrations.ReadFile("migrations/" + name)
		if er != nil {
			t.Fatal(er)
		}
		if _, er = db.Exec(string(data)); er != nil {
			t.Fatal(er)
		}
		if _, er = db.Exec("INSERT INTO schema_migrations VALUES(?,?,0)", i+1, fmt.Sprintf("%x", sha256.Sum256(data))); er != nil {
			t.Fatal(er)
		}
	}
	if _, err = db.Exec(`INSERT INTO tasks(id,root_id,logical_id,title,planned_date,status,color,sort_order,auto_postpone_policy,version,created_at,updated_at,starts_at,tags_json)
 VALUES('legacy','legacy','legacy','原任务','2026-01-01','pending','none',1,'inherit',1,1000,2000,1000,'["important"]');
 INSERT INTO notes VALUES('old','旧版笔记','内容',1000,1500,7);`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	e, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	read := func() {
		t.Helper()
		old, err := e.ReadNote("old")
		if err != nil || old.CreatedAt != 1000 || old.UpdatedAt != 1500 || old.Version != 7 || old.Content != "内容" {
			t.Fatal(old, err)
		}
		usage, err := e.TagUsage()
		if err != nil || usage[0].Tasks != 1 || usage[0].Last != 2000 {
			t.Fatal(usage, err)
		}
		old.Content = "修改"
		old.Tags = []string{"important"}
		if _, err = e.SaveDocument(old, ""); err != nil {
			t.Fatal(err)
		}
		version, err := e.NoteVersion(old.ID, 7)
		if err != nil || version.Content != "内容" {
			t.Fatal(version, err)
		}
	}
	read()
	backups, err := e.Backups()
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	if err = e.Restore(backups[0].Name); err != nil {
		t.Fatal(err)
	}
	read()
}

func TestReviewDraftHeadersAndLargeHistory(t *testing.T) {
	e := testEngine(t)
	for i := 0; i < 21; i++ {
		if err := e.KeepNoteDraft(fmt.Sprintf("%03d", i), NoteDocument{Note: Note{Title: fmt.Sprintf("任务 %d", i), Content: strings.Repeat("长文本", 1000)}}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := e.NoteDrafts(20)
	if err != nil || len(d) != 1 || d[0].Key != "020" || d[0].Document.Title != "任务 20" || d[0].Document.Content != "" {
		t.Fatal(len(d), err)
	}
	raw, err := e.ReadNoteDraft("020")
	if err != nil || len(raw.Document.Content) != 9000 {
		t.Fatal(err)
	}
	n := NoteDocument{Note: Note{Title: "历史"}}
	for i := 0; i < 66; i++ {
		n.Content = fmt.Sprint(i)
		n, err = e.SaveDocument(n, "")
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := e.NoteHistory(n.ID, 60)
	if err != nil || len(entries) != 5 || entries[4].Version != 1 {
		t.Fatal(entries, err)
	}
	original, err := e.NoteVersion(n.ID, 1)
	if err != nil || original.Content != "0" {
		t.Fatal(original, err)
	}
}

func TestReviewLongHistoryBoundedResponse(t *testing.T) {
	if testing.Short() {
		t.Skip("synthetic history")
	}
	e := testEngine(t)
	// Seed a long multi-year history in a single transaction. Month, year and
	// deep page queries must not send the titles or bodies of unrelated items.
	const total = 20000
	now := e.localNow()
	if _, err := e.db.Exec(`WITH RECURSIVE ids(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM ids WHERE i<?)
 INSERT INTO tasks(id,root_id,logical_id,title,planned_date,status,color,sort_order,auto_postpone_policy,version,created_at,updated_at,starts_at,tags_json)
 SELECT i,i,i,'积累任务 '||i,date(?, '-'||(i%2000)||' days'),'pending','none',i,'inherit',1,
 ?-(i%2000)*86400000,?-(i%2000)*86400000,?-(i%2000)*86400000,'["important"]' FROM ids;`, total, today(now), now.UnixMilli(), now.UnixMilli(), now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("INSERT INTO task_details(logical_id,estimate_minutes,updated_at) SELECT logical_id,5,updated_at FROM tasks"); err != nil {
		t.Fatal(err)
	}
	for _, days := range []int{30, 365, 2000} {
		start := time.Now()
		expected := days * 10
		r, err := e.ReviewReport(ReviewQuery{From: today(now.AddDate(0, 0, 1-days)), Rows: true, Offset: expected - 70})
		if err != nil || r.Total != expected || r.Minutes != expected*5 || r.Matches != expected || len(r.Rows) != 50 {
			t.Fatal(err, r.Total, r.Minutes, r.Matches, len(r.Rows))
		}
		data, err := json.Marshal(r)
		if err != nil || len(data) > 32000 {
			t.Fatal(err, len(data))
		}
		t.Logf("%d days over %d items, %d returned, %d bytes, %s", days, total, len(r.Rows), len(data), time.Since(start).Round(time.Millisecond))
	}
}
