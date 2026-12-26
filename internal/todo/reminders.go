package todo

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

type ReminderRule struct {
	Kind       string `json:"kind"`
	FireAt     int64  `json:"fireAt"`
	Minutes    int    `json:"minutes"`
	AllowQuiet bool   `json:"allowQuiet"`
	Clock      string `json:"clock"`
	Generation int    `json:"generation"`
	TaskID     string `json:"taskId"`
}

type ReminderOptions struct {
	Quiet   bool   `json:"quiet"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Private bool   `json:"private"`
}

func (e *Engine) reminderOptions() (o ReminderOptions, err error) {
	err = e.db.QueryRow("SELECT quiet,quiet_start,quiet_end,private FROM reminder_options WHERE id=1").Scan(&o.Quiet, &o.Start, &o.End, &o.Private)
	return
}
func (e *Engine) ReminderSettings() (ReminderOptions, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reminderOptions()
}
func (e *Engine) SaveReminderSettings(o ReminderOptions) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, se := time.Parse("15:04", o.Start)
	_, ee := time.Parse("15:04", o.End)
	if se != nil || ee != nil || o.Start == o.End {
		return fail("VALIDATION_ERROR", "请设置不同的开始与结束时刻")
	}
	_, err := e.db.Exec("UPDATE reminder_options SET quiet=?,quiet_start=?,quiet_end=?,private=? WHERE id=1", o.Quiet, o.Start, o.End, o.Private)
	if err == nil {
		e.signal()
	}
	return err
}
func (o ReminderOptions) quietAt(now time.Time) bool {
	if !o.Quiet {
		return false
	}
	clock := now.Format("15:04")
	if o.Start < o.End {
		return clock >= o.Start && clock < o.End
	}
	return clock >= o.Start || clock < o.End
}
func (e *Engine) sendNotice(n Notice, o ReminderOptions) error {
	if e.Notify == nil {
		return fail("NOT_SUPPORTED", "当前环境无法发送系统通知")
	}
	if o.Private {
		n.Title = "有一项待办"
	}
	return e.Notify(n)
}
func (e *Engine) TestNotice() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	o, err := e.reminderOptions()
	if err != nil {
		return err
	}
	return e.sendNotice(Notice{ID: ID(), Title: "测试通知 · 你可以在这里接收任务提醒", SourceType: "test"}, o)
}
func reminderKey(t Task) string {
	if t.LogicalID != "" {
		return t.LogicalID
	}
	return t.ID
}
func (r ReminderRule) resolve(t Task, day string, loc *time.Location) (int64, error) {
	switch r.Kind {
	case "once":
		return r.FireAt, nil
	case "start":
		return t.StartAt - int64(r.Minutes)*60000, nil
	case "end":
		if t.EndAt == nil {
			return 0, nil
		}
		return *t.EndAt - int64(r.Minutes)*60000, nil
	case "daily":
		if day == "" {
			return 0, nil
		}
		at, err := wallTime(day, r.Clock, loc)
		if err != nil {
			return 0, err
		}
		if today(time.UnixMilli(r.FireAt).In(loc)) > day {
			return 0, nil
		}
		if t.EndAt != nil && *t.EndAt < at.UnixMilli() {
			return 0, nil
		}
		if t.StartAt > 0 && t.StartAt > at.UnixMilli() {
			return 0, nil
		}
		return at.UnixMilli(), nil
	}
	return 0, fail("VALIDATION_ERROR", "未知提醒方式")
}

type ruleDB interface {
	Query(string, ...any) (*sql.Rows, error)
}

func reminderRules(db ruleDB, items []Task) (map[string]ReminderRule, error) {
	out := map[string]ReminderRule{}
	if len(items) == 0 {
		return out, nil
	}
	keys := []any{}
	seen := map[string]bool{}
	for _, t := range items {
		key := reminderKey(t)
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	for len(keys) > 0 {
		n := min(len(keys), 900)
		rows, err := db.Query("SELECT logical_id,task_id,kind,fire_at,offset_minutes,allow_quiet,generation,clock FROM reminder_rules WHERE logical_id IN ("+strings.TrimSuffix(strings.Repeat("?,", n), ",")+")", keys[:n]...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var key string
			var r ReminderRule
			if err = rows.Scan(&key, &r.TaskID, &r.Kind, &r.FireAt, &r.Minutes, &r.AllowQuiet, &r.Generation, &r.Clock); err != nil {
				rows.Close()
				return nil, err
			}
			out[key] = r
		}
		if err = rows.Close(); err != nil {
			return nil, err
		}
		keys = keys[n:]
	}
	return out, nil
}
func (e *Engine) attachReminders(db ruleDB, items []Task) error {
	rules, err := reminderRules(db, items)
	if err != nil || len(rules) == 0 {
		return err
	}
	dates := map[string]string{}
	for _, t := range items {
		if t.ParentID == nil {
			dates[t.ID] = val(t.Date)
		}
	}
	for i, t := range items {
		if r, ok := rules[reminderKey(t)]; ok {
			if t.FollowParent || r.Kind != "daily" && t.ID != r.TaskID {
				items[i].RemindAt = nil
				items[i].ReminderTime = nil
				continue
			}
			at, er := r.resolve(t, dates[t.RootID], e.location())
			if er != nil {
				return er
			}
			if at > 0 {
				r.FireAt = at
			} else if r.Kind == "daily" && r.TaskID != t.ID {
				items[i].RemindAt = nil
				items[i].ReminderTime = nil
				continue
			}
			items[i].Alarm = &r
		}
	}
	return nil
}

// Rules live on logical tasks. Offsets are resolved against the effective
// span in the same transaction that moves the task. A one-off never repeats.
func (e *Engine) applyReminderRuleTx(tx *sql.Tx, c Command, m, old map[string]Task, op string) error {
	t, ok := m[c.ID]
	if !ok {
		return nil
	}
	r := c.Alarm
	if r == nil && op == "move" && t.Date == nil {
		r = &ReminderRule{Kind: "clear"}
	}
	// A title or date edit can refresh legacy reminder columns. Only an
	// explicit reminder command may replace the independent rule.
	if r == nil {
		return nil
	}
	key := reminderKey(t)
	if _, err := tx.Exec(`UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id IN (SELECT id FROM tasks WHERE logical_id=? OR id=?) AND state IN ('pending','quiet')`, key, t.ID); err != nil {
		return err
	}
	if r.Kind != "daily" && t.SeriesID != nil {
		// Future exceptions are intentionally kept by refreshDailyTemplateTx.
		// Do not let their old daily columns spring back after removing a rule.
		if _, err := tx.Exec("UPDATE tasks SET remind_at=NULL, reminder_local_time=NULL, reminder_timezone=NULL WHERE logical_id=? AND id<>? AND status='pending' AND remind_at IS NOT NULL", key, t.ID); err != nil {
			return err
		}
		if t.RuleID != nil {
			rule, err := ruleScan(tx.QueryRow("SELECT "+ruleColumns+" FROM repeat_rules WHERE id=?", *t.RuleID))
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			for i, old := range rule.Template {
				if reminderKey(old) == key && (old.RemindAt != nil || old.ReminderTime != nil) {
					rule.Template[i].RemindAt = nil
					rule.Template[i].ReminderTime = nil
					rule.Template[i].ReminderZone = nil
					if err = putRule(tx, rule); err != nil {
						return err
					}
					break
				}
			}
		}
	}
	if r.Kind == "clear" {
		_, err := tx.Exec("DELETE FROM reminder_rules WHERE logical_id=?", key)
		return err
	}
	if t.Status != "pending" || t.ParentID != nil && t.FollowParent {
		return fail("VALIDATION_ERROR", "仅能提醒未完成且独立排期的任务")
	}
	day := val(m[t.RootID].Date)
	if r.Minutes < 0 || r.Minutes > 366*24*60 || r.Kind == "daily" && day == "" {
		return fail("VALIDATION_ERROR", "提醒时间或提前量不正确")
	}
	at, err := r.resolve(t, day, e.location())
	if err != nil {
		return err
	}
	if r.Kind == "daily" && at == 0 && r.FireAt > 0 {
		fireDay := today(time.UnixMilli(r.FireAt).In(e.location()))
		if fireDay > day {
			at, err = r.resolve(t, fireDay, e.location())
			if err != nil {
				return err
			}
		}
	}
	if at <= e.now().UnixMilli() {
		return fail("VALIDATION_ERROR", "提醒时间已经过去，或缺少截止时间")
	}
	// A rule can be cleared and re-added after delivery. Never overwrite
	// the original inbox entry or let its state suppress the next alert.
	var generation int
	err = tx.QueryRow(`SELECT coalesce(max(generation),0)+1 FROM notification_jobs WHERE source_type='task' AND source_id IN
	(SELECT id FROM tasks WHERE logical_id=? OR id=?)`, key, t.ID).Scan(&generation)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO reminder_rules(logical_id,task_id,kind,fire_at,offset_minutes,allow_quiet,generation,clock)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(logical_id) DO UPDATE SET task_id=excluded.task_id,kind=excluded.kind,fire_at=excluded.fire_at,offset_minutes=excluded.offset_minutes,allow_quiet=excluded.allow_quiet,generation=max(reminder_rules.generation+1,excluded.generation),clock=excluded.clock`, key, t.ID, r.Kind, at, r.Minutes, r.AllowQuiet, generation, r.Clock)
	if err != nil || r.Kind != "daily" {
		return err
	}
	// Materialised exceptions are skipped when the scheduler generates
	// future days. Refresh them now so the preview matches delivery.
	rows, err := tx.Query("SELECT "+columns+" FROM tasks WHERE parent_id IS NULL AND status='pending' AND id<>? AND planned_date>=? AND id IN (SELECT root_id FROM tasks WHERE logical_id=?)", t.RootID, today(e.localNow()), key)
	if err != nil {
		return err
	}
	roots, err := readTasks(rows)
	if err != nil {
		return err
	}
	for _, root := range roots {
		if err = syncReminder(tx, root, e.now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}
func syncReminder(tx *sql.Tx, root Task, now int64) error {
	var custom bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM reminder_rules)").Scan(&custom); err != nil {
		return err
	}
	if !custom {
		return syncLegacyReminder(tx, root, now)
	}
	rows, err := tx.Query("SELECT "+columns+" FROM tasks WHERE root_id=? AND (id=? OR logical_id IN (SELECT logical_id FROM reminder_rules))", root.ID, root.ID)
	if err != nil {
		return err
	}
	tasks, err := readTasks(rows)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		tasks = []Task{root}
	}
	rules, err := reminderRules(tx, tasks)
	if err != nil {
		return err
	}
	var zone string
	loc := time.Local
	if len(rules) > 0 && tx.QueryRow("SELECT value FROM app_meta WHERE key='timezone'").Scan(&zone) == nil {
		if z, er := time.LoadLocation(zone); er == nil {
			loc = z
		}
	}
	for _, t := range tasks {
		rule, ok := rules[reminderKey(t)]
		if !ok {
			if t.ID == root.ID {
				if err = syncLegacyReminder(tx, t, now); err != nil {
					return err
				}
			}
			continue
		}
		if rule.Kind != "daily" && t.ID != rule.TaskID {
			continue
		}
		at, er := rule.resolve(t, val(root.Date), loc)
		if er != nil {
			return er
		}
		if rule.Kind == "daily" && t.ID == rule.TaskID && at == 0 && rule.FireAt > 0 && root.SeriesID == nil {
			at = rule.FireAt
		}
		if t.Status != "pending" || root.Status != "pending" || t.FollowParent {
			at = 0
		}
		if _, err = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id=? AND state IN ('pending','quiet') AND (generation<>? OR ?=0 OR (fire_at<>? AND cycle_key NOT LIKE 'snooze:%'))", t.ID, rule.Generation, at, at); err != nil {
			return err
		}
		if at == 0 {
			continue
		}
		key := "rule:" + rule.Kind
		_, err = tx.Exec(`INSERT INTO notification_jobs(id,source_type,source_id,generation,cycle_key,fire_at,state,title)
   VALUES(?,'task',?,?,?,?,?,?) ON CONFLICT(source_type,source_id,generation,cycle_key) DO UPDATE SET
   title=excluded.title, fire_at=excluded.fire_at, state=CASE WHEN notification_jobs.state='cancelled' AND excluded.fire_at>? THEN 'pending' ELSE notification_jobs.state END`,
			ID(), t.ID, rule.Generation, key, at, "pending", t.Title, now)
		if err != nil {
			return err
		}
	}
	return nil
}
func (e *Engine) NoticeAction(id, action string, at int64) error {
	e.mu.Lock()
	var n Notice
	var generation int
	err := e.db.QueryRow("SELECT id,source_type,source_id,generation,fire_at,title FROM notification_jobs WHERE id=? AND state IN ('submitted','missed','failed','expired','uncertain','quiet')", id).Scan(&n.ID, &n.SourceType, &n.SourceID, &generation, &n.FireAt, &n.Title)
	if err != nil {
		e.mu.Unlock()
		return fail("NOT_FOUND", "这条提醒已处理或已失效")
	}
	if action == "complete" {
		e.mu.Unlock()
		if n.SourceType != "task" {
			return fail("VALIDATION_ERROR", "仅任务支持完成操作")
		}
		if err = e.CompleteTimeTask(n.SourceID); err != nil {
			return err
		}
		e.mu.Lock()
		action = "dismiss"
	}
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if action == "snooze" {
		if at <= e.now().UnixMilli() {
			return fail("VALIDATION_ERROR", "请选择未来的提醒时间")
		}
		if n.SourceType == "task" {
			if er := tx.QueryRow(`SELECT t.title FROM tasks t JOIN tasks r ON r.id=t.root_id WHERE t.id=? AND t.status='pending' AND r.status='pending'`, n.SourceID).Scan(&n.Title); er != nil {
				return fail("NOT_FOUND", "任务已完成或删除")
			}
		} else if n.SourceType == "countdown" {
			if er := tx.QueryRow("SELECT generation FROM countdowns WHERE id=? AND enabled=1", n.SourceID).Scan(&generation); er != nil {
				return fail("NOT_FOUND", "倒计时已静音或删除")
			}
		} else if n.SourceType != "focus" {
			return fail("NOT_SUPPORTED", "当前提醒不支持延后")
		}
		if _, err = tx.Exec("INSERT INTO notification_jobs(id,source_type,source_id,generation,cycle_key,fire_at,state,title) VALUES(?,?,?,?,?,?,'pending',?)", ID(), n.SourceType, n.SourceID, generation, "snooze:"+id, at, n.Title); err != nil {
			return err
		}
	} else if action != "dismiss" {
		return fail("VALIDATION_ERROR", "无效提醒操作")
	}
	if _, err = tx.Exec("UPDATE notification_jobs SET state='dismissed' WHERE id=?", id); err != nil {
		return err
	}
	return e.timeCommit(tx)
}
func (e *Engine) CompleteTimeTask(id string) error {
	root, err := e.FindTask(id)
	if err != nil {
		return err
	}
	if root.Status != "pending" {
		return fail("NOT_FOUND", "任务已完成或已删除")
	}
	_, err = e.Complete(Command{ID: id, RootID: root.ID, CommandID: ID(), ExpectedVersion: fmt.Sprint(root.Version), Completed: true})
	return err
}
func (e *Engine) NoticeTimeline() ([]Notice, error) {
	now := e.localNow()
	end := now.AddDate(0, 0, 7)
	snapshot, err := e.Query(Query{View: "month", Date: today(now), End: today(end), Limit: 10000})
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT id,source_type,source_id,state,fire_at,title FROM notification_jobs WHERE state='pending' AND fire_at BETWEEN ? AND ? ORDER BY fire_at", now.UnixMilli(), end.UnixMilli())
	if err != nil {
		return nil, err
	}
	out := []Notice{}
	seen := map[string]bool{}
	for rows.Next() {
		var n Notice
		if err = rows.Scan(&n.ID, &n.SourceType, &n.SourceID, &n.State, &n.FireAt, &n.Title); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, n)
		seen[fmt.Sprint(n.SourceID, "/", n.FireAt)] = true
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	add := func(n Notice) {
		if n.FireAt >= now.UnixMilli() && n.FireAt <= end.UnixMilli() && !seen[fmt.Sprint(n.SourceID, "/", n.FireAt)] {
			n.ID = fmt.Sprint("preview:", n.SourceID, "/", n.FireAt)
			n.State = "upcoming"
			out = append(out, n)
		}
	}
	for _, t := range snapshot.Tasks {
		if t.Status != "pending" {
			continue
		}
		at := val(t.RemindAt)
		if r := t.Alarm; r != nil {
			if r.Kind != "daily" || r.TaskID == t.ID {
				continue
			}
			at = r.FireAt
		}
		if _, _, key := parseOccurrence(t.ID); key != "" {
			add(Notice{SourceID: t.ID, SourceType: "task", Title: t.Title, FireAt: at})
		}
	}
	cs, err := countdowns(e.db)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if !c.Enabled || c.Archived {
			continue
		}
		dates, er := c.occurrences(c.Target, 9+c.Offset/86400)
		if er != nil {
			return nil, er
		}
		for _, d := range dates {
			add(Notice{SourceID: c.ID, SourceType: "countdown", Title: c.Name, FireAt: d.Fire})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FireAt < out[j].FireAt })
	return out, nil
}

func (e *Engine) NoticeInfo(id string) (*Notice, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var n Notice
	err := e.db.QueryRow("SELECT id,source_type,source_id,state,fire_at,title FROM notification_jobs WHERE id=? AND state='submitted'", id).Scan(&n.ID, &n.SourceType, &n.SourceID, &n.State, &n.FireAt, &n.Title)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &n, err
}
