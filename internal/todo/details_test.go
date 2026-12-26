package todo

import (
	"bytes"
	"testing"
)

func TestExplicitInboxSurvivesRestartAndScheduling(t *testing.T) {
	e := periodEngine(t)
	out, err := e.Create(Command{Title: "待整理", Unscheduled: true})
	if err != nil {
		t.Fatal(err)
	}
	r := rootOf(out)
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(e.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	opened.now = e.now
	if err = opened.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	advance(t, opened, 10)
	q, err := opened.Query(Query{View: "inbox"})
	if err != nil || len(q.Tasks) != 1 || q.Tasks[0].Date != nil || q.Tasks[0].SeriesID != nil {
		t.Fatal(q, err)
	}
	day := today(opened.localNow())
	if len(onDate(t, opened, day)) != 0 {
		t.Fatal("unscheduled item appears on day")
	}
	c := cmd(t, opened, r)
	c.Date = &day
	moved, err := opened.Move(c)
	if err != nil || rootOf(moved).PlannedEnd == nil || len(onDate(t, opened, day)) != 1 || len(onDate(t, opened, "2026-10-31")) != 0 {
		t.Fatal(moved, err)
	}
}
func TestChildFilesAtomicPortableAndSharedByDay(t *testing.T) {
	e := periodEngine(t)
	now := e.localNow()
	out, err := e.Create(Command{Title: "项目", Date: ptr(today(now)), Span: &TaskSpan{Start: now.UnixMilli()}})
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(out)
	leaf := child(t, e, root, "步骤")
	c := cmd(t, e, leaf)
	c.Title = leaf.Title
	content := []byte("这是附件")
	c.Details = &DetailEdit{TaskDetails: TaskDetails{Description: "说明", Estimate: 20, SourceURL: "https://example.org"}, Add: []FileEdit{{Name: "笔记.md", Content: content}}}
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	files, err := e.TaskFiles(leaf.LogicalID)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	id := files[0].ID
	tomorrow := onDate(t, e, "2026-10-21")
	if len(tomorrow) != 2 || tomorrow[1].Details == nil || tomorrow[1].Details.Files != 1 || tomorrow[1].Details.Description != "说明" {
		t.Fatal(tomorrow)
	}
	if _, err = e.ReadTaskFile(root.LogicalID, id); err == nil {
		t.Fatal("file accessed from wrong task")
	}
	backup, err := e.CreateBackup()
	if err != nil {
		t.Fatal(err)
	}
	c = cmd(t, e, leaf)
	c.Title = "不应写入"
	c.Details = &DetailEdit{TaskDetails: *tomorrow[1].Details, Remove: []string{id}, Add: []FileEdit{{Name: "../unsafe", Content: content}}}
	if _, err = e.Update(c); err == nil {
		t.Fatal("unsafe filename")
	}
	if _, err = e.ReadTaskFile(leaf.LogicalID, id); err != nil {
		t.Fatal("partial update", err)
	}
	c.Details.Add = nil
	c.Details.Remove = nil
	c.Details.Rename = []FileEdit{{ID: id, Name: "改名.md"}}
	c.Title = leaf.Title
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	f, err := e.ReadTaskFile(leaf.LogicalID, id)
	if err != nil || f.Name != "改名.md" || !bytes.Equal(f.Content, content) {
		t.Fatal(f, err)
	}
	c = cmd(t, e, leaf)
	c.Title = leaf.Title
	c.Details = &DetailEdit{TaskDetails: *tomorrow[1].Details, Remove: []string{id}}
	if _, err = e.Update(c); err == nil {
		t.Fatal("accepted stale file version")
	}
	c.Details.Version++
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = e.db.QueryRow("SELECT count(*) FROM file_content").Scan(&n); err != nil || n != 0 {
		t.Fatal("orphaned file", n, err)
	}
	if err = e.Restore(backup.Name); err != nil {
		t.Fatal(err)
	}
	f, err = e.ReadTaskFile(leaf.LogicalID, id)
	if err != nil || f.Name != "笔记.md" || !bytes.Equal(f.Content, content) {
		t.Fatal(f, err)
	}
}

func TestSplitDescriptionWithAttachmentTemplateAndJSON(t *testing.T) {
	e := periodEngine(t)
	day := today(e.localNow())
	r := mustRoot(t, e, "筹备", &day)
	c := cmd(t, e, r)
	c.Date = &day
	c.Title = "准备"
	c.Color = "none"
	c.Postpone = "inherit"
	c.Description = "1. 初版\n2. 定稿"
	c.Lines = []BranchLine{{"初版", 0}, {"校对", 1}, {"定稿", 0}}
	c.Details = &DetailEdit{TaskDetails: TaskDetails{Estimate: 35}, Add: []FileEdit{{Name: "示例.txt", Content: []byte("说明正文")}}}
	ts, err := e.Update(c)
	if err != nil || len(ts) != 4 || val(rootOf(ts).Description) != c.Description {
		t.Fatal(err, ts)
	}
	var first, childRow Task
	for _, item := range ts {
		if item.Title == "校对" {
			childRow = item
		}
		if item.Title == "初版" {
			first = item
		}
	}
	if val(childRow.ParentID) != first.ID {
		t.Fatal(childRow)
	}
	c = cmd(t, e, childRow)
	c.Title = childRow.Title
	c.Details = &DetailEdit{TaskDetails: TaskDetails{Description: "子任务说明"}}
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	c = cmd(t, e, r)
	c.Completed = true
	if _, err = e.Complete(c); err != nil {
		t.Fatal(err)
	}
	if err = e.SaveCollection(TaskCollection{Title: "交付", Kind: "tree", Data: r.ID}); err != nil {
		t.Fatal(err)
	}
	list, err := e.Collections("tree")
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	newRoot, err := e.UseTemplate(list[0].ID, "2026-10-26")
	if err != nil {
		t.Fatal(err)
	}
	cloned, err := e.ReadTree(newRoot)
	if err != nil || len(cloned) != 4 || val(rootOf(cloned).Date) != "2026-10-26" {
		t.Fatal(cloned, err)
	}
	for _, x := range cloned {
		if x.Status != "pending" || x.CompletedAt != nil || x.RemindAt != nil || x.Details != nil && x.Details.Files > 0 {
			t.Fatal("state leak", x)
		}
		if x.Title == "校对" && (x.Details == nil || x.Details.Description != "子任务说明") {
			t.Fatal(x)
		}
	}
	data, err := e.Export("json", Query{}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, replace := range []bool{true, false} {
		dst := periodEngine(t)
		p, err := dst.PreviewImport(data, "json", nil, replace)
		if err != nil {
			t.Fatal(err)
		}
		if err = dst.CommitImport(p.Token); err != nil {
			t.Fatal(err)
		}
		originals := onDate(t, dst, day)
		if len(originals) != 4 {
			t.Fatal(originals)
		}
		copy := rootOf(originals)
		if copy.Details == nil || copy.Details.Files != 1 || copy.Details.Estimate != 35 {
			t.Fatal(copy)
		}
		files, err := dst.TaskFiles(copy.LogicalID)
		if err != nil || len(files) != 1 {
			t.Fatal(err, files)
		}
		binary, err := dst.ReadTaskFile(copy.LogicalID, files[0].ID)
		if err != nil || string(binary.Content) != "说明正文" {
			t.Fatal(binary, err)
		}
		if !replace && copy.LogicalID == r.LogicalID {
			t.Fatal("logical id collision")
		}
	}
}

func TestSplitValidationAndAtomicity(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "完整", nil)
	if _, err := e.SplitTask(cmd(t, e, r), []BranchLine{{"1", 0}, {"2", 1}, {"3", 2}, {"4", 3}, {"5", 4}}); err == nil {
		t.Fatal("sixth level")
	}
	if _, err := e.SplitTask(cmd(t, e, r), []BranchLine{{"1", 0}, {"2", 2}}); err == nil {
		t.Fatal("jumped depth")
	}
	if n := len(getTree(t, e, r.ID)); n != 1 {
		t.Fatal(n)
	}
	if ts, err := e.SplitTask(cmd(t, e, r), []BranchLine{{"1", 0}, {"2", 1}, {"3", 2}, {"4", 3}}); err != nil || len(ts) != 5 {
		t.Fatal(ts, err)
	}
}
