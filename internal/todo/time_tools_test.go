package todo

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestFocusNetAcrossPauseRestartAndCorrection(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 10, 20, 10, 0, 0, 0, time.Local)
	open := func() *Engine {
		e, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		e.now = func() time.Time { return at }
		return e
	}
	e := open()
	r := mustRoot(t, e, "季度总结", ptr(today(at)))
	c := child(t, e, r, "汇总数字")
	if err := e.SaveFocusQueue([]string{c.ID, r.ID}); err != nil {
		t.Fatal(err)
	}
	items, err := e.FocusChoices("汇总")
	if err != nil || len(items) != 2 || !items[0].Queued || items[0].Path != r.Title || items[0].ID != c.ID {
		t.Fatal(items, err)
	}
	f, err := e.FocusAction("start", 25, &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FocusAction("start", 5, &r.ID); err == nil {
		t.Fatal("active session overwritten")
	}
	at = at.Add(7 * time.Minute)
	paused, err := e.FocusAction("pause", 0, nil)
	if err != nil || paused.NetSeconds != 420 {
		t.Fatal(paused, err)
	}
	at = at.Add(3 * time.Minute)
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	e = open()
	defer e.Close()
	if _, err = e.FocusAction("resume", 0, nil); err != nil {
		t.Fatal(err)
	}
	at = at.Add(2 * time.Minute)
	stopped, err := e.FocusAction("stop", 0, nil)
	if err != nil || stopped.ID != f.ID || stopped.NetSeconds != 540 || stopped.Remaining != 960 {
		t.Fatal(stopped, err)
	}
	if err = e.CorrectFocus(FocusCorrection{ID: f.ID, TaskID: &r.ID, Seconds: 541}); err == nil {
		t.Fatal("must not pad a session")
	}
	if err = e.CorrectFocus(FocusCorrection{ID: f.ID, TaskID: &r.ID, Seconds: 499}); err != nil {
		t.Fatal(err)
	}
	if err = e.CorrectFocus(FocusCorrection{StartedAt: at.Add(-time.Hour).UnixMilli(), TaskID: &c.ID, Seconds: 900}); err != nil {
		t.Fatal(err)
	}
	history, err := e.FocusHistory(today(at))
	if err != nil || len(history) != 2 || history[0].NetSeconds != 499 || val(history[0].TaskID) != r.ID || !history[0].Adjusted {
		t.Fatal(history, err)
	}
	js, err := e.Export("json", Query{View: "all"}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	var data Transfer
	if err = json.Unmarshal([]byte(js), &data); err != nil || len(data.Focus) != 2 {
		t.Fatal(data.Focus, err)
	}
	if _, err = e.PreviewImport(js, "json", nil, true); err != nil {
		t.Fatal(err)
	}
}

func TestFocusAwayAndBreak(t *testing.T) {
	e := testEngine(t)
	now := e.now()
	f, err := e.FocusAction("start", 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.MarkFocusAway(f.ID, now.Add(time.Minute).UnixMilli(), now.Add(3*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = e.ResolveAway(f.ID, true); err != nil {
		t.Fatal(err)
	}
	after, err := e.ActiveFocus()
	if err != nil || after.Deadline != f.Deadline+120000 || after.Away != 0 || !after.Adjusted {
		t.Fatal(after, err)
	}
	e.now = func() time.Time { return now.Add(8 * time.Minute) }
	if err = e.Tick(); err != nil {
		t.Fatal(err)
	}
	after, _ = e.ActiveFocus()
	if after.NetSeconds != 300 || after.Remaining != 0 || val(after.FinishedAt) != after.Deadline {
		t.Fatal(after)
	}
	if err = e.MarkFocusAway(f.ID, now.Add(6*time.Minute).UnixMilli(), now.Add(20*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = e.ResolveAway(f.ID, true); err != nil {
		t.Fatal(err)
	}
	after, _ = e.ActiveFocus()
	if after.NetSeconds != 240 {
		t.Fatal(after)
	}
	b, err := e.FocusAction("break", 15, nil)
	if err != nil || !b.Break {
		t.Fatal(b, err)
	}
	settings, _ := e.Settings()
	if settings["focusMinutes"] != "5" {
		t.Fatal("break changed last focus length")
	}
}

func TestCountdownCalendarRulesAndSilentEdit(t *testing.T) {
	e := testEngine(t)
	now := e.now()
	at := time.Date(2028, 2, 29, 0, 0, 0, 0, time.Local)
	c := Countdown{Name: "周年", Frequency: "yearly", AllDay: true, Target: at.UnixMilli(), Alarm: "09:30", Offset: 7 * 86400, ShortMonth: "skip", OnCalendar: true}
	preview, err := e.CountdownPreview(c)
	if err != nil || len(preview) != 3 || time.UnixMilli(preview[1].Target).In(time.Local).Year() != 2032 || time.UnixMilli(preview[0].Fire).In(time.Local).Format("2006-01-02 15:04") != "2028-02-22 09:30" {
		t.Fatal(preview, err)
	}
	c.ShortMonth = "last"
	preview, err = e.CountdownPreview(c)
	if err != nil || today(time.UnixMilli(preview[1].Target).In(time.Local)) != "2029-02-28" {
		t.Fatal(preview, err)
	}
	if err = e.SaveCountdown(c); err != nil {
		t.Fatal(err)
	}
	cs, _ := e.Countdowns()
	c = cs[0]
	c.Name = "改名"
	if err = e.SaveCountdown(c); err != nil {
		t.Fatal(err)
	}
	cs, _ = e.Countdowns()
	if cs[0].Enabled || !cs[0].OnCalendar {
		t.Fatal(cs)
	}
	var n int
	if err = e.db.QueryRow("SELECT COUNT(*) FROM notification_jobs WHERE state='pending'").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err = e.advanceCountdowns(at.Add(18 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	cs, _ = e.Countdowns()
	if cs[0].Target != at.UnixMilli() {
		t.Fatal("advanced an all-day event too soon")
	}
	if err = e.advanceCountdowns(at.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	cs, _ = e.Countdowns()
	if cs[0].Target != preview[1].Target || cs[0].Enabled {
		t.Fatal("silent cycle did not advance", cs)
	}
	c = Countdown{Name: "本日", AllDay: true, Target: now.UnixMilli(), Frequency: "none", Alarm: "11:00", Enabled: true}
	if err = e.SaveCountdown(c); err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return now.AddDate(0, 0, 1) }
	cs, _ = e.Countdowns()
	c = cs[0]
	c.Enabled = false
	c.Archived = true
	if err = e.SaveCountdown(c); err != nil {
		t.Fatal(err)
	}
	if err = e.ToggleCountdown(c.ID, true); err == nil {
		t.Fatal("reactivated archived reminder")
	}
}

func TestTimeNoticeHandlingAndQuietSummary(t *testing.T) {
	e := testEngine(t)
	now := e.now()
	if err := e.SaveReminderSettings(ReminderOptions{Quiet: true, Start: "09:00", End: "11:00", Private: true}); err != nil {
		t.Fatal(err)
	}
	notices := []Notice{}
	e.Notify = func(n Notice) error { notices = append(notices, n); return nil }
	for i := 0; i < 3; i++ {
		r := mustRoot(t, e, fmt.Sprintf("私密标题 %d", i), ptr(today(now)))
		c := cmd(t, e, r)
		c.Title = r.Title
		c.Date = r.Date
		c.Color = "none"
		c.Postpone = "off"
		c.Alarm = &ReminderRule{Kind: "once", FireAt: now.Add(time.Minute).UnixMilli(), AllowQuiet: i == 2}
		if _, err := e.Update(c); err != nil {
			t.Fatal(err)
		}
	}
	timeline, err := e.NoticeTimeline()
	if err != nil || len(timeline) != 3 {
		t.Fatal(timeline, err)
	}
	e.now = func() time.Time { return now.Add(time.Minute) }
	if err = e.Tick(); err != nil {
		t.Fatal(err)
	}
	if len(notices) != 1 || notices[0].Title != "有一项待办" {
		t.Fatal(notices)
	}
	quiet, err := e.Notices()
	if err != nil || len(quiet) != 2 {
		t.Fatal(quiet, err)
	}
	e.now = func() time.Time { return now.Add(time.Hour) }
	if err = e.Tick(); err != nil || len(notices) != 2 || notices[1].Title != "有一项待办" {
		t.Fatal(notices, err)
	}
	if err = e.Tick(); err != nil || len(notices) != 2 {
		t.Fatal("duplicate quiet summary", notices, err)
	}
	if err = e.NoticeAction(quiet[0].ID, "snooze", e.now().Add(10*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	pending, _ := e.Notices()
	if len(pending) != 1 || pending[0].ID != quiet[1].ID {
		t.Fatal(pending)
	}
	if err = e.NoticeAction(quiet[1].ID, "complete", 0); err != nil {
		t.Fatal(err)
	}
	tsk, _ := e.FindTask(quiet[1].SourceID)
	if tsk.Status != "completed" {
		t.Fatal(tsk)
	}
	e.now = func() time.Time { return now.Add(70 * time.Minute) }
	if err = e.Tick(); err != nil || len(notices) != 3 || notices[2].SourceID != quiet[0].SourceID {
		t.Fatal(notices, err)
	}
	if err = e.NoticeAction(notices[2].ID, "dismiss", 0); err != nil {
		t.Fatal(err)
	}
}
func TestIndependentChildRelativeReminder(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	now := e.now()
	r := mustRoot(t, e, "工作", ptr(today(now)))
	task := child(t, e, r, "独立步骤")
	c := cmd(t, e, task)
	c.Title = task.Title
	c.Span = &TaskSpan{Start: now.UnixMilli(), End: ptr(now.Add(2 * time.Hour).UnixMilli())}
	c.Alarm = &ReminderRule{Kind: "end", Minutes: 30}
	if _, err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	check := func(count int, fireAt int64) {
		t.Helper()
		timeline, err := e.NoticeTimeline()
		if err != nil || len(timeline) != count || count > 0 && (timeline[0].FireAt != fireAt || timeline[0].SourceID != task.ID) {
			t.Fatal(timeline, err)
		}
	}
	check(1, now.Add(90*time.Minute).UnixMilli())
	if _, err := e.SetTaskSpan(cmd(t, e, task), now.UnixMilli(), ptr(now.Add(4*time.Hour).UnixMilli())); err != nil {
		t.Fatal(err)
	}
	check(1, now.Add(210*time.Minute).UnixMilli())
	if err := e.CompleteTimeTask(r.ID); err != nil {
		t.Fatal(err)
	}
	check(0, 0)
}

func TestCaptureAtomicMetadataAndAlarmRestore(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	now := e.now()
	at := now.Add(3 * time.Hour).UnixMilli()
	command := Command{CommandID: ID(), Title: "核对差旅", Date: ptr(today(now)), Description: "票据链接", Details: &DetailEdit{TaskDetails: TaskDetails{SourceURL: "https://example.org/invoice"}}, CaptureTags: []string{"重要", "差旅", "差旅"}, Alarm: &ReminderRule{Kind: "once", FireAt: at}}
	tasks, err := e.Create(command)
	if err != nil || len(tasks) != 1 || len(tasks[0].TagIDs) != 2 {
		t.Fatal(tasks, err)
	}
	id := tasks[0].ID
	retry, err := e.Create(command)
	if err != nil || len(retry) != 1 || retry[0].ID != id {
		t.Fatal("retry", retry, err)
	}
	command.CommandID = ID()
	command.CaptureTags = []string{"应回滚"}
	command.Details.SourceURL = "not-a-link"
	if _, err = e.Create(command); err == nil {
		t.Fatal("invalid details accepted")
	}
	tags, err := e.Tags()
	if err != nil || len(tags) != 3 {
		t.Fatal("partial write", tags, err)
	}
	titles, err := e.CaptureTitles(today(now))
	if err != nil || len(titles) != 1 || titles[0].ID != id {
		t.Fatal(titles, err)
	}
	js, err := e.Export("json", Query{View: "all"}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.PreviewImport(js, "json", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.CommitImport(p.Token); err != nil {
		t.Fatal(err)
	}
	tree, err := e.ReadTree(id)
	if err != nil || len(tree) != 1 || tree[0].Alarm == nil || tree[0].Alarm.FireAt != at || tree[0].Details == nil || tree[0].Details.SourceURL != "https://example.org/invoice" {
		t.Fatal(tree, err)
	}
	rows, err := e.NoticeTimeline()
	if err != nil || len(rows) != 1 || rows[0].SourceID != id || rows[0].FireAt != at {
		t.Fatal(rows, err)
	}
	if _, err = e.Delete(cmd(t, e, tree[0])); err != nil {
		t.Fatal(err)
	}
	changes, err := e.TaskChanges("")
	if err != nil || !changes.Undoable {
		t.Fatal(changes, err)
	}
	if err = e.UndoChange(changes.Revision); err != nil {
		t.Fatal(err)
	}
	rows, err = e.NoticeTimeline()
	if err != nil || len(rows) != 1 || rows[0].SourceID != id || rows[0].FireAt != at {
		t.Fatal(rows, err)
	}
}

func TestDailyRuleProjectedOverlap(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	now := e.now()
	end := now.AddDate(0, 0, 3).UnixMilli()
	first := now.AddDate(0, 0, 1).Add(time.Hour).UnixMilli()
	command := Command{CommandID: ID(), Title: "周计划", Date: ptr(today(now)), Span: &TaskSpan{Start: now.UnixMilli(), End: &end}, Alarm: &ReminderRule{Kind: "daily", FireAt: first, Clock: "11:00"}, RemindAt: &first, ReminderTime: ptr("11:00")}
	tasks, err := e.Create(command)
	if err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		rows, err := e.NoticeTimeline()
		if err != nil || len(rows) != 2 || rows[0].FireAt != first || rows[1].FireAt != first+86400000 {
			t.Fatal("daily preview and scheduled jobs must agree on the first/last eligible instants", rows, err)
		}
	}
	check()
	if err = e.EnsureThrough(today(now.AddDate(0, 0, 3))); err != nil {
		t.Fatal(err)
	}
	check()
	root := tasks[0]
	command = cmd(t, e, root)
	command.Title = root.Title
	command.Date = root.Date
	command.Postpone = "off"
	command.Color = "none"
	command.Alarm = &ReminderRule{Kind: "once", FireAt: first}
	if _, err = e.Update(command); err != nil {
		t.Fatal(err)
	}
	rows, err := e.NoticeTimeline()
	if err != nil || len(rows) != 1 || rows[0].FireAt != first || rows[0].SourceID != root.ID {
		t.Fatal("one-off repeated", rows, err)
	}
}

func TestTimeNoticeRecreateAfterSubmitting(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	now := e.now()
	root := mustRoot(t, e, "重新安排", ptr(today(now)))
	e.Notify = func(Notice) error { return nil }
	set := func(rule ReminderRule) {
		t.Helper()
		c := cmd(t, e, root)
		c.Title = root.Title
		c.Date = root.Date
		c.Color = "none"
		c.Postpone = "off"
		c.Alarm = &rule
		if _, err := e.Update(c); err != nil {
			t.Fatal(err)
		}
	}
	first := now.Add(time.Minute).UnixMilli()
	set(ReminderRule{Kind: "once", FireAt: first})
	e.now = func() time.Time { return now.Add(time.Minute) }
	if err := e.Tick(); err != nil {
		t.Fatal(err)
	}
	set(ReminderRule{Kind: "clear"})
	second := first + 120000
	set(ReminderRule{Kind: "once", FireAt: second})
	rows, err := e.NoticeTimeline()
	if err != nil || len(rows) != 1 || rows[0].FireAt != second {
		t.Fatal("new job shadowed by submitted reminder", rows, err)
	}
	var original int64
	if err = e.db.QueryRow("SELECT fire_at FROM notification_jobs WHERE source_id=? AND state='submitted'", root.ID).Scan(&original); err != nil || original != first {
		t.Fatal("past notification changed", original, err)
	}
}

func TestDailyRuleReachesExistingExceptions(t *testing.T) {
	e := testEngine(t)
	if err := e.UpgradeTaskPeriods(); err != nil {
		t.Fatal(err)
	}
	now := e.now()
	c := Command{CommandID: ID(), Title: "检查窗口", Date: ptr(today(now)), Span: &TaskSpan{Start: now.UnixMilli(), End: ptr(now.AddDate(0, 0, 4).UnixMilli())}}
	tasks, err := e.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	root := tasks[0]
	if err = e.EnsureThrough(today(now.AddDate(0, 0, 3))); err != nil {
		t.Fatal(err)
	}
	date := today(now.AddDate(0, 0, 2))
	var exception string
	if err = e.db.QueryRow("SELECT id FROM tasks WHERE logical_id=? AND planned_date=?", root.LogicalID, date).Scan(&exception); err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Exec("UPDATE tasks SET is_exception=1 WHERE id=?", exception); err != nil {
		t.Fatal(err)
	}
	first := now.Add(time.Hour).UnixMilli()
	c = cmd(t, e, root)
	c.Title = root.Title
	c.Date = root.Date
	c.Color = "none"
	c.Postpone = "off"
	c.Alarm = &ReminderRule{Kind: "daily", FireAt: first, Clock: "11:00"}
	c.RemindAt = &first
	c.ReminderTime = ptr("11:00")
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	var actual int64
	if err = e.db.QueryRow("SELECT fire_at FROM notification_jobs WHERE source_id=? AND state='pending'", exception).Scan(&actual); err != nil || actual != first+2*86400000 {
		t.Fatal("missing existing date", actual, err)
	}
	task, err := e.FindTask(exception)
	if err != nil {
		t.Fatal(err)
	}
	c = cmd(t, e, task)
	c.Title = task.Title
	c.Date = task.Date
	c.Color = "none"
	c.Postpone = "off"
	c.Alarm = &ReminderRule{Kind: "clear"}
	if _, err = e.Update(c); err != nil {
		t.Fatal(err)
	}
	if err = e.EnsureThrough(today(now.AddDate(0, 0, 4))); err != nil {
		t.Fatal(err)
	}
	timeline, err := e.NoticeTimeline()
	if err != nil || len(timeline) > 0 {
		t.Fatal("removed alarm reappeared", timeline, err)
	}
}
