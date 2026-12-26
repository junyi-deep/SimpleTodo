package todo

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBulkEditTagsPreviewOnlySpecifiedAndUndo(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	day := today(e.localNow())
	a, b := mustRoot(t, e, "第一项", &day), mustRoot(t, e, "第二项", &day)
	c := child(t, e, a, "子项")
	if _, err := e.SetTaskTags(cmd(t, e, a), []string{"important"}); err != nil {
		t.Fatal(err)
	}
	q := BulkRequest{IDs: []string{a.ID, b.ID}, Mode: "tags", Add: []string{"urgent"}, Revision: e.Revision()}
	if p, err := e.BulkEdit(q, false); err != nil || p.Count != 2 || p.Blocked {
		t.Fatal(p, err)
	}
	if len(getTree(t, e, a.ID)[a.ID].TagIDs) != 1 || e.Revision() != q.Revision {
		t.Fatal("preview changed tasks")
	}
	if _, err := e.BulkEdit(q, true); err != nil {
		t.Fatal(err)
	}
	tree := getTree(t, e, a.ID)
	if !slices.Equal(tree[a.ID].TagIDs, []string{"important", "urgent"}) || len(tree[c.ID].TagIDs) > 0 {
		t.Fatal(tree)
	}
	if _, err := e.BulkEdit(q, true); err == nil {
		t.Fatal("stale edit")
	}
	if err := e.UndoChange(e.Revision()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(getTree(t, e, a.ID)[a.ID].TagIDs, []string{"important"}) || len(getTree(t, e, b.ID)[b.ID].TagIDs) != 0 {
		t.Fatal("undo")
	}
	q.Revision = e.Revision()
	q.Remove = []string{"important"}
	if p, err := e.BulkEdit(q, true); err != nil || p.Count != 2 {
		t.Fatal(p, err)
	}
	if !slices.Equal(getTree(t, e, a.ID)[a.ID].TagIDs, []string{"urgent"}) {
		t.Fatal("remove failed")
	}
}

func TestBulkEditShiftWithIndependentChildAndUndo(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	now := e.localNow()
	day := today(now)
	a, b := mustRoot(t, e, "第一项", &day), mustRoot(t, e, "第二项", &day)
	c := child(t, e, a, "独立")
	at := now.Add(time.Hour).UnixMilli()
	update := cmd(t, e, c)
	update.Title = c.Title
	update.Span = &TaskSpan{Start: at, End: &at}
	update.Alarm = &ReminderRule{Kind: "end", Minutes: 30}
	if _, err := e.Update(update); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("INSERT INTO calendar_blocks VALUES(?,?,480,540)", a.LogicalID, day); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("INSERT INTO calendar_milestones VALUES(?,?)", a.LogicalID, day); err != nil {
		t.Fatal(err)
	}
	q := BulkRequest{IDs: []string{a.ID, b.ID}, Mode: "shift", Days: 2, Revision: e.Revision()}
	target := today(now.AddDate(0, 0, 2))
	inspect := func(want string) {
		t.Helper()
		for _, table := range []string{"calendar_blocks", "calendar_milestones"} {
			var got string
			if err := e.db.QueryRow("SELECT day FROM "+table+" WHERE logical_id=?", a.LogicalID).Scan(&got); err != nil || got != want {
				t.Fatalf("%s %s != %s %v", table, got, want, err)
			}
		}
		for _, id := range q.IDs {
			if got := val(getTree(t, e, id)[id].Date); got != want {
				t.Fatalf("task %s != %s", got, want)
			}
		}
		notices, err := e.NoticeTimeline()
		expected := time.UnixMilli(at).In(e.location()).AddDate(0, 0, calendarDays(day, want)).Add(-30 * time.Minute).UnixMilli()
		if err != nil || len(notices) != 1 || notices[0].SourceID != c.ID || notices[0].FireAt != expected {
			t.Fatalf("child notification after move or undo: %+v expected %d, %v", notices, expected, err)
		}
		if got := today(time.UnixMilli(getTree(t, e, a.ID)[c.ID].StartAt).In(e.location())); got != want {
			t.Fatalf("child %s != %s", got, want)
		}
	}
	p, err := e.BulkEdit(q, false)
	if err != nil || p.Blocked || p.Count != 2 || p.Lines[0].Independent != 1 || p.Lines[0].Reminders != 1 || p.Lines[0].Blocks != 1 || p.Lines[0].To != target {
		t.Fatal(p, err)
	}
	inspect(day)
	if _, err = e.BulkEdit(q, true); err != nil {
		t.Fatal(err)
	}
	inspect(target)
	if err = e.UndoChange(e.Revision()); err != nil {
		t.Fatal(err)
	}
	inspect(day)
}

func TestBulkEditInvalidReminderRollsBackAll(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	day := today(e.localNow())
	a := mustRoot(t, e, "第一项", &day)
	rem := e.localNow().Add(time.Hour).UnixMilli()
	out, err := e.Create(Command{CommandID: ID(), Title: "有提醒", Date: &day, RemindAt: &rem})
	if err != nil {
		t.Fatal(err)
	}
	q := BulkRequest{IDs: []string{a.ID, rootOf(out).ID}, Mode: "date", Date: today(e.localNow().AddDate(0, 0, -1)), Revision: e.Revision()}
	if p, err := e.BulkEdit(q, false); err != nil || !p.Blocked || len(p.Lines[1].Warnings) == 0 {
		t.Fatal(p, err)
	}
	if _, err = e.BulkEdit(q, true); err == nil {
		t.Fatal("invalid reminder accepted")
	}
	if val(getTree(t, e, a.ID)[a.ID].Date) != day || e.Revision() != q.Revision {
		t.Fatal("partial commit")
	}
}

func TestTagMergeAllReferencesAndUsage(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	day := today(e.localNow())
	a := mustRoot(t, e, "示例", &day)
	if _, err := e.SetTaskTags(cmd(t, e, a), []string{"important", "urgent"}); err != nil {
		t.Fatal(err)
	}
	n, err := e.SaveDocument(NoteDocument{Note: Note{Title: "项目"}, Tags: []string{"important"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SaveCollection(TaskCollection{Kind: "filter", Title: "筛选", Data: `{"tags":["important","urgent"],"text":"important"}`}); err != nil {
		t.Fatal(err)
	}
	if err = e.SaveCollection(TaskCollection{Kind: "tree", Title: "模板", Data: a.ID}); err != nil {
		t.Fatal(err)
	}
	usage, err := e.TagUsage()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(usage, func(u TagUse) bool { return u.ID == "important" })
	if i < 0 || usage[i].Tasks != 1 || usage[i].Notes != 1 || usage[i].Last == 0 {
		t.Fatal(usage)
	}
	if items, err := e.TagTasks("important", 0); err != nil || len(items) != 1 || items[0].ID != a.ID {
		t.Fatal(items, err)
	}
	m, err := e.MergeTag(TagMerge{Source: "important", Target: "urgent"}, false)
	if err != nil || m.Tasks != 1 || m.Filters != 1 || m.Templates < 1 || m.Notes != 1 {
		t.Fatal(m, err)
	}
	if len(getTree(t, e, a.ID)[a.ID].TagIDs) != 2 {
		t.Fatal("preview changed data")
	}
	if _, err = e.MergeTag(m, true); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(getTree(t, e, a.ID)[a.ID].TagIDs, []string{"urgent"}) {
		t.Fatal("merge deduplication")
	}
	p, err := e.NoteList(NoteSearch{Tag: "urgent"})
	if err != nil || p.Total != 1 || p.Items[0].ID != n.ID || len(p.Items[0].Tags) != 1 {
		t.Fatal(p, err)
	}
	saved, err := e.Collections("filter")
	if err != nil || len(saved) != 1 || !strings.Contains(saved[0].Data, `"tags":["urgent"]`) || !strings.Contains(saved[0].Data, `"text":"important"`) {
		t.Fatal(saved, err)
	}
}

func TestTagMergeCapturePresetsAndCatalogConflict(t *testing.T) {
	e := testEngine(t)
	original, err := e.Tags()
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SaveCollection(TaskCollection{Kind: "capture", Title: "会议", Data: `{"tags":["重要","紧急"],"title":"重要"}`}); err != nil {
		t.Fatal(err)
	}
	next := slices.Clone(original)
	next[0].Name = "必须"
	if err = e.SaveTagsIfCurrent(next, original); err != nil {
		t.Fatal(err)
	}
	if err = e.SaveTagsIfCurrent(original[1:], original); err == nil {
		t.Fatal("stale catalog overwrote concurrent changes")
	}
	saved, err := e.Collections("capture")
	if err != nil || len(saved) != 1 || !strings.Contains(saved[0].Data, `"tags":["必须","紧急"]`) {
		t.Fatal(saved, err)
	}
	m, err := e.MergeTag(TagMerge{Source: "important", Target: "urgent"}, false)
	if err != nil || m.Templates != 1 {
		t.Fatal(m, err)
	}
	if _, err = e.MergeTag(m, true); err != nil {
		t.Fatal(err)
	}
	saved, err = e.Collections("capture")
	if err != nil || !strings.Contains(saved[0].Data, `"tags":["紧急"]`) || !strings.Contains(saved[0].Data, `"title":"重要"`) {
		t.Fatal(saved, err)
	}
}

func TestTagRetentionWithTaskOnlyReplacement(t *testing.T) {
	e := testEngine(t)
	if err := e.SaveTags([]Tag{{ID: "original", Name: "工作", Color: "#3563c1"}, {ID: "unused", Name: "清理"}, {ID: "deleted", Name: "旧笔记"}, {ID: "filter", Name: "本周"}, {ID: "draft", Name: "草稿"}, {ID: "preset", Name: "预设"}}); err != nil {
		t.Fatal(err)
	}
	saved, err := e.SaveDocument(NoteDocument{Note: Note{Title: "会议"}, Tags: []string{"original"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	removed, err := e.SaveDocument(NoteDocument{Note: Note{Title: "回收站"}, Tags: []string{"deleted"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.DeleteNote(removed.ID, removed.Version); err != nil {
		t.Fatal(err)
	}
	if err = e.KeepNoteDraft("new", NoteDocument{Tags: []string{"draft"}}); err != nil {
		t.Fatal(err)
	}
	if err = e.SaveCollection(TaskCollection{Kind: "filter", Title: "日期", Data: `{"tags":[],"exclude":["filter"]}`}); err != nil {
		t.Fatal(err)
	}
	if err = e.SaveCollection(TaskCollection{Kind: "capture", Title: "快捷", Data: `{"tags":["预设"]}`}); err != nil {
		t.Fatal(err)
	}
	day := today(e.localNow())
	src := testEngine(t)
	if err = src.SaveTags([]Tag{{ID: "original", Name: "其他"}, {ID: "remote", Name: "工作"}}); err != nil {
		t.Fatal(err)
	}
	a := mustRoot(t, src, "外部任务", &day)
	if _, err = src.SetTaskTags(cmd(t, src, a), []string{"original", "remote"}); err != nil {
		t.Fatal(err)
	}
	raw, err := src.Export("json", Query{View: "all"}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.PreviewImport(raw, "json", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.CommitImport(p.Token); err != nil {
		t.Fatal(err)
	}
	tags, err := e.Tags()
	if err != nil || len(tags) != 6 || tags[0].Name != "其他" || tags[0].ID == "original" || tags[1].ID != "original" || tags[1].Color != "#3563c1" {
		t.Fatal(tags, err)
	}
	incoming := getTree(t, e, a.ID)[a.ID]
	if !slices.Contains(incoming.TagIDs, "original") || !slices.Contains(incoming.TagIDs, tags[0].ID) {
		t.Fatal(incoming.TagIDs)
	}
	current, err := e.ReadNote(saved.ID)
	if err != nil || !slices.Equal(current.Tags, saved.Tags) || current.Version != saved.Version {
		t.Fatal(current, err)
	}
	current, err = e.RecoverNote(removed.ID)
	if err != nil || !slices.Equal(current.Tags, removed.Tags) {
		t.Fatal(current, err)
	}
	if _, err = e.SaveDocument(NoteDocument{Note: Note{Title: "新草稿"}, Tags: []string{"draft"}}, "new"); err != nil {
		t.Fatal(err)
	}
}
