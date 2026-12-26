package todo

import (
	"changeme/internal/localcalendar"
	"fmt"
	"testing"
	"time"
)

func calendarEngine(t *testing.T) *Engine {
	t.Helper()
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	return e
}
func calCmd(t Task, kind string) Command {
	return Command{CommandID: ID(), ID: t.ID, RootID: t.RootID, ExpectedVersion: fmt.Sprint(t.Version), Calendar: &CalendarChange{Kind: kind}}
}
func TestCalendarDiscreteAtomicAndUnscheduled(t *testing.T) {
	e := calendarEngine(t)
	id := ID()
	days := []string{"2026-10-21", "2026-10-23"}
	out, err := e.CalendarCreateDays(id, "独立日", days)
	if err != nil || len(out) != 2 || out[0].LogicalID == out[1].LogicalID {
		t.Fatal(out, err)
	}
	again, err := e.CalendarCreateDays(id, "独立日", days)
	if err != nil || again[0].ID != out[0].ID {
		t.Fatal(again, err)
	}
	if _, err = e.CalendarCreateDays(id, "重复请求", days); err == nil {
		t.Fatal("receipt reused")
	}
	if _, err = e.CalendarCreateDays(ID(), "无效", []string{days[0], "2026-13-01"}); err == nil {
		t.Fatal("wrong day accepted")
	}
	snap, err := e.Query(Query{View: "month", Date: days[0], End: days[1]})
	if err != nil || len(snap.Tasks) != 2 || *snap.Tasks[1].Date != days[1] {
		t.Fatal(snap, err)
	}
	unscheduled, err := e.Create(Command{CommandID: ID(), Unscheduled: true, Title: "收集箱"})
	if err != nil {
		t.Fatal(err)
	}
	c := calCmd(unscheduled[0], "range")
	c.Date = &days[0]
	start, _ := time.ParseInLocation(time.DateOnly, *c.Date, e.location())
	c.Span = &TaskSpan{Start: start.UnixMilli(), End: ptr(start.AddDate(0, 0, 1).UnixMilli() - 1)}
	scheduled, err := e.CalendarEdit(c)
	if err != nil || scheduled[0].ID != unscheduled[0].ID || scheduled[0].SeriesID == nil || *scheduled[0].Date != days[0] {
		t.Fatal(scheduled, err)
	}
}
func TestCalendarBlocksMilestonesAndDays(t *testing.T) {
	e := calendarEngine(t)
	a := time.Date(2026, 10, 20, 9, 0, 0, 0, e.location())
	c := Command{CommandID: ID(), Title: "计划", Date: ptr("2026-10-20"), Span: &TaskSpan{Start: a.UnixMilli(), End: ptr(a.AddDate(0, 0, 3).UnixMilli())}}
	ts, err := e.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	task := ts[0]
	b := calCmd(task, "block")
	b.Calendar.Day = *task.Date
	b.Calendar.Block = &ClockSlot{Start: 600, End: 660}
	ts, err = e.CalendarEdit(b)
	if err != nil {
		t.Fatal(err)
	}
	task = ts[0]
	if task.StartAt != c.Span.Start || val(task.EndAt) != *c.Span.End {
		t.Fatal("执行时段改变了范围")
	}
	m := calCmd(task, "milestone")
	m.Calendar.Milestone = ptr("2026-10-21")
	ts, err = e.CalendarEdit(m)
	if err != nil {
		t.Fatal(err)
	}
	task = ts[0]
	d := calCmd(task, "day")
	d.Date = ptr("2026-10-21")
	if _, err = e.CalendarEdit(d); err == nil {
		t.Fatal("covered date overwritten")
	}
	d.Date = ptr("2026-10-24")
	ts, err = e.CalendarEdit(d)
	if err != nil || val(ts[0].Date) != *d.Date || ts[0].StartAt != task.StartAt {
		t.Fatal(ts, err)
	}
	extras, err := e.CalendarExtras("2026-10-20", "2026-10-25")
	if err != nil || len(extras.Blocks) != 1 || extras.Blocks[0].Day != *d.Date || extras.Milestones[task.LogicalID] != "2026-10-21" {
		t.Fatal(extras, err)
	}
	rows, err := e.GanttTasks()
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
}
func TestCalendarSourcesPrivacyAvailabilityAndChanges(t *testing.T) {
	e := calendarEngine(t)
	at := func(hour, minute int) int64 {
		return time.Date(2026, 10, 20, hour, minute, 0, 0, e.location()).UnixMilli()
	}
	a, b := at(-24, 0), at(48, 0)
	source := localcalendar.Event{ID: "a", StableID: "event", Title: "敏感", Location: "地址", CalendarID: "x", Start: at(9, 30), End: at(10, 30)}
	second := localcalendar.Event{ID: "b", CalendarID: "y", Title: "资料", Start: at(10, 0), End: at(11, 0)}
	ids := []string{"x", "y"}
	save := func(events []localcalendar.Event, errs map[string]string) {
		t.Helper()
		if err := e.CacheCalendars(ids, localcalendar.Result{Events: events}, errs, a, b, ""); err != nil {
			t.Fatal(err)
		}
	}
	save([]localcalendar.Event{source, second}, nil)
	if err := e.SaveCalendarHours(CalendarHours{Start: 540, End: 1080, LunchStart: 720, LunchEnd: 780, Before: 10, After: 10}); err != nil {
		t.Fatal(err)
	}
	free, err := e.CalendarAvailability("2026-10-20")
	if err != nil || free.Stale || free.Minutes != 370 || len(free.Slots) != 3 {
		t.Fatal(free, err)
	}
	if err = e.CalendarPrivacy("x", true); err != nil {
		t.Fatal(err)
	}
	state, err := e.LocalCalendarState(a, b)
	if err != nil || state.Events[0].Title != "忙碌" || state.Events[0].Location != "" {
		t.Fatal(state, err)
	}
	ts, err := e.CalendarEdit(Command{CommandID: ID(), Title: "准备", Date: ptr("2026-10-20"), Calendar: &CalendarChange{Kind: "link", Event: source.ID, Anchor: "before"}})
	if err != nil {
		t.Fatal(err)
	}
	source.ID = "changed"
	source.Start = at(12, 30)
	source.End = at(13, 30)
	save([]localcalendar.Event{source}, map[string]string{"y": "无权限"})
	state, err = e.LocalCalendarState(a, b)
	if err != nil || !state.Stale || len(state.Events) != 2 || state.Events[1].Title != "忙碌" || state.Events[0].Title != "资料" {
		t.Fatal(state, err)
	}
	extras, err := e.CalendarExtras("2026-10-19", "2026-10-22")
	if err != nil || len(extras.Changes) != 1 || extras.Changes[0].TaskID != ts[0].ID || *extras.Changes[0].New != source.Start {
		t.Fatal(extras, err)
	}
	save(nil, nil)
	extras, err = e.CalendarExtras("2026-10-19", "2026-10-22")
	if err != nil || len(extras.Changes) != 1 || !extras.Changes[0].Cancelled {
		t.Fatal(extras, err)
	}
	if _, err = e.CalendarEdit(calCmd(ts[0], "ignore")); err != nil {
		t.Fatal(err)
	}
	extras, err = e.CalendarExtras("2026-10-19", "2026-10-22")
	if err != nil || len(extras.Changes) > 0 {
		t.Fatal(extras, err)
	}
}
func TestCalendarRangeShiftFromContinuation(t *testing.T) {
	for _, offset := range []int{0, 1} {
		e := calendarEngine(t)
		at := time.Date(2026, 10, 23, 9, 0, 0, 0, e.location())
		c := Command{Title: "持续任务", Date: ptr("2026-10-23"), Span: &TaskSpan{Start: at.UnixMilli(), End: ptr(at.AddDate(0, 0, 2).UnixMilli())}}
		base, err := e.Create(c)
		if err != nil {
			t.Fatal(err)
		}
		child(t, e, base[0], "child")
		query := Query{View: "month", Date: "2026-10-22", End: "2026-11-01"}
		snap, err := e.Query(query)
		if err != nil || len(snap.Tasks) != 6 {
			t.Fatal(len(snap.Tasks), err)
		}
		move := calCmd(snap.Tasks[offset*2], "range")
		move.Date = ptr(today(at.AddDate(0, 0, 5+offset)))
		move.Span = &TaskSpan{Start: at.AddDate(0, 0, 5).UnixMilli(), End: ptr(at.AddDate(0, 0, 7).UnixMilli())}
		if _, err = e.CalendarEdit(move); err != nil {
			t.Fatal(err)
		}
		after, err := e.Query(query)
		if err != nil || len(after.Tasks) != 6 {
			for _, v := range after.Tasks {
				t.Log(val(v.Date), v.ID, v.Exception)
			}
			t.Fatalf("offset=%d got %d, err %v", offset, len(after.Tasks), err)
		}
	}
}

func TestCalendarIndependentChildFutureMove(t *testing.T) {
	e := calendarEngine(t)
	at := time.Date(2026, 10, 20, 8, 30, 0, 0, e.location())
	c := Command{Title: "持续任务", Date: ptr("2026-10-20"), Span: &TaskSpan{Start: at.UnixMilli(), End: ptr(at.AddDate(0, 0, 5).UnixMilli())}}
	rows, err := e.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	sub := child(t, e, rows[0], "独立排期")
	start := at.AddDate(0, 0, 2).UnixMilli()
	if _, err = e.SetTaskSpan(cmd(t, e, sub), start, &start); err != nil {
		t.Fatal(err)
	}
	query := func(d string) []Task {
		snap, err := e.Query(Query{View: "day", Date: d})
		if err != nil {
			t.Fatal(err)
		}
		return snap.Tasks
	}
	current := query("2026-10-22")
	if len(current) != 2 || len(query("2026-10-23")) != 1 {
		t.Fatal(current)
	}
	plan, err := e.DailyPlan("2026-10-23")
	if err != nil || len(plan.Due) != 1 || plan.Due[0].Task.LogicalID != current[1].LogicalID {
		t.Fatal(plan, err)
	}
	future := at.AddDate(0, 0, 3).UnixMilli()
	c = calCmd(current[1], "range")
	c.ExpectedVersion = fmt.Sprint(current[0].Version)
	c.Span = &TaskSpan{Start: future, End: &future}
	if _, err = e.CalendarEdit(c); err != nil {
		t.Fatal(err)
	}
	if old, next := query("2026-10-22"), query("2026-10-23"); len(old) != 1 || len(next) != 2 {
		t.Fatalf("child missing: old %d; next %d", len(old), len(next))
	}
}

func TestCalendarAcceptStampAndRetrySource(t *testing.T) {
	e := calendarEngine(t)
	at := func(hour int) int64 { return time.Date(2026, 10, 20, hour, 0, 0, 0, e.location()).UnixMilli() }
	from, until := at(-24), at(48)
	event := localcalendar.Event{ID: "evt", StableID: "event", CalendarID: "work", Title: "例会", Start: at(9), End: at(10)}
	allDay := localcalendar.Event{ID: "all", CalendarID: "trip", Title: "外出", Start: at(-8), End: at(16), AllDay: true, Day: "2026-10-20", Until: "2026-10-21", Free: true}
	ids := []string{"work", "trip"}
	if err := e.CacheCalendars(ids, localcalendar.Result{Events: []localcalendar.Event{event}}, map[string]string{"trip": "读取失败"}, from, until, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.CacheCalendars(ids, localcalendar.Result{Events: []localcalendar.Event{allDay}}, nil, from, until, "trip"); err != nil {
		t.Fatal(err)
	}
	state, err := e.LocalCalendarState(from, until)
	if err != nil || state.Stale || len(state.Events) != 2 || state.Events[0].Start != at(0) || state.Events[0].End != at(24) || state.Events[1].ID != event.ID {
		t.Fatal(state, err)
	}
	items, err := e.CalendarEdit(Command{CommandID: ID(), Title: "准备 · 例会 2026-10-20 09:00", Date: ptr("2026-10-20"), Calendar: &CalendarChange{Kind: "link", Event: event.ID, Anchor: "before"}})
	if err != nil {
		t.Fatal(err)
	}
	task := items[0]
	event.Start = at(11)
	event.End = at(12)
	if err = e.CacheCalendars(ids, localcalendar.Result{Events: []localcalendar.Event{event}}, nil, from, until, "work"); err != nil {
		t.Fatal(err)
	}
	stale := calCmd(task, "ignore")
	stale.Calendar.Event = fmt.Sprint(at(10))
	if _, err = e.CalendarEdit(stale); err == nil {
		t.Fatal("stale action must not dismiss a newer change")
	}
	accept := calCmd(task, "accept")
	accept.Calendar.Event = fmt.Sprint(at(11))
	accept.Calendar.Previous = at(9)
	accept.Span = &TaskSpan{Start: task.StartAt, End: task.EndAt}
	items, err = e.CalendarEdit(accept)
	if err != nil || len(items) == 0 || items[0].Title != "准备 · 例会 2026-10-20 11:00" {
		t.Fatal(items, err)
	}
	extras, err := e.CalendarExtras("2026-10-19", "2026-10-22")
	if err != nil || len(extras.Changes) != 0 {
		t.Fatal(extras, err)
	}
}
