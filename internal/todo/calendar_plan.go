package todo

import (
	"changeme/internal/localcalendar"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Optional calendar changes are committed together with the task and its
// optimistic version check. Day-specific execution slots never change the plan.
type CalendarChange struct {
	Kind      string              `json:"kind"`
	Day       string              `json:"day"`
	Event     string              `json:"event"`
	Previous  int64               `json:"previous,omitempty"`
	Anchor    string              `json:"anchor"`
	Milestone *string             `json:"milestone"`
	Block     *ClockSlot          `json:"block"`
	Repairs   map[string]TaskSpan `json:"repairs"`
}
type CalendarBlock struct {
	ID  string `json:"id"`
	Day string `json:"day"`
	ClockSlot
}
type MeetingChange struct {
	ID        string `json:"id"`
	TaskID    string `json:"taskId"`
	Title     string `json:"title"`
	Old       int64  `json:"old"`
	New       *int64 `json:"new"`
	Cancelled bool   `json:"cancelled"`
}
type CalendarExtras struct {
	Blocks     []CalendarBlock   `json:"blocks"`
	Milestones map[string]string `json:"milestones"`
	Changes    []MeetingChange   `json:"changes"`
	Baselines  map[string]int64  `json:"baselines,omitempty"`
}

func (e *Engine) CalendarExtras(from, to string) (CalendarExtras, error) {
	out := CalendarExtras{Blocks: []CalendarBlock{}, Milestones: map[string]string{}, Changes: []MeetingChange{}}
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT logical_id,day,start_minute,end_minute FROM calendar_blocks WHERE day BETWEEN ? AND ?", from, to)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var b CalendarBlock
		if err = rows.Scan(&b.ID, &b.Day, &b.Start, &b.End); err != nil {
			return out, err
		}
		out.Blocks = append(out.Blocks, b)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = e.db.Query("SELECT logical_id,day FROM calendar_milestones")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, day string
		if err = rows.Scan(&id, &day); err != nil {
			return out, err
		}
		out.Milestones[id] = day
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	// Use the first recorded deadline so a manual extension is still visible
	// after another reschedule or after the task was completed.
	out.Baselines = map[string]int64{}
	rows, err = e.db.Query(`SELECT logical_id,previous_end FROM task_plan_history WHERE id IN (
 SELECT min(id) FROM task_plan_history WHERE action IN ('manual','auto') AND previous_end IS NOT NULL GROUP BY logical_id)`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var baseline int64
		if err = rows.Scan(&id, &baseline); err != nil {
			return out, err
		}
		out.Baselines[id] = baseline
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = e.db.Query(`SELECT l.logical_id,t.id,t.title,
 CASE WHEN anchor='before' THEN event_start ELSE event_end END,
 CASE WHEN anchor='before' THEN new_start ELSE new_end END,cancelled
 FROM calendar_links l JOIN tasks t ON t.id=(SELECT id FROM tasks WHERE logical_id=l.logical_id AND status='pending' ORDER BY planned_date DESC LIMIT 1)
 WHERE cancelled=1 OR new_start<>event_start OR new_end<>event_end ORDER BY event_start`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var c MeetingChange
		if err = rows.Scan(&c.ID, &c.TaskID, &c.Title, &c.Old, &c.New, &c.Cancelled); err != nil {
			return out, err
		}
		out.Changes = append(out.Changes, c)
	}
	return out, rows.Err()
}

// A single occurrence reserves its previous slot. Never collapse two
// occurrences into one, even when the destination only exists in a projection.
func (e *Engine) calendarMutationTx(tx *sql.Tx, c Command, op string, old, current map[string]Task) error {
	if err := e.trackPlanEdit(tx, op, old, current); err != nil {
		return err
	}
	ch := c.Calendar
	if ch == nil {
		return nil
	}
	t, ok := current[c.ID]
	if !ok {
		return fail("NOT_FOUND", "任务已被删除")
	}
	key := t.LogicalID
	if key == "" {
		key = t.ID
	}
	if op == "calendar-range" && t.ParentID != nil {
		if err := e.propagateCalendarStep(tx, c, old, current); err != nil {
			return err
		}
	}
	if ch.Kind == "day" && op == "calendar-day" {
		if t.SeriesID == nil || t.Date == nil {
			return fail("VALIDATION_ERROR", "请先为任务排期")
		}
		var conflict bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM tasks WHERE series_id=? AND parent_id IS NULL AND id<>? AND (planned_date=? OR occurrence_date=?))`, t.SeriesID, t.ID, t.Date, t.Date).Scan(&conflict); err != nil {
			return err
		}
		if conflict || activeOnDay(old[t.ID], *t.Date, e.location()) && *t.Date != val(old[t.ID].OccurrenceDate) {
			return fail("CONFLICT", "目标日期已有此任务，请另选日期或整体平移")
		}
		if _, err := tx.Exec("UPDATE calendar_blocks SET day=? WHERE logical_id=? AND day=?", t.Date, key, old[t.ID].Date); err != nil {
			return err
		}
	}
	if ch.Kind == "link" && op == "create" {
		var raw string
		var ev localcalendar.Event
		if err := tx.QueryRow("SELECT event_json FROM local_calendar_events WHERE id=?", ch.Event).Scan(&raw); err != nil {
			return fail("CONFLICT", "会议已变化，请刷新后重试")
		}
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			return err
		}
		if ev.StableID == "" {
			ev.StableID = ev.ID
		}
		_, err := tx.Exec("INSERT INTO calendar_links(logical_id,calendar_id,event_key,event_start,event_end,anchor) VALUES(?,?,?,?,?,?)", key, ev.CalendarID, ev.StableID, ev.Start, ev.End, ch.Anchor)
		return err
	}
	if ch.Kind == "accept" || ch.Kind == "ignore" {
		var cancelled bool
		var expected *int64
		var previous int64
		if err := tx.QueryRow(`SELECT cancelled,
 CASE WHEN anchor='before' THEN new_start ELSE new_end END,
 CASE WHEN anchor='before' THEN event_start ELSE event_end END
 FROM calendar_links WHERE logical_id=?`, key).Scan(&cancelled, &expected, &previous); err != nil {
			return err
		}
		if cancelled && ch.Kind == "ignore" && (ch.Event == "null" || ch.Event == "") {
			_, err := tx.Exec("DELETE FROM calendar_links WHERE logical_id=?", key)
			return err
		}
		if cancelled || expected == nil || ch.Event != fmt.Sprint(*expected) || (ch.Previous != 0 && previous != ch.Previous) {
			return fail("CONFLICT", "会议已再次改期，请刷新后重试")
		}
		_, err := tx.Exec("UPDATE calendar_links SET event_start=new_start,event_end=new_end WHERE logical_id=?", key)
		return err
	}
	if ch.Milestone != nil {
		if *ch.Milestone == "" {
			if _, err := tx.Exec("DELETE FROM calendar_milestones WHERE logical_id=?", key); err != nil {
				return err
			}
		} else {
			if err := validateDate(ch.Milestone); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO calendar_milestones VALUES(?,?)", key, *ch.Milestone); err != nil {
				return err
			}
		}
	}
	if ch.Kind == "block" {
		if err := validateDate(&ch.Day); err != nil {
			return err
		}
		if ch.Day != val(current[c.RootID].Date) || t.Status != "pending" {
			return fail("VALIDATION_ERROR", "任务不在选中的日期内")
		}
		if ch.Block == nil {
			_, err := tx.Exec("DELETE FROM calendar_blocks WHERE logical_id=? AND day=?", key, ch.Day)
			return err
		}
		if ch.Block.Start < 0 || ch.Block.End > 1440 || ch.Block.End <= ch.Block.Start {
			return fail("VALIDATION_ERROR", "执行时段不正确")
		}
		_, err := tx.Exec("INSERT OR REPLACE INTO calendar_blocks VALUES(?,?,?,?)", key, ch.Day, ch.Block.Start, ch.Block.End)
		return err
	}
	return nil
}

func (e *Engine) CalendarEdit(c Command) ([]Task, error) {
	ch := c.Calendar
	if ch == nil || c.RepeatRule != nil || c.StopPeriod {
		return nil, fail("VALIDATION_ERROR", "排期请求无效")
	}
	if ch.Kind == "link" && c.ParentID == nil {
		return e.Create(c)
	}
	op := "calendar-" + ch.Kind
	return e.mutate(c, op, nil)
}

// Editing a whole plan from a projected day should edit its original root,
// not leave an independently edited starter tree at the previous date.
func (e *Engine) resolveCalendarAnchor(tx *sql.Tx, c *Command) error {
	if c.ID != c.RootID || c.Span == nil {
		return nil
	}
	selected, err := treeTx(tx, c.RootID)
	if err != nil {
		return err
	}
	source, ok := selected[c.ID]
	if !ok || source.Date == nil || source.RuleID == nil {
		return nil
	}
	first := today(time.UnixMilli(source.StartAt).In(e.location()))
	if first < today(e.localNow()) || first == *source.Date {
		return nil
	}
	if source.Exception || source.Status != "pending" || fmt.Sprint(source.Version) != c.ExpectedVersion {
		return fail("CONFLICT", "此日期已有单独修改，请从计划首日整体调整")
	}
	var anchorID string
	err = tx.QueryRow("SELECT id FROM tasks WHERE rule_id=? AND parent_id IS NULL AND planned_date=? AND status='pending'", source.RuleID, first).Scan(&anchorID)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	anchor, err := treeTx(tx, anchorID)
	if err != nil {
		return err
	}
	root := anchor[anchorID]
	if root.Version != source.Version || root.StartAt != source.StartAt || val(root.EndAt) != val(source.EndAt) {
		return fail("CONFLICT", "计划首日已变化，请从首日重新调整")
	}
	if len(c.Calendar.Repairs) > 0 {
		repairs := map[string]TaskSpan{}
		for id, span := range c.Calendar.Repairs {
			old, ok := selected[id]
			if !ok {
				return fail("CONFLICT", "子任务已变化，请先刷新")
			}
			for _, n := range anchor {
				if n.LogicalID == old.LogicalID {
					repairs[n.ID] = span
				}
			}
		}
		if len(repairs) != len(c.Calendar.Repairs) {
			return fail("CONFLICT", "首日子任务不同，请先核对")
		}
		change := *c.Calendar
		change.Repairs = repairs
		c.Calendar = &change
	}
	c.ID = anchorID
	c.RootID = anchorID
	if c.Date != nil {
		c.Date = ptr(today(time.UnixMilli(c.Span.Start).In(e.location())))
	}
	return nil
}

func (e *Engine) applyCalendarEdit(c Command, m map[string]Task, now int64) error {
	ch := c.Calendar
	t, ok := m[c.ID]
	if !ok {
		return fail("NOT_FOUND", "任务已删除")
	}
	if t.Status != "pending" && ch.Kind != "milestone" {
		return fail("VALIDATION_ERROR", "已完成任务不可移动")
	}
	switch ch.Kind {
	case "day":
		if t.ParentID != nil || c.Date == nil || c.Span != nil || t.Date == nil {
			return fail("VALIDATION_ERROR", "请选择根任务的目标日期")
		}
		if err := validateDate(c.Date); err != nil {
			return err
		}
		t.Date = c.Date
		t.Exception = true
		if err := e.calendarShiftReminder(&t, *c.Date, now); err != nil {
			return err
		}
	case "block", "ignore", "milestone":
		if c.Span != nil {
			return fail("VALIDATION_ERROR", "此操作不能调整任务范围")
		}
	case "range", "accept":
		if c.Span == nil {
			return fail("VALIDATION_ERROR", "请设置任务范围")
		}
		// Update only the built-in timestamp on an accepted reschedule.
		// Both timestamps are checked against the link before committing.
		if ch.Kind == "accept" && ch.Previous != 0 && (strings.HasPrefix(t.Title, "准备 · ") || strings.HasPrefix(t.Title, "跟进 · ")) {
			if next, err := strconv.ParseInt(ch.Event, 10, 64); err == nil {
				for _, layout := range []string{" 2006-01-02 15:04", " 2006-01-02"} {
					previous := ch.Previous
					if layout == " 2006-01-02" && strings.HasPrefix(t.Title, "跟进 · ") {
						// An all-day event ends at the following local midnight.
						previous--
						next--
					}
					suffix := time.UnixMilli(previous).In(e.location()).Format(layout)
					if strings.HasSuffix(t.Title, suffix) {
						t.Title = strings.TrimSuffix(t.Title, suffix) + time.UnixMilli(next).In(e.location()).Format(layout)
						break
					}
				}
			}
		}
		if c.Date != nil && t.ParentID == nil && val(c.Date) != val(t.Date) {
			if err := validateDate(c.Date); err != nil {
				return err
			}
			t.Date = c.Date
			if err := e.calendarShiftReminder(&t, *c.Date, now); err != nil {
				return err
			}
		}
		t.StartAt = c.Span.Start
		t.EndAt = c.Span.End
		t.PlannedEnd = t.EndAt
		t.ExtendedUntil = nil
		t.FollowParent = false
		m[c.ID] = t
		affected := descendants(m, t.ID)
		for id, r := range ch.Repairs {
			child, ok := m[id]
			if !ok || !affected[id] || id == t.ID || child.Status != "pending" || child.FollowParent {
				return fail("CONFLICT", "子任务已变化，请重新核对")
			}
			child.StartAt = r.Start
			child.EndAt = r.End
			child.PlannedEnd = r.End
			child.ExtendedUntil = nil
			m[id] = child
		}
		e.inheritPlans(m)
		for id, v := range m {
			if (id != t.ID && !affected[id]) || v.ParentID == nil || v.Status != "pending" || v.FollowParent {
				continue
			}
			p := m[*v.ParentID]
			if today(time.UnixMilli(v.StartAt).In(e.location())) < today(time.UnixMilli(p.StartAt).In(e.location())) || p.EndAt != nil && (v.EndAt == nil || today(time.UnixMilli(*v.EndAt).In(e.location())) > today(time.UnixMilli(*p.EndAt).In(e.location()))) {
				return fail("VALIDATION_ERROR", "子任务「"+v.Title+"」超出父任务范围，请先调整")
			}
		}
		markException(m, c.RootID)
		t = m[c.ID]
	default:
		return fail("VALIDATION_ERROR", "未知排期操作")
	}
	m[c.ID] = t
	return nil
}
func (e *Engine) calendarShiftReminder(t *Task, day string, now int64) error {
	if t.RemindAt == nil {
		return nil
	}
	at, err := wallTime(day, val(t.ReminderTime), e.location())
	if err != nil || at.UnixMilli() <= now {
		return fail("VALIDATION_ERROR", "移动后的提醒已过期，请先调整")
	}
	t.RemindAt = ptr(at.UnixMilli())
	t.ReminderGeneration++
	return nil
}

func (e *Engine) CalendarCreateDays(command, title string, days []string) ([]Task, error) {
	title = strings.TrimSpace(title)
	if len(days) == 0 || len(days) > 366 || command == "" {
		return nil, fail("VALIDATION_ERROR", "请选择 1 至 366 天")
	}
	for i, day := range days {
		if err := validateDate(&day); err != nil {
			return nil, err
		}
		if i > 0 && days[i-1] >= day {
			return nil, fail("VALIDATION_ERROR", "日期未排序或重复")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	data, _ := json.Marshal([]any{"create-days", title, days})
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	var prev, stored string
	err = tx.QueryRow("SELECT request_hash,result_json FROM command_receipts WHERE command_id=?", command).Scan(&prev, &stored)
	var out []Task
	if err == nil {
		if prev != hash {
			return nil, fail("CONFLICT", "此请求已用于不同内容")
		}
		err = json.Unmarshal([]byte(stored), &out)
		return out, err
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	now := e.now().UnixMilli()
	for i, day := range days {
		d, err := time.ParseInLocation(time.DateOnly, day, e.location())
		if err != nil {
			return nil, err
		}
		id := ID()
		t := Task{ID: id, RootID: id, LogicalID: id, Title: title, Date: ptr(day), Color: ptr("none"), Status: "pending", Postpone: ptr("off"), Description: ptr(""), StartAt: d.UnixMilli(), EndAt: ptr(d.AddDate(0, 0, 1).UnixMilli() - 1), CreatedAt: now, UpdatedAt: now, Version: 1, Order: int(now) + i}
		t.PlannedEnd = t.EndAt
		tree := map[string]Task{id: t}
		if err = validateTree(tree); err != nil {
			return nil, err
		}
		if err = e.repeatTx(tx, RepeatRequest{Command: Command{ID: id, RootID: id}, Rule: Rule{Frequency: "daily", Interval: 1, Until: ptr(day)}}, tree); err != nil {
			return nil, err
		}
		out = append(out, tree[id])
	}
	if err = revisionTx(tx); err != nil {
		return nil, err
	}
	encoded, _ := json.Marshal(out)
	if _, err = tx.Exec("INSERT INTO command_receipts VALUES(?,?,?,?)", command, hash, string(encoded), now); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return out, err
}

// Gantt renders one tree per logical plan, never one tree per projected day.
// Rank root IDs before reading descriptions or their descendants.
func (e *Engine) GanttTasks() ([]Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := today(e.localNow())
	rows, err := e.db.Query(`WITH roots AS (
 SELECT t.id,row_number() OVER(PARTITION BY t.logical_id ORDER BY
  CASE WHEN t.status='completed' THEN 0 ELSE 1 END,
  abs(julianday(t.planned_date)-julianday(?)),t.planned_date DESC,t.id) AS rn
 FROM tasks t LEFT JOIN repeat_series s ON t.series_id=s.id
 WHERE t.parent_id IS NULL AND t.status<>'skipped' AND t.planned_date IS NOT NULL
 AND (s.stopped_from IS NULL OR s.stopped_from>? OR t.status='completed' OR (t.is_exception=1 AND t.planned_date>s.stopped_from)))
 SELECT `+columns+` FROM tasks WHERE root_id IN (SELECT id FROM roots WHERE rn=1) AND status<>'skipped' ORDER BY sort_order,id`, now, now)
	if err != nil {
		return nil, err
	}
	tasks, err := readTasks(rows)
	if err != nil {
		return nil, err
	}
	byRoot := map[string]map[string]Task{}
	keys := []string{}
	for _, t := range tasks {
		if byRoot[t.RootID] == nil {
			byRoot[t.RootID] = map[string]Task{}
			keys = append(keys, t.RootID)
		}
		byRoot[t.RootID][t.ID] = t
	}
	out := make([]Task, 0, len(tasks))
	for _, key := range keys {
		out = append(out, sortedTree(byRoot[key])...)
	}
	return out, nil
}

// Editing a projected day must change only the requested schedule fields.
// Copying an entire future occurrence back would also copy its exceptions,
// e.g. a completed checklist item, into unrelated earlier days.
func (e *Engine) propagateCalendarStep(tx *sql.Tx, c Command, old, current map[string]Task) error {
	root := current[c.RootID]
	if root.RuleID == nil || root.Date == nil || root.Status != "pending" {
		return nil
	}
	changes := map[string]Task{}
	originals := map[string]Task{}
	for id, v := range current {
		if v.ParentID == nil || v.Status != "pending" {
			continue
		}
		before := old[id]
		if v.StartAt == before.StartAt && val(v.EndAt) == val(before.EndAt) && v.FollowParent == before.FollowParent {
			continue
		}
		changes[v.LogicalID] = v
		originals[v.LogicalID] = before
	}
	if len(changes) == 0 {
		return nil
	}
	apply := func(t *Task) (bool, error) {
		v, ok := changes[t.LogicalID]
		if !ok || t.Status != "pending" || (v.StartAt == t.StartAt && val(v.EndAt) == val(t.EndAt) && v.FollowParent == t.FollowParent) {
			return false, nil
		}
		before := originals[t.LogicalID]
		if before.StartAt != t.StartAt || val(before.EndAt) != val(t.EndAt) || before.FollowParent != t.FollowParent {
			return false, fail("CONFLICT", "子任务已有独立改期，请先核对日期")
		}
		t.StartAt = v.StartAt
		t.EndAt = v.EndAt
		t.PlannedEnd = v.PlannedEnd
		t.ExtendedUntil = v.ExtendedUntil
		t.FollowParent = v.FollowParent
		t.UpdatedAt = v.UpdatedAt
		t.Version++
		return true, nil
	}
	rule, err := ruleScan(tx.QueryRow("SELECT "+ruleColumns+" FROM repeat_rules WHERE id=?", *root.RuleID))
	if err != nil {
		return err
	}
	modified := false
	for i := range rule.Template {
		changed, err := apply(&rule.Template[i])
		if err != nil {
			return err
		}
		modified = modified || changed
	}
	if modified {
		for i := range rule.Template {
			if rule.Template[i].ParentID == nil {
				rule.Template[i].Version++
			}
		}
		if err = putRule(tx, rule); err != nil {
			return err
		}
	}
	// Past days retain their history. Future copies materialised for a reminder
	// or an execution slot keep those properties and every unrelated edit.
	rows, err := tx.Query("SELECT id FROM tasks WHERE rule_id=? AND parent_id IS NULL AND status='pending' AND planned_date>=? AND id<>?", *root.RuleID, today(e.localNow()), root.ID)
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		m, err := treeTx(tx, id)
		if err != nil {
			return err
		}
		updated := false
		for _, n := range m {
			changed, err := apply(&n)
			if err != nil {
				return err
			}
			if changed {
				updated = true
				if err = putTask(tx, n); err != nil {
					return err
				}
			}
		}
		if updated {
			if _, err = tx.Exec("UPDATE tasks SET version=version+1 WHERE id=?", id); err != nil {
				return err
			}
		}
	}
	return nil
}
