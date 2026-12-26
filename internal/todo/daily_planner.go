package todo

import (
	"database/sql"
	"fmt"
	"time"
)

type PlanChange struct {
	Kind string `json:"kind"`
	Old  *int64 `json:"old"`
	End  *int64 `json:"end"`
	When int64  `json:"when"`
}
type DailyPlan struct {
	Priority  []string        `json:"priority"`
	Overrides map[string]bool `json:"overrides"`
	Next      string          `json:"next"`
	Due       []DueStep       `json:"due"`
}
type DueStep struct {
	Task        Task   `json:"task"`
	Parent      string `json:"parent"`
	RootVersion string `json:"rootVersion"`
	Until       *int64 `json:"until"`
}

func (e *Engine) PlanHistory(id string) ([]PlanChange, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []PlanChange{}
	rows, err := e.db.Query("SELECT action,previous_end,current_end,changed_at FROM task_plan_history WHERE logical_id=? ORDER BY id DESC", id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r PlanChange
		if err = rows.Scan(&r.Kind, &r.Old, &r.End, &r.When); err != nil {
			return out, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func recordPlanChange(tx *sql.Tx, id, action string, old, end *int64, when int64) error {
	_, err := tx.Exec("INSERT INTO task_plan_history(logical_id,action,previous_end,current_end,changed_at) VALUES(?,?,?,?,?)", id, action, old, end, when)
	return err
}
func (e *Engine) trackPlanEdit(tx *sql.Tx, op string, old, current map[string]Task) error {
	for id, after := range current {
		before, ok := old[id]
		if !ok || after.FollowParent || before.Status != after.Status {
			continue
		}
		if before.StartAt == after.StartAt && val(before.PlannedEnd) == val(after.PlannedEnd) && val(before.Date) == val(after.Date) && before.FollowParent == after.FollowParent {
			continue
		}
		kind := "manual"
		previous, next := effectiveEnd(before), effectiveEnd(after)
		if op == "calendar-day" && before.Date != nil && after.Date != nil {
			a, _ := time.ParseInLocation(time.DateOnly, *before.Date, e.location())
			b, _ := time.ParseInLocation(time.DateOnly, *after.Date, e.location())
			kind = "day"
			previous = ptr(a.UnixMilli())
			next = ptr(b.UnixMilli())
		}
		if err := recordPlanChange(tx, after.LogicalID, kind, previous, next, e.now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// A skipped occurrence remains as a reservation, so neither the next timer
// tick nor a fresh installation recreates the skipped day.
func (e *Engine) SkipDay(c Command) error {
	if c.ID != c.RootID || c.Span != nil || c.RepeatRule != nil || c.Calendar != nil || c.StopPeriod {
		return fail("VALIDATION_ERROR", "请选择单个计划日")
	}
	_, err := e.mutate(c, "skip-day", func(m map[string]Task, now int64) error {
		t := m[c.ID]
		if t.SeriesID == nil || t.Date == nil || t.Status != "pending" || t.EndAt != nil && today(time.UnixMilli(*t.EndAt).In(e.location())) <= *t.Date {
			return fail("VALIDATION_ERROR", "仅可跳过还有后续日期的待办")
		}
		t.Status = "skipped"
		t.Exception = true
		t.RemindAt = nil
		t.ReminderGeneration++
		m[t.ID] = t
		return nil
	})
	return err
}
func (e *Engine) DayPriority(day string, ids []string) error {
	if err := validateDate(&day); err != nil {
		return err
	}
	if len(ids) > 3 {
		return fail("VALIDATION_ERROR", "每天最多三件要事")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM task_day_priorities WHERE day=?", day); err != nil {
		return err
	}
	for i, id := range ids {
		if err = e.materializeTx(tx, id); err != nil {
			return err
		}
		var key string
		err = tx.QueryRow("SELECT logical_id FROM tasks WHERE id=? AND parent_id IS NULL AND status!='skipped' AND planned_date=?", id, day).Scan(&key)
		if err != nil {
			return fail("CONFLICT", "任务已变化，请刷新日计划")
		}
		if _, err = tx.Exec("INSERT INTO task_day_priorities VALUES(?,?,?)", day, key, i); err != nil {
			return err
		}
	}
	if err = revisionTx(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return err
}

type workCalendar struct {
	overrides map[string]bool
	days      map[string]bool
}

func readWorkCalendar(tx *sql.Tx) (workCalendar, error) {
	out := workCalendar{overrides: map[string]bool{}, days: map[string]bool{}}
	rows, err := tx.Query("SELECT date,kind='workday',0 FROM holiday_days UNION ALL SELECT day,working,1 FROM calendar_workdays")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		var work, custom bool
		if err = rows.Scan(&d, &work, &custom); err != nil {
			return out, err
		}
		if custom {
			out.overrides[d] = work
		}
		out.days[d] = work
	}
	return out, rows.Err()
}
func (c workCalendar) working(t time.Time) bool {
	if b, ok := c.days[today(t)]; ok {
		return b
	}
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}
func (c workCalendar) next(t time.Time) (time.Time, error) {
	for n := 0; n <= 366; n++ {
		if c.working(t) {
			return t, nil
		}
		t = t.AddDate(0, 0, 1)
	}
	return t, fail("VALIDATION_ERROR", "一年内未找到工作日，请检查调休设置")
}
func (e *Engine) WorkdayOverride(day string, kind string) error {
	if err := validateDate(&day); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch kind {
	case "workday", "rest":
		_, err = tx.Exec("INSERT OR REPLACE INTO calendar_workdays VALUES(?,?)", day, kind == "workday")
	case "default":
		_, err = tx.Exec("DELETE FROM calendar_workdays WHERE day=?", day)
	default:
		return fail("VALIDATION_ERROR", "无效工作日选项")
	}
	if err != nil {
		return err
	}
	if day >= today(e.localNow()) {
		calendar, er := readWorkCalendar(tx)
		if er != nil {
			return er
		}
		d, _ := time.Parse(time.DateOnly, day)
		if calendar.working(d) {
			if _, err = tx.Exec("DELETE FROM tasks WHERE status='skipped' AND id IN (SELECT task_id FROM calendar_rest_skips WHERE day=?)", day); err != nil {
				return err
			}
		}
	}
	if err = revisionTx(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		e.lastDay = ""
		e.signal()
	}
	return err
}
func (e *Engine) DailyPlan(day string) (DailyPlan, error) {
	result := DailyPlan{Priority: []string{}, Due: []DueStep{}}
	if err := validateDate(&day); err != nil {
		return result, err
	}
	d, _ := time.ParseInLocation(time.DateOnly, day, e.location())
	e.mu.Lock()
	defer e.mu.Unlock()
	// Future days can exist only as projections. Read them before opening the
	// transaction, since the engine owns a single SQLite connection.
	var projected []Task
	if e.periodModel && day >= today(e.localNow()) {
		var err error
		projected, _, err = e.projectRange(day, day, 10000)
		if err != nil {
			return result, err
		}
	}
	tx, err := e.db.Begin()
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	calendar, err := readWorkCalendar(tx)
	if err != nil {
		return result, err
	}
	result.Overrides = calendar.overrides
	next, err := calendar.next(d.AddDate(0, 0, 1))
	if err != nil {
		return result, err
	}
	result.Next = today(next)
	rows, err := tx.Query("SELECT logical_id FROM task_day_priorities WHERE day=? ORDER BY position", day)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err = rows.Scan(&k); err != nil {
			return result, err
		}
		result.Priority = append(result.Priority, k)
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	// The normal task projection hides expired steps. Resolve the latest full
	// tree once per plan, never change the historical instance for a past date.
	rows, err = tx.Query(`SELECT `+columns+` FROM tasks WHERE root_id IN (
  SELECT id FROM tasks WHERE parent_id IS NULL AND planned_date=? AND status='pending'
 ) AND status='pending' ORDER BY sort_order,id`, day)
	if err != nil {
		return result, err
	}
	nodes, err := readTasks(rows)
	if err != nil {
		return result, err
	}
	for _, v := range projected {
		if v.Status == "pending" {
			nodes = append(nodes, v)
		}
	}
	index := map[string]Task{}
	for _, n := range nodes {
		index[n.ID] = n
	}
	for _, node := range nodes {
		if node.ParentID == nil || node.FollowParent || node.EndAt == nil || *node.EndAt >= d.AddDate(0, 0, 1).UnixMilli() {
			continue
		}
		p, ok := index[*node.ParentID]
		if !ok || !activeOnDay(p, day, e.location()) {
			continue
		}
		result.Due = append(result.Due, DueStep{Task: node, Parent: p.Title, RootVersion: fmt.Sprint(index[node.RootID].Version), Until: effectiveEnd(p)})
	}
	return result, nil
}

// Reserve non-working dates only in the newly extended range. Explicitly
// scheduled weekends, completed dates, and overrides are never overwritten.
func (e *Engine) reserveRestDays(tx *sql.Tx, calendar workCalendar, r Rule, after, until string) error {
	day, err := time.Parse(time.DateOnly, after)
	if err != nil {
		return err
	}
	for d := day.AddDate(0, 0, 1); today(d) < until; d = d.AddDate(0, 0, 1) {
		if calendar.working(d) {
			continue
		}
		dt := today(d)
		var exists bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM tasks WHERE series_id=? AND (occurrence_date=? OR planned_date=?))", r.SeriesID, dt, dt).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		for _, v := range r.Template {
			if v.ParentID != nil {
				continue
			}
			v.ID = occurrenceID(dt, r.ID, v.LogicalID)
			v.RootID = v.ID
			v.Date = ptr(dt)
			v.OccurrenceDate = ptr(dt)
			v.RuleID = ptr(r.ID)
			v.SeriesID = ptr(r.SeriesID)
			v.Status = "skipped"
			v.Exception = true
			v.RemindAt = nil
			v.CompletedAt = nil
			if err = putTask(tx, v); err != nil {
				return err
			}
			if _, err = tx.Exec("INSERT INTO calendar_rest_skips VALUES(?,?)", v.ID, dt); err != nil {
				return err
			}
			break
		}
	}
	return nil
}
