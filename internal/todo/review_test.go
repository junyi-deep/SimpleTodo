package todo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReviewDayAndTaskAsOfCutoff(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	a := e.localNow()
	start, end := today(a), today(a.AddDate(0, 0, 2))
	until := a.AddDate(0, 0, 2).UnixMilli()
	_, err := e.Create(Command{CommandID: ID(), Title: "季度任务", Date: &start, Span: &TaskSpan{Start: a.UnixMilli(), End: &until}, RepeatRule: &Rule{Frequency: "daily", Interval: 1, Until: &end}})
	if err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return a.AddDate(0, 0, 2) }
	if err = e.EnsureThrough(end); err != nil {
		t.Fatal(err)
	}
	snap, err := e.Query(Query{View: "day", Date: end})
	if err != nil || len(snap.Tasks) != 1 {
		t.Fatal(snap, err)
	}
	c := cmd(t, e, snap.Tasks[0])
	c.Completed = true
	if _, err = e.Complete(c); err != nil {
		t.Fatal(err)
	}
	q := ReviewQuery{From: start, Until: end, Rows: true}
	result, err := e.ReviewReport(q)
	if err != nil || result.Total != 1 || result.Done != 1 || result.Current.Added != 1 || result.Current.Finished != 1 || result.Indicators["onTime"] != 1 {
		t.Fatal(result, err)
	}
	q.Daily = true
	result, err = e.ReviewReport(q)
	if err != nil || result.Total != 3 || result.Done != 1 || result.Days[end] != 1 {
		t.Fatal(result, err)
	}
	q.Daily = false
	q.Until = today(a.AddDate(0, 0, 1))
	result, err = e.ReviewReport(q)
	if err != nil || result.Total != 1 || result.Done != 0 || len(result.Days) != 0 {
		t.Fatal(result, err)
	}
	note, err := e.ReviewDraft(q)
	if err != nil || !strings.Contains(note.Content, "季度任务") || !strings.Contains(note.Content, "下周行动") || !strings.Contains(note.Content, "[[任务:") {
		t.Fatal(note, err)
	}
}

func TestReviewCrossMonthCompletionAndEffort(t *testing.T) {
	e := testEngine(t)
	a := e.localNow()
	day := today(a)
	deadline := a.UnixMilli() + 3600000
	created, err := e.Create(Command{CommandID: ID(), Title: "上月任务", Date: &day, Span: &TaskSpan{Start: a.UnixMilli(), End: &deadline}})
	if err != nil {
		t.Fatal(err)
	}
	r := rootOf(created)
	sub := child(t, e, r, "研究")
	now := a.AddDate(0, 1, 0)
	e.now = func() time.Time { return now }
	c := cmd(t, e, r)
	c.Completed = true
	if _, err = e.Complete(c); err != nil {
		t.Fatal(err)
	}
	for _, task := range []Task{r, sub} {
		if _, err = e.db.Exec("INSERT INTO task_details(logical_id,estimate_minutes,updated_at) VALUES(?,?,?)", task.LogicalID, 10, now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = e.db.Exec(`INSERT INTO focus_sessions(id,task_id,task_title_snapshot,duration_seconds,remaining_seconds,deadline_at,state,started_at,finished_at,net_seconds,is_break)
 VALUES(?,?,'研究',600,120,?,'completed',?,?,480,0),(?,?,'休息',600,120,?,'completed',?,?,480,1)`, ID(), sub.ID, now.UnixMilli(), now.UnixMilli(), now.UnixMilli(), ID(), r.ID, now.UnixMilli(), now.UnixMilli(), now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	q := ReviewQuery{From: "2026-11-01", Until: "2026-11-20", Rows: true}
	report, err := e.ReviewReport(q)
	if err != nil || report.Total != 0 || report.Days["2026-11-20"] != 1 || report.Previous.Added != 1 || report.Current.Finished != 1 {
		t.Fatal(report, err)
	}
	q.Basis = "completed"
	for _, children := range []bool{false, true} {
		q.Children = children
		report, err = e.ReviewReport(q)
		if err != nil || report.Done == 0 || report.Indicators["late"] != 1 || report.Seconds != 480 || report.Minutes != 10 {
			t.Fatal(report, err)
		}
	}
	q.From = "2026-10-01"
	q.Until = "2026-10-31"
	q.Basis = "created"
	q.Children = false
	report, err = e.ReviewReport(q)
	if err != nil || report.Total != 1 || report.Done != 0 || report.Seconds != 0 {
		t.Fatal(report, err)
	}
	q.Until = "2026-11-30"
	q.Drill = "day"
	q.Value = "2026-11-20"
	report, err = e.ReviewReport(q)
	if err != nil || len(report.Rows) != 1 || report.Rows[0].ID != r.ID {
		t.Fatal(report, err)
	}
}

func TestReviewPaginationAndArchivedNoteSearch(t *testing.T) {
	e := testEngine(t)
	now := e.now().UnixMilli()
	date := today(e.localNow())
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 0; i < 1011; i++ {
		id := fmt.Sprintf("id%04d", i)
		if _, err = tx.Exec("INSERT INTO notes VALUES(?,?,?,?,?,?)", id, id, "内容●"+id, now, now+int64(i), 1); err != nil {
			t.Fatal(err)
		}
		if err = putTask(tx, Task{ID: id, RootID: id, Title: id, Date: &date, Status: "pending", CreatedAt: now + int64(i), UpdatedAt: now, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	result, err := e.ReviewReport(ReviewQuery{From: date, Until: date, Rows: true, Offset: 1000})
	if err != nil || result.Total != 1011 || result.Matches != 1011 || len(result.Rows) != 11 || result.Rows[10].ID != "id0000" {
		t.Fatal(err, result.Total, result.Matches, len(result.Rows))
	}
	n, err := e.ReadNote("id0000")
	if err != nil {
		t.Fatal(err)
	}
	n.Archived = true
	n.Tags = []string{"important"}
	if _, err = e.SaveDocument(n, ""); err != nil {
		t.Fatal(err)
	}
	notes, err := e.NoteList(NoteSearch{Search: "●id0000", Tag: "important"})
	if err != nil || notes.Total != 1 || !notes.Items[0].Archived || !strings.Contains(notes.Items[0].Content, "●id0000") {
		t.Fatal(notes, err)
	}
	notes, err = e.NoteList(NoteSearch{Offset: 1000})
	if err != nil || notes.Total != 1010 || len(notes.Items) != 10 {
		t.Fatal(notes, err)
	}
}

func TestNoteRevisionRestoreDraftAndConversion(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	n := NoteDocument{Note: Note{Content: "## 计划\n- [ ] 交付\n  - 自测\n  - 上线"}, Pinned: true, Tags: []string{"urgent"}}
	if err := e.KeepNoteDraft("draft", n); err != nil {
		t.Fatal(err)
	}
	drafts, err := e.NoteDrafts(0)
	if err != nil || len(drafts) != 1 || drafts[0].Document.Content != "" {
		t.Fatal(drafts, err)
	}
	draft, err := e.ReadNoteDraft("draft")
	if err != nil || draft.Document.Content != n.Content {
		t.Fatal(draft, err)
	}
	n.Title = "季度复盘"
	old, err := e.SaveDocument(n, "draft")
	if err != nil {
		t.Fatal(err)
	}
	drafts, err = e.NoteDrafts(0)
	if err != nil || len(drafts) != 0 {
		t.Fatal(drafts, err)
	}
	n, err = e.ConvertNoteList(old.ID, old.Version, 1, 3)
	if err != nil || strings.Count(n.Content, "[[任务:") != 3 {
		t.Fatal(n, err)
	}
	if _, err = e.ConvertNoteList(old.ID, old.Version, 1, 3); err == nil {
		t.Fatal("duplicate conversion")
	}
	if _, err = e.ConvertNoteList(n.ID, n.Version, 1, 3); err == nil {
		t.Fatal("linked lines duplicated")
	}
	if _, err = e.SaveDocument(old, ""); err == nil {
		t.Fatal("stale draft overwrote latest")
	}
	snap, err := e.Query(Query{View: "day", Date: today(e.localNow())})
	if err != nil || len(snap.Tasks) != 3 || snap.Tasks[1].ParentID == nil {
		t.Fatal(snap, err)
	}
	ids := []string{}
	for _, task := range snap.Tasks {
		refs, er := e.RelatedNotes(task.LogicalID)
		if er != nil || refs.Total != 1 {
			t.Fatal(refs, er)
		}
		ids = append(ids, task.LogicalID)
	}
	linked, err := e.NoteLinks(ids)
	if err != nil || len(linked) != 3 {
		t.Fatal(linked, err)
	}
	versions, err := e.NoteHistory(n.ID, 0)
	if err != nil || len(versions) != 1 {
		t.Fatal(versions, err)
	}
	v, err := e.NoteVersion(n.ID, versions[0].Version)
	if err != nil || v.Content != old.Content {
		t.Fatal(v, err)
	}
	n.Content = v.Content
	n, err = e.SaveDocument(n, "")
	if err != nil {
		t.Fatal(err)
	}
	versions, err = e.NoteHistory(n.ID, 0)
	if err != nil || len(versions) != 2 {
		t.Fatal(versions, err)
	}
	if err = e.DeleteNote(n.ID, n.Version); err != nil {
		t.Fatal(err)
	}
	page, err := e.NoteList(NoteSearch{Folder: "trash"})
	if err != nil || page.Total != 1 {
		t.Fatal(page, err)
	}
	restored, err := e.RecoverNote(n.ID)
	if err != nil || !restored.Pinned || restored.CreatedAt != old.CreatedAt || restored.Version <= n.Version || !contains(restored.Tags, "urgent") {
		t.Fatal(restored, err)
	}
	if err = e.DeleteNote(restored.ID, restored.Version); err != nil {
		t.Fatal(err)
	}
	if err = e.PurgeNote(restored.ID, restored.Version); err != nil {
		t.Fatal(err)
	}
	versions, err = e.NoteHistory(restored.ID, 0)
	if err != nil || len(versions) != 0 {
		t.Fatal(versions, err)
	}
}
func TestMarkdownBulkNoOverwrite(t *testing.T) {
	e := testEngine(t)
	dir := t.TempDir()
	name := "同名笔记"
	path := filepath.Join(dir, name+".md")
	if err := os.WriteFile(path, []byte("原文"), 0600); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for i := 0; i < 2; i++ {
		n, err := e.SaveNote(Note{Title: name, Content: "原始 **内容**\n\n\n"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	count, err := e.ExportMarkdownDirectory(ids, dir)
	if err != nil || count != 2 {
		t.Fatal(count, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "原文" {
		t.Fatal("overwritten")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
	e2 := testEngine(t)
	count, err = e2.ImportMarkdownPaths(files)
	if err != nil || count != 3 {
		t.Fatal(err, count)
	}
	notes, err := e2.Notes("原始")
	if err != nil || len(notes) != 2 || notes[0].CreatedAt != e.now().UnixMilli() || notes[0].Content != "原始 **内容**\n\n\n" || notes[0].Title != name {
		t.Fatal(notes, err)
	}
}

func TestReviewPartialWeekAndDelayHistory(t *testing.T) {
	e := testEngine(t)
	start := "2026-10-19"
	r := mustRoot(t, e, "再次延期", &start)
	for _, kind := range []string{"auto", "manual", "auto"} {
		if _, err := e.db.Exec("INSERT INTO task_plan_history(logical_id,action,changed_at) VALUES(?,?,?)", r.ID, kind, e.now().UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	report, err := e.ReviewReport(ReviewQuery{From: start, Period: "本周", Rows: true, Drill: "indicator", Value: "delayed"})
	if err != nil || report.Previous.From != "2026-10-12" || report.Previous.Until != "2026-10-13" || report.Matches != 1 {
		t.Fatal(report, err)
	}
}
