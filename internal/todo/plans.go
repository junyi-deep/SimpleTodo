package todo

import (
	"database/sql"
	"time"
)

// EndAt is the visible end for existing clients. Keep the original plan
// separate so completion, reopening and automatic extensions are reversible.
func initPlan(t *Task) {
	if t.LogicalID != "" {
		return
	}
	t.LogicalID = t.ID
	if t.SeriesID != nil {
		t.LogicalID = *t.SeriesID
	}
	t.PlannedEnd = t.EndAt
}
func effectiveEnd(t Task) *int64 {
	if t.ExtendedUntil != nil && t.PlannedEnd != nil && *t.ExtendedUntil > *t.PlannedEnd {
		return t.ExtendedUntil
	}
	return t.PlannedEnd
}
func (e *Engine) inheritPlans(m map[string]Task) {
	if !e.periodModel {
		return
	}
	// Parents must be resolved first, including nested inherited ranges.
	for _, t := range sortedTree(m) {
		initPlan(&t)
		if t.ParentID == nil {
			t.FollowParent = false
		}
		if t.FollowParent && t.Status == "pending" {
			p := m[*t.ParentID]
			t.StartAt = p.StartAt
			t.PlannedEnd = p.PlannedEnd
			t.ExtendedUntil = p.ExtendedUntil
			t.EndAt = effectiveEnd(t)
		}
		m[t.ID] = t
	}
}
func (e *Engine) shiftPlan(m map[string]Task, from, to string) error {
	a, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return err
	}
	b, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return err
	}
	days := int(b.Sub(a) / (24 * time.Hour))
	shift := func(ms int64) int64 { return time.UnixMilli(ms).In(e.location()).AddDate(0, 0, days).UnixMilli() }
	for id, n := range m {
		if n.Status != "pending" {
			continue
		}
		n.StartAt = shift(n.StartAt)
		if n.EndAt != nil {
			n.EndAt = ptr(shift(*n.EndAt))
		}
		n.PlannedEnd = n.EndAt
		n.ExtendedUntil = nil
		m[id] = n
	}
	return nil
}

// Only untouched projections can be discarded. Independently edited days,
// including their descendants, must survive a change to a different date.
func discardProjections(tx *sql.Tx, series, after, keep string) error {
	const match = "parent_id IS NULL AND series_id=? AND planned_date>? AND status='pending' AND is_exception=0 AND id<>?"
	if _, err := tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND state='pending' AND source_id IN (SELECT id FROM tasks WHERE "+match+")", series, after, keep); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM tasks WHERE "+match, series, after, keep)
	return err
}

// Update the plan and its dated instance together. Dragging a task must not
// leave its original schedule active, or it will come back on the next tick.
func (e *Engine) applyPlan(tx *sql.Tx, c *Command, op string, old, m map[string]Task) error {
	t, ok := m[c.ID]
	if !ok {
		return nil
	}
	initPlan(&t)
	if op == "create-node" && c.Span == nil {
		t.FollowParent = true
	}
	if op == "move" && t.SeriesID != nil && t.Date != nil && val(old[t.ID].Date) != *t.Date {
		if t.Status != "pending" {
			return fail("VALIDATION_ERROR", "请先重新打开任务再改期")
		}
		// Drag a dated continuation without moving earlier history or
		// shifting the start of the whole range. Keep its original slot
		// reserved so it cannot be generated a second time.
		if val(old[t.ID].Date) != today(time.UnixMilli(t.StartAt).In(e.location())) || t.OccurrenceDate != nil && val(t.OccurrenceDate) != val(old[t.ID].Date) {
			if err := clearMoveTarget(tx, t); err != nil {
				return err
			}
			return nil
		}
		if err := e.shiftPlan(m, val(old[t.ID].Date), *t.Date); err != nil {
			return err
		}
		t = m[t.ID]
		c.Span = &TaskSpan{Start: t.StartAt, End: t.EndAt}
	}
	if s := c.Span; s != nil {
		t.StartAt = s.Start
		t.PlannedEnd = s.End
		t.ExtendedUntil = nil
		t.FollowParent = t.ParentID != nil && s.FollowParent
		t.EndAt = s.End
		if t.Status == "completed" {
			t.EndAt = ptr(max(t.StartAt, val(t.CompletedAt)))
		}
		if t.SeriesID != nil && t.Status == "pending" {
			if !activeOnDay(t, val(t.Date), e.location()) {
				t.Date = ptr(today(time.UnixMilli(t.StartAt).In(e.location())))
			}
			if val(t.Date) != val(old[t.ID].Date) && op != "move" && t.RemindAt != nil && val(t.RemindAt) == val(old[t.ID].RemindAt) {
				at, err := wallTime(val(t.Date), val(t.ReminderTime), e.location())
				if err != nil || at.UnixMilli() <= e.now().UnixMilli() {
					return fail("VALIDATION_ERROR", "改期后的提醒已过期，请先取消或调整提醒")
				}
				t.RemindAt = ptr(at.UnixMilli())
				t.ReminderGeneration++
			}
			if val(t.Date) != val(t.OccurrenceDate) {
				if err := clearMoveTarget(tx, t); err != nil {
					return err
				}
				// The handle of a materialised day may still be referenced by an editor.
				// Keep that slot reserved when the new range includes its former date.
				if _, _, key := parseOccurrence(t.ID); key == "" {
					t.OccurrenceDate = t.Date
				}
			}
		}
	}
	m[t.ID] = t
	return nil
}

// Pre-v5 quick entry supplied a local end-of-day timestamp even for a child
// without its own schedule. Preserve explicit times and completed work.
func legacyDefaultChild(t Task, loc *time.Location) bool {
	if t.Status != "pending" || t.EndAt == nil {
		return false
	}
	start := time.UnixMilli(t.StartAt).In(loc)
	return *t.EndAt == time.Date(start.Year(), start.Month(), start.Day()+1, 0, 0, 0, 0, loc).UnixMilli()-1
}

func clearMoveTarget(tx *sql.Tx, t Task) error {
	var other string
	var edited bool
	er := tx.QueryRow(`SELECT id,is_exception OR status!='pending' OR occurrence_date=(
  SELECT effective_from FROM repeat_rules WHERE id=tasks.rule_id)
  FROM tasks WHERE parent_id IS NULL AND series_id=? AND (occurrence_date=? OR planned_date=?) AND id<>?
  ORDER BY 2 DESC LIMIT 1`, *t.SeriesID, t.Date, t.Date, t.ID).Scan(&other, &edited)
	if er == sql.ErrNoRows {
		return nil
	}
	if er != nil {
		return er
	}
	if edited {
		return fail("CONFLICT", "目标日期已有单独修改的任务或计划起点")
	}
	if _, er = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id=? AND state='pending'", other); er != nil {
		return er
	}
	_, er = tx.Exec("DELETE FROM tasks WHERE id=?", other)
	return er
}
