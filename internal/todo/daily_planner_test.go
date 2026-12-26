package todo

import (
	"fmt"
	"testing"
	"time"
)

func TestDailyPlanWorkdayCarryAndHistory(t *testing.T) {
	e := periodEngine(t)
	friday := "2026-10-23"
	day := time.Date(2026, 10, 23, 18, 0, 0, 0, e.location())
	e.now = func() time.Time { return day }
	task := mustRoot(t, e, "延期", ptr(friday))
	if err := e.SaveSettings(map[string]string{"rollWorkdays": "true"}); err != nil {
		t.Fatal(err)
	}
	if err := e.WorkdayOverride("2026-10-26", "rest"); err != nil {
		t.Fatal(err)
	}
	p, err := e.DailyPlan(friday)
	if err != nil || p.Next != "2026-10-27" {
		t.Fatal(p, err)
	}
	advance(t, e, 1)
	for _, rest := range []string{"2026-10-24", "2026-10-25", "2026-10-26"} {
		if got := onDate(t, e, rest); len(got) != 0 {
			t.Fatal("rest day", got)
		}
	}
	if got := onDate(t, e, "2026-10-27"); len(got) != 1 || val(got[0].PlannedEnd) != val(task.EndAt) {
		t.Fatal(got)
	}
	if rows, err := e.PlanHistory(task.LogicalID); err != nil || len(rows) != 1 || rows[0].Kind != "auto" || val(rows[0].Old) != val(task.EndAt) || val(rows[0].End)-val(rows[0].Old) != int64(96*time.Hour/time.Millisecond) {
		t.Fatal(rows, err)
	}
	if err = e.WorkdayOverride("2026-10-25", "workday"); err != nil {
		t.Fatal(err)
	}
	if got := onDate(t, e, "2026-10-25"); len(got) != 1 {
		t.Fatal("work override missing", got)
	}
}
func TestDailyPlanSkipOnlyAndPriority(t *testing.T) {
	e := periodEngine(t)
	if err := e.SaveSettings(map[string]string{"autoPostpone": "false"}); err != nil {
		t.Fatal(err)
	}
	a := mustRoot(t, e, "多日", ptr("2026-10-20"))
	b := mustRoot(t, e, "其他", ptr("2026-10-20"))
	rows, err := e.SetTaskSpan(cmd(t, e, a), a.StartAt, ptr(e.localNow().AddDate(0, 0, 3).UnixMilli()))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.DayPriority("2026-10-20", []string{a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	p, err := e.DailyPlan("2026-10-20")
	if err != nil || len(p.Priority) != 2 {
		t.Fatal(p, err)
	}
	p, err = e.DailyPlan("2026-10-21")
	if err != nil || len(p.Priority) != 0 {
		t.Fatal(p, err)
	}
	next := rootOf(onDate(t, e, "2026-10-21"))
	c := Command{ID: next.ID, RootID: next.ID, CommandID: ID(), ExpectedVersion: fmt.Sprint(next.Version)}
	if err = e.SkipDay(c); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 2)
	if got := onDate(t, e, "2026-10-21"); len(got) != 0 {
		t.Fatal("skipped day reappeared", got)
	}
	if got := onDate(t, e, "2026-10-22"); len(got) != 1 || got[0].Status != "pending" || got[0].ExtendedUntil != nil {
		t.Fatal(got)
	}
	if changes, err := e.PlanHistory(rows[0].LogicalID); err != nil || len(changes) != 1 || changes[0].Kind != "manual" {
		t.Fatal(changes, err)
	}
}
func TestDailyPlanExpiredStepReopensWithoutRetroactiveEdits(t *testing.T) {
	e := periodEngine(t)
	root := mustRoot(t, e, "主任务", ptr("2026-10-20"))
	expired := child(t, e, root, "独立排期")
	child(t, e, root, "跟随步骤")
	if _, err := e.SetTaskSpan(cmd(t, e, expired), expired.StartAt, root.EndAt); err != nil {
		t.Fatal(err)
	}
	advance(t, e, 2)
	plan, err := e.DailyPlan("2026-10-22")
	if err != nil || len(plan.Due) != 1 {
		t.Fatal(plan, err)
	}
	item := plan.Due[0]
	task := item.Task
	c := Command{ID: task.ID, RootID: task.RootID, CommandID: ID(), ExpectedVersion: item.RootVersion, Span: &TaskSpan{FollowParent: true}}
	if _, err = e.SetTaskSpan(c, task.StartAt, item.Until); err != nil {
		t.Fatal(err)
	}
	if got := onDate(t, e, "2026-10-22"); len(got) != 3 {
		t.Fatal(got)
	}
	if got := onDate(t, e, "2026-10-21"); len(got) != 2 {
		t.Fatal(got)
	}
	plan, err = e.DailyPlan("2026-10-22")
	if err != nil || len(plan.Due) != 0 {
		t.Fatal(plan, err)
	}
}
