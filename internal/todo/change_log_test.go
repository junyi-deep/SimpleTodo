package todo

import (
	"testing"
	"time"
)

func TestUndoTreeBatchAndStaleEdit(t *testing.T) {
	e := periodEngine(t)
	day := today(e.localNow())
	r := mustRoot(t, e, "需求", &day)
	x := child(t, e, r, "分支")
	leaf := child(t, e, x, "完成项")
	child(t, e, x, "未完成")
	b := child(t, e, r, "末尾")
	c := cmd(t, e, leaf)
	c.Completed = true
	if _, err := e.Complete(c); err != nil {
		t.Fatal(err)
	}
	before := getTree(t, e, r.ID)
	if _, err := e.Delete(cmd(t, e, x)); err != nil {
		t.Fatal(err)
	}
	list, err := e.TaskChanges("分支")
	if err != nil || !list.Undoable || len(list.Items) != 1 || list.Items[0].Count != 3 {
		t.Fatal(list, err)
	}
	if err = e.UndoChange(list.Revision); err != nil {
		t.Fatal(err)
	}
	got := getTree(t, e, r.ID)
	for id, n := range before {
		if got[id].Status != n.Status || val(got[id].CompletedAt) != val(n.CompletedAt) || got[id].Order != n.Order {
			t.Fatal("wrong undo", id, n, got[id])
		}
	}
	p, err := e.PreviewBatch([]string{x.ID, b.ID}, "complete", e.Revision())
	if err != nil {
		t.Fatal(err)
	}
	if err = e.CommitBatch(p.Token); err != nil {
		t.Fatal(err)
	}
	if err = e.UndoChange(e.Revision()); err != nil {
		t.Fatal(err)
	}
	if tree := getTree(t, e, r.ID); tree[x.ID].Status != "pending" || tree[b.ID].Status != "pending" || tree[leaf.ID].Status != "completed" {
		t.Fatal(tree)
	}
	if _, err = e.Delete(cmd(t, e, x)); err != nil {
		t.Fatal(err)
	}
	list, err = e.TaskChanges("")
	if err != nil {
		t.Fatal(err)
	}
	child(t, e, r, "新修改")
	if err = e.UndoChange(list.Revision); err == nil {
		t.Fatal("stale undo")
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(e.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.now = e.now
	if err = db.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	if err = db.RestoreBranch(list.Items[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	if got = getTree(t, db, r.ID); len(got) != len(before)+1 || got[leaf.ID].Status != "completed" {
		t.Fatal(got)
	}
}
func TestUndoNestAndPromoteSeries(t *testing.T) {
	e := periodEngine(t)
	day := today(e.localNow())
	a := mustRoot(t, e, "A", &day)
	b := mustRoot(t, e, "B", &day)
	leaf := child(t, e, a, "leaf")
	c := cmd(t, e, a)
	c.ParentID = &b.ID
	if _, err := e.Nest(c, e.Revision()); err != nil {
		t.Fatal(err)
	}
	if err := e.UndoChange(e.Revision()); err != nil {
		t.Fatal(err)
	}
	if len(onDate(t, e, day)) != 3 || getTree(t, e, a.ID)[leaf.ID].RootID != a.ID {
		t.Fatal("nested tree not restored")
	}
	c = cmd(t, e, leaf)
	if _, err := e.Promote(c, e.Revision()); err != nil {
		t.Fatal(err)
	}
	if err := e.UndoChange(e.Revision()); err != nil {
		t.Fatal(err)
	}
	if len(onDate(t, e, day)) != 3 || val(getTree(t, e, a.ID)[leaf.ID].ParentID) != a.ID {
		t.Fatal("promotion not undone")
	}
	advance(t, e, 1)
	if got := onDate(t, e, today(e.localNow())); len(got) != 3 {
		t.Fatal("wrong plan after undo", len(got))
	}
}
func TestRestoreDeletedBranchWhenParentMissing(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "parent", nil)
	x := child(t, e, r, "branch")
	child(t, e, x, "leaf")
	if _, err := e.Delete(cmd(t, e, x)); err != nil {
		t.Fatal(err)
	}
	list, err := e.TaskChanges("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Delete(cmd(t, e, r)); err != nil {
		t.Fatal(err)
	}
	id := list.Items[0].ID
	if err = e.RestoreBranch(id, ""); err == nil {
		t.Fatal("missing parent")
	}
	if err = e.RestoreBranch(id, "-"); err != nil {
		t.Fatal(err)
	}
	if got := getTree(t, e, x.ID); len(got) != 2 || got[x.ID].ParentID != nil {
		t.Fatal(got)
	}
}
func TestUndoNoExpiredReactivation(t *testing.T) {
	e := periodEngine(t)
	now := e.localNow()
	due := now.Add(time.Hour).UnixMilli()
	rows, err := e.Create(Command{Title: "clock", Date: ptr(today(now)), RemindAt: &due, ReminderTime: ptr("11:00")})
	if err != nil {
		t.Fatal(err)
	}
	r := rootOf(rows)
	if _, err = e.Delete(cmd(t, e, r)); err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return now.Add(2 * time.Hour) }
	if err = e.UndoChange(e.Revision()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = e.db.QueryRow("SELECT count(*) FROM notification_jobs WHERE state='pending' AND source_id=?", r.ID).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestPurgeOneOfTwoDeletedBranchesWithIdenticalFile(t *testing.T) {
	e := periodEngine(t)
	var ids []string
	for _, name := range []string{"第一项", "第二项"} {
		r := mustRoot(t, e, name, nil)
		c := cmd(t, e, r)
		c.Title = name
		c.Color, c.Postpone = "none", "inherit"
		c.Details = &DetailEdit{Add: []FileEdit{{Name: "清单.txt", Content: []byte("共享附件")}}}
		if _, err := e.Update(c); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	p, err := e.PreviewBatch(ids, "delete", e.Revision())
	if err != nil {
		t.Fatal(err)
	}
	if err = e.CommitBatch(p.Token); err != nil {
		t.Fatal(err)
	}
	entries, err := e.TaskChanges("")
	if err != nil || len(entries.Items) != 2 {
		t.Fatal(entries, err)
	}
	if err = e.PurgeBranch(entries.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err = e.UndoChange(entries.Revision); err == nil {
		t.Fatal("purged item restored")
	}
	if err = e.RestoreBranch(entries.Items[1].ID, ""); err != nil {
		t.Fatal(err)
	}
	var count int
	for _, table := range []string{"file_content", "task_details", "task_files", "tasks"} {
		if err = e.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 1 {
			t.Fatal(table, count, err)
		}
	}
	var id string
	if err = e.db.QueryRow("SELECT id FROM tasks").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Delete(cmd(t, e, getTree(t, e, id)[id])); err != nil {
		t.Fatal(err)
	}
	entries, err = e.TaskChanges("")
	if err != nil || len(entries.Items) != 1 {
		t.Fatal(entries, err)
	}
	if err = e.PurgeBranch(entries.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err = e.db.QueryRow("SELECT count(*) FROM file_content").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
