package todo

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func periodEngine(t *testing.T) *Engine {
	t.Helper()
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	return e
}
func onDate(t *testing.T, e *Engine, day string) []Task {
	t.Helper()
	q, err := e.Query(Query{View: "day", Date: day})
	if err != nil {
		t.Fatal(err)
	}
	return q.Tasks
}
func advance(t *testing.T, e *Engine, n int) {
	t.Helper()
	next := e.localNow().AddDate(0, 0, n)
	e.now = func() time.Time { return next }
	if err := e.Tick(); err != nil {
		t.Fatal(err)
	}
}
func TestRangeMoveDoesNotRegenerateOriginalDate(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "move", ptr("2026-10-20"))
	child(t, e, r, "step")
	c := cmd(t, e, r)
	c.AllowDailyMove = true
	c.Date = ptr("2026-10-22")
	if _, err := e.Move(c); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 1)
	if len(onDate(t, e, "2026-10-21")) != 0 {
		t.Fatal("dragged task returned before its new start")
	}
	advance(t, e, 1)
	got := onDate(t, e, "2026-10-22")
	if len(got) != 2 || rootOf(got).ID != r.ID {
		t.Fatal(got)
	}
}

func TestBrowseDoesNotWriteAndDatedEditsSurvive(t *testing.T) {
	e := periodEngine(t)
	day := today(e.localNow())
	out, err := e.Create(Command{Title: "plan", Date: &day, Span: &TaskSpan{Start: e.now().UnixMilli()}})
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(out)
	child(t, e, root, "ongoing")
	rev := e.Revision()
	future := onDate(t, e, "2030-01-10")
	if len(future) != 2 || future[0].LogicalID == "" || rev != e.Revision() {
		t.Fatal("browse wrote data or lost identity", future)
	}
	var count int
	if err = e.db.QueryRow("SELECT COUNT(*) FROM tasks").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	tomorrow := rootOf(onDate(t, e, "2026-10-21"))
	if tomorrow.LogicalID != root.LogicalID || tomorrow.CreatedAt != root.CreatedAt {
		t.Fatal(tomorrow)
	}
	if err = e.SaveTaskExpansion(map[string]bool{tomorrow.ID: true}); err != nil {
		t.Fatal(err)
	}
	states, err := e.TaskExpansion()
	if err != nil || !states[root.LogicalID] {
		t.Fatal(states, err)
	}
	c := Command{ID: tomorrow.ID, RootID: tomorrow.ID, ExpectedVersion: fmt.Sprint(tomorrow.Version), Title: "tomorrow only", Date: tomorrow.Date, Color: "none", Postpone: "off"}
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	done := cmd(t, e, root)
	done.Completed = true
	if _, err = e.Complete(done); err != nil {
		t.Fatal(err)
	}
	if got := rootOf(onDate(t, e, "2026-10-21")); got.Title != c.Title {
		t.Fatal("independent edit lost", got)
	}
}
func TestIndependentAndInheritedBounds(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "R", ptr(today(e.localNow())))
	a := child(t, e, r, "A")
	b := child(t, e, r, "B")
	start := e.now().AddDate(0, 0, 3).UnixMilli()
	if _, err := e.SetTaskSpan(cmd(t, e, b), start, nil); err != nil {
		t.Fatal(err)
	}
	tree := getTree(t, e, r.ID)
	advance(t, e, 1)
	now := onDate(t, e, "2026-10-21")
	current := rootOf(now)
	if len(now) != 2 || current.Progress == nil || current.Progress.Total != 2 || current.Progress.Hidden != 1 {
		t.Fatal(now)
	}
	after := getTree(t, e, r.ID)
	if after[b.ID].EndAt != nil || !after[a.ID].FollowParent || after[r.ID].UpdatedAt != tree[r.ID].UpdatedAt || after[r.ID].Version <= tree[r.ID].Version || val(after[r.ID].PlannedEnd) != val(r.EndAt) {
		t.Fatal(after)
	}
	c := editable(t, e, current)
	c.Postpone = "off"
	if _, err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 1)
	if len(onDate(t, e, "2026-10-22")) != 0 {
		t.Fatal("old policy overrode user's latest choice")
	}
}

func TestDailyMaintenanceLeavesReorderRevisionValid(t *testing.T) {
	e := periodEngine(t)
	root := mustRoot(t, e, "reorder", ptr(today(e.localNow())))
	rev := e.Revision()
	if err := e.Tick(); err != nil {
		t.Fatal(err)
	}
	if err := e.ReorderRoots([]string{root.ID}, rev); err != nil {
		t.Fatal(err)
	}
}
func TestDatedBatchUndoAndStableProjection(t *testing.T) {
	e := periodEngine(t)
	day := today(e.localNow())
	rows, err := e.Create(Command{Title: "plan", Date: &day, Span: &TaskSpan{Start: e.now().UnixMilli()}})
	if err != nil {
		t.Fatal(err)
	}
	r := rootOf(rows)
	a := child(t, e, r, "step")
	child(t, e, r, "ongoing")
	end := e.now().AddDate(0, 0, 5).UnixMilli()
	if _, err = e.SetTaskSpan(cmd(t, e, a), e.now().UnixMilli(), &end); err != nil {
		t.Fatal(err)
	}
	next := onDate(t, e, "2026-10-22")
	var leaf Task
	for _, n := range next {
		if n.Title == "step" {
			leaf = n
		}
	}
	if leaf.LogicalID != a.LogicalID {
		t.Fatal(leaf)
	}
	for _, action := range []string{"complete", "pending"} {
		rev := e.Revision()
		p, err := e.PreviewBatch([]string{leaf.ID}, action, rev)
		if err != nil {
			t.Fatal(err)
		}
		if rev != e.Revision() {
			t.Fatal("batch preview mutated revision")
		}
		if err = e.CommitBatch(p.Token); err != nil {
			t.Fatal(err)
		}
		for _, n := range onDate(t, e, "2026-10-21") {
			if n.Status != "pending" {
				t.Fatal("future completion leaked backwards")
			}
		}
	}
	tree, err := e.ReadTree(leaf.RootID)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range tree {
		if n.ID == leaf.ID && val(n.EndAt) != end {
			t.Fatal("undo lost planned end", n)
		}
	}
}

func TestUpgradeV4RetainsOriginalPlanAndRebuildsOnlyDefaults(t *testing.T) {
	e := periodEngine(t)
	base := e.localNow()
	day := today(base)
	end := base.AddDate(0, 0, 4).UnixMilli()
	out, err := e.Create(Command{Title: "old", Date: &day, Span: &TaskSpan{Start: base.UnixMilli(), End: &end}})
	if err != nil {
		t.Fatal(err)
	}
	r := rootOf(out)
	a := child(t, e, r, "quick")
	b := child(t, e, r, "manual")
	dateEnd := time.Date(base.Year(), base.Month(), base.Day()+1, 0, 0, 0, 0, e.location()).UnixMilli() - 1
	if _, err = e.SetTaskSpan(cmd(t, e, a), base.UnixMilli(), &dateEnd); err != nil {
		t.Fatal(err)
	}
	manual := base.Add(time.Hour).UnixMilli()
	if _, err = e.SetTaskSpan(cmd(t, e, b), base.UnixMilli(), &manual); err != nil {
		t.Fatal(err)
	}
	rules, err := e.Rules()
	if err != nil {
		t.Fatal(err)
	}
	for i := range rules[0].Template {
		n := &rules[0].Template[i]
		n.LogicalID = ""
		n.PlannedEnd = nil
	}
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = putRule(tx, rules[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO task_expansion VALUES(?,1)", r.ID); err != nil {
		t.Fatal(err)
	}
	// Rebuild just the legacy tables in a fresh database. Later migrations can
	// add indexes/triggers on the v5 columns, so dropping them in place is unsafe.
	dir := t.TempDir()
	if _, err = tx.Exec("ATTACH DATABASE ? AS legacy", filepath.Join(dir, "simpletodo.db")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"001_init.sql", "002_interaction_calendar.sql", "003_workspace.sql", "004_tag_colors.sql"} {
		data, er := migrations.ReadFile("migrations/" + name)
		if er != nil {
			t.Fatal(er)
		}
		sql := strings.NewReplacer("CREATE TABLE ", "CREATE TABLE legacy.", "CREATE INDEX ", "CREATE INDEX legacy.", "CREATE UNIQUE INDEX ", "CREATE UNIQUE INDEX legacy.", "INSERT INTO ", "INSERT INTO legacy.", "ALTER TABLE ", "ALTER TABLE legacy.", "UPDATE ", "UPDATE legacy.").Replace(string(data))
		if _, err = tx.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{"INSERT INTO legacy.schema_migrations SELECT * FROM main.schema_migrations WHERE version<=4", "INSERT INTO legacy.repeat_series SELECT * FROM main.repeat_series", "INSERT INTO legacy.repeat_rules SELECT * FROM main.repeat_rules", "INSERT INTO legacy.tasks SELECT " + strings.Split(columns, ",logical_id")[0] + " FROM main.tasks", "INSERT INTO legacy.task_expansion SELECT * FROM main.task_expansion"} {
		if _, err = tx.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	upgraded.now = e.now
	if err = upgraded.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	next := onDate(t, upgraded, "2026-10-21")
	if len(next) != 2 || next[1].Title != "quick" || !next[1].FollowParent || val(next[1].EndAt) != end {
		t.Fatal(next)
	}
	states, err := upgraded.TaskExpansion()
	if err != nil || !states[rootOf(next).LogicalID] {
		t.Fatal(states, err)
	}
	before := getTree(t, upgraded, r.ID)
	if before[b.ID].FollowParent || val(before[b.ID].EndAt) != manual {
		t.Fatal(before)
	}
	if err = upgraded.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	if got := onDate(t, upgraded, "2026-10-21"); len(got) != 2 || got[1].ID != next[1].ID {
		t.Fatal(got)
	}
}
func TestExtendedPlanSurvivesCompleteReopenAndImport(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "plan", ptr(today(e.localNow())))
	child(t, e, r, "step")
	advance(t, e, 2)
	cur := rootOf(onDate(t, e, "2026-10-22"))
	c := cmd(t, e, cur)
	c.Completed = true
	if _, err := e.Complete(c); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Complete(cmd(t, e, cur)); err != nil {
		t.Fatal(err)
	}
	restored := rootOf(onDate(t, e, "2026-10-22"))
	if val(restored.PlannedEnd) != val(r.EndAt) || val(restored.ExtendedUntil) != val(cur.EndAt) || val(restored.EndAt) != val(cur.EndAt) {
		t.Fatal(restored)
	}
	data, err := e.Export("json", Query{}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.PreviewImport(data, "json", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.CommitImport(p.Token); err != nil {
		t.Fatal(err)
	}
	if err = e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 1)
	got := onDate(t, e, "2026-10-23")
	seen := map[string]bool{}
	for _, n := range got {
		if seen[n.LogicalID] || val(n.PlannedEnd) != val(r.EndAt) {
			t.Fatal(n)
		}
		seen[n.LogicalID] = true
	}
	if len(seen) != 4 {
		t.Fatal(got)
	}
}

func TestMovedOccurrenceDoesNotOverwriteItselfOnOriginalDay(t *testing.T) {
	e := periodEngine(t)
	now := e.localNow()
	rows, err := e.Create(Command{Title: "Multi", Date: ptr(today(now)), Span: &TaskSpan{Start: now.UnixMilli()}})
	if err != nil {
		t.Fatal(err)
	}
	orig := rootOf(rows)
	moving := rootOf(onDate(t, e, "2026-10-22"))
	c := Command{ID: moving.ID, RootID: moving.ID, ExpectedVersion: fmt.Sprint(moving.Version), Date: ptr("2026-10-23"), AllowDailyMove: true}
	if _, err = e.Move(c); err != nil {
		t.Fatal(err)
	}
	if list := onDate(t, e, "2026-10-22"); len(list) != 0 {
		t.Fatal("returned on source day", list)
	}
	advance(t, e, 3)
	if moved, err := e.FindTask(moving.ID); err != nil || val(moved.Date) != "2026-10-23" {
		t.Fatal(moved, err)
	}
	if got := rootOf(onDate(t, e, "2026-10-20")); got.ID != orig.ID {
		t.Fatal("lost original", got)
	}
}

func TestExtensionStopsAtIndependentBranch(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "project", ptr(today(e.localNow())))
	b := child(t, e, r, "independent")
	end := e.localNow().Add(time.Hour).UnixMilli()
	if _, err := e.SetTaskSpan(cmd(t, e, b), b.StartAt, &end); err != nil {
		t.Fatal(err)
	}
	leaf := child(t, e, b, "inherits only from independent")
	advance(t, e, 1)
	tree := getTree(t, e, r.ID)
	if val(tree[leaf.ID].EndAt) != end || tree[leaf.ID].ExtendedUntil != nil {
		t.Fatalf("extension leaked through independent parent: %+v", tree[leaf.ID])
	}
}

func TestFutureCompletionKeepsTodayPending(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "today", ptr(today(e.localNow())))
	if _, err := e.SetTaskSpan(cmd(t, e, r), r.StartAt, nil); err != nil {
		t.Fatal(err)
	}
	next := rootOf(onDate(t, e, "2026-10-21"))
	if _, err := e.Complete(Command{ID: next.ID, RootID: next.ID, ExpectedVersion: fmt.Sprint(next.Version), Completed: true}); err != nil {
		t.Fatal(err)
	}
	q, err := e.Query(Query{View: "pending"})
	if err != nil || len(q.Tasks) != 1 || q.Tasks[0].ID != r.ID || q.Counts["pending"] != 1 {
		t.Fatal("future completion hid today's plan", q, err)
	}
}

func TestReopenUsesEditedPlan(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "plan", ptr(today(e.localNow())))
	c := cmd(t, e, r)
	c.Completed = true
	if _, err := e.Complete(c); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetTaskSpan(cmd(t, e, r), r.StartAt, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Complete(cmd(t, e, r)); err != nil {
		t.Fatal(err)
	}
	if getTree(t, e, r.ID)[r.ID].EndAt != nil || len(onDate(t, e, "2026-10-23")) != 1 {
		t.Fatal("reopen restored a deadline that had been cleared")
	}
}

func TestProgressUsesSameScopeAsCompletion(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "project", ptr(today(e.localNow())))
	b := child(t, e, r, "independent")
	child(t, e, r, "active")
	end := e.localNow().Add(time.Hour).UnixMilli()
	if _, err := e.SetTaskSpan(cmd(t, e, b), b.StartAt, &end); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 1)
	day := today(e.localNow())
	tasks := onDate(t, e, day)
	if len(tasks) != 2 {
		t.Fatal(tasks)
	}
	c := cmd(t, e, tasks[1])
	c.Completed = true
	if _, err := e.Complete(c); err != nil {
		t.Fatal(err)
	}
	root := rootOf(onDate(t, e, day))
	if root.Status != "completed" || root.Progress == nil || root.Progress.Done != root.Progress.Total {
		t.Fatalf("inconsistent completion %s and progress %+v", root.Status, root.Progress)
	}
}

func TestDateExportMatchesProjectedVisibility(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "project", ptr(today(e.localNow())))
	if _, err := e.SetTaskSpan(cmd(t, e, r), r.StartAt, nil); err != nil {
		t.Fatal(err)
	}
	b := child(t, e, r, "later step")
	if _, err := e.SetTaskSpan(cmd(t, e, b), e.localNow().AddDate(0, 0, 3).UnixMilli(), nil); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2026-10-20", "2026-10-21", "2026-10-23"} {
		out, err := e.Export("text", Query{View: "day", Date: day}, false, nil)
		if err != nil || !strings.Contains(out, "project") || strings.Contains(out, "later step") != (day == "2026-10-23") {
			t.Fatal(day, out, err)
		}
	}
}

func TestPostponeLatestPastTreeWithoutRewritingNewerWork(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "yesterday", ptr("2026-10-19"))
	a := child(t, e, r, "done")
	child(t, e, r, "pending")
	c := cmd(t, e, a)
	c.Completed = true
	if _, err := e.Complete(c); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 0)
	got := onDate(t, e, "2026-10-20")
	if len(got) != 3 || rootOf(got).Progress.Done != 1 {
		t.Fatal("yesterday's latest tree did not carry forward", len(got))
	}
	child(t, e, rootOf(got), "today only")
	child(t, e, r, "history only")
	advance(t, e, 1)
	tomorrow := onDate(t, e, "2026-10-21")
	if len(tomorrow) != 4 {
		t.Fatal(tomorrow)
	}
	for _, task := range tomorrow {
		if task.Title == "history only" {
			t.Fatal("old edit displaced a more recent tree")
		}
	}
}
