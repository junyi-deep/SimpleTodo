package todo

import (
	"database/sql"
	"fmt"
	"time"
)

// UpgradeTaskPeriods runs only at application upgrade/import boundaries. History
// and completed snapshots stay intact; only explicitly scheduled tasks gain daily spans.
func (e *Engine) UpgradeTaskPeriods() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var modelReady int
	if err = tx.QueryRow("SELECT count(*) FROM app_meta WHERE key='period_model_ready'").Scan(&modelReady); err != nil {
		return err
	}
	var completedChildrenReady int
	if err = tx.QueryRow("SELECT count(*) FROM app_meta WHERE key='period_completed_children_ready'").Scan(&completedChildrenReady); err != nil {
		return err
	}
	legacyOff := map[string]bool{}
	if modelReady == 0 {
		rs, er := tx.Query("SELECT DISTINCT series_id FROM tasks WHERE parent_id IS NULL AND series_id IS NOT NULL AND auto_postpone_policy='off'")
		if er != nil {
			return er
		}
		for rs.Next() {
			var id string
			if er = rs.Scan(&id); er != nil {
				rs.Close()
				return er
			}
			legacyOff[id] = true
		}
		rs.Close()
		if _, err = tx.Exec("UPDATE tasks SET auto_postpone_policy='inherit' WHERE parent_id IS NULL AND series_id IS NOT NULL AND auto_postpone_policy='off'"); err != nil {
			return err
		}
	}
	rows, err := tx.Query("SELECT " + columns + " FROM tasks WHERE parent_id IS NULL AND series_id IS NULL AND planned_date IS NOT NULL AND status='pending'")
	if err != nil {
		return err
	}
	roots, err := readTasks(rows)
	if err != nil {
		return err
	}
	for _, root := range roots {
		m, er := treeTx(tx, root.ID)
		if er != nil {
			return er
		}
		var until *string
		if root.EndAt != nil {
			d := time.UnixMilli(*root.EndAt).In(e.location()).Format("2006-01-02")
			until = &d
		}
		c := Command{ID: root.ID, RootID: root.ID, ExpectedVersion: fmt.Sprint(root.Version)}
		if er = e.repeatTx(tx, RepeatRequest{Command: c, Rule: Rule{Frequency: "daily", Interval: 1, Until: until}}, m); er != nil {
			return er
		}
	}
	rules, err := allRules(tx)
	if err != nil {
		return err
	}
	for _, r := range rules {
		changed := r.Frequency != "daily" || r.Interval != 1
		restoreCompletedChildren := false
		var templateRootID string
		r.Frequency = "daily"
		r.Interval = 1
		for i := range r.Template {
			if r.Template[i].ParentID == nil {
				templateRootID = r.Template[i].ID
			}
			if completedChildrenReady == 0 && r.Template[i].ParentID != nil && r.Template[i].Status == "completed" {
				// Regenerate untouched current/future copies from the old child filter.
				changed = true
				restoreCompletedChildren = true
			}
			if r.Template[i].StartAt == 0 {
				at, er := wallTime(r.From, "00:00", e.location())
				if er != nil {
					return er
				}
				r.Template[i].StartAt = at.UnixMilli()
				changed = true
			}
			if r.Until != nil && r.Template[i].EndAt == nil && r.Template[i].ParentID == nil && r.Template[i].LogicalID == "" {
				end, er := wallTime(*r.Until, "23:59", e.location())
				if er != nil {
					return er
				}
				r.Template[i].EndAt = ptr(end.UnixMilli() + 59999)
				changed = true
			}
			if r.Template[i].LogicalID == "" {
				initPlan(&r.Template[i])
				if r.Template[i].ParentID == nil {
					r.Template[i].LogicalID = r.SeriesID
					// A v4 completion replaced ends_at. Its original bound is still in the template.
					if _, err = tx.Exec("UPDATE tasks SET planned_end=? WHERE rule_id=? AND status='completed' AND parent_id IS NULL", r.Template[i].EndAt, r.ID); err != nil {
						return err
					}
				}
				if r.Template[i].ParentID != nil && legacyDefaultChild(r.Template[i], e.location()) {
					r.Template[i].FollowParent = true
				}
				if _, err = tx.Exec("UPDATE tasks SET logical_id=?,follow_parent=? WHERE id=?", r.Template[i].LogicalID, r.Template[i].FollowParent, r.Template[i].ID); err != nil {
					return err
				}
				changed = true
			}
			if r.Template[i].ParentID == nil && legacyOff[r.SeriesID] {
				r.Template[i].Postpone = ptr("inherit")
				changed = true
			}
		}
		if changed {
			r.GeneratedThrough = e.localNow().AddDate(0, 0, -1).Format("2006-01-02")
			if restoreCompletedChildren {
				_, err = tx.Exec("DELETE FROM tasks WHERE parent_id IS NULL AND rule_id=? AND planned_date>=? AND status='pending' AND is_exception=0 AND id<>?", r.ID, today(e.localNow()), templateRootID)
			} else {
				_, err = tx.Exec("DELETE FROM tasks WHERE parent_id IS NULL AND rule_id=? AND planned_date>? AND status='pending' AND is_exception=0 AND id<>?", r.ID, today(e.localNow()), templateRootID)
			}
			if err != nil {
				return err
			}
			if err = putRule(tx, r); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(`UPDATE notification_jobs SET state='cancelled'
		WHERE source_type='task' AND state='pending' AND NOT EXISTS (SELECT 1 FROM tasks WHERE id=source_id)`); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE tasks SET ends_at=completed_at WHERE status='completed' AND series_id IS NULL AND ends_at IS NULL"); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO app_meta(key,value) VALUES('period_model_ready','1') ON CONFLICT(key) DO NOTHING"); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO app_meta(key,value) VALUES('period_completed_children_ready','1') ON CONFLICT(key) DO NOTHING"); err != nil {
		return err
	}
	if err = revisionTx(tx); err != nil {
		return err
	}
	err = tx.Commit()
	if err == nil {
		e.periodModel = true
		e.signal()
	}
	return err
}

// Extend the end bound rather than moving any historical daily occurrence.
func (e *Engine) extendDailySpansTx(tx *sql.Tx, global string) (bool, error) {
	rules, err := allRules(tx)
	if err != nil {
		return false, err
	}
	changed := false
	day := today(e.localNow())
	target := e.localNow()
	var workdays bool
	if err = tx.QueryRow("SELECT value_json='true' FROM settings WHERE key='rollWorkdays'").Scan(&workdays); err != nil {
		return false, err
	}
	var calendar workCalendar
	if workdays {
		if calendar, err = readWorkCalendar(tx); err != nil {
			return false, err
		}
		target, err = calendar.next(target)
		if err != nil {
			return false, err
		}
	}
	for _, r := range rules {
		if r.Frequency != "daily" || r.Until == nil || *r.Until >= day {
			continue
		}
		// Only the latest segment owns the active policy. An old pending
		// occurrence must never re-enable a disabled or superseded plan.
		var active bool
		err = tx.QueryRow(`SELECT stopped_from IS NULL AND NOT EXISTS
   (SELECT 1 FROM repeat_rules WHERE series_id=? AND effective_from>?)
   FROM repeat_series WHERE id=?`, r.SeriesID, r.From, r.SeriesID).Scan(&active)
		if err != nil {
			return false, err
		}
		if !active {
			continue
		}
		var root Task
		tree := map[string]Task{}
		for _, t := range r.Template {
			initPlan(&t)
			tree[t.ID] = t
			if t.ParentID == nil {
				root = t
			}
		}
		if root.Status != "pending" || val(root.Postpone) == "off" || val(root.Postpone) != "on" && global != "true" {
			continue
		}
		now := target
		end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, e.location()).UnixMilli() - 1
		if err = recordPlanChange(tx, root.LogicalID, "auto", effectiveEnd(root), &end, e.now().UnixMilli()); err != nil {
			return false, err
		}
		root.ExtendedUntil = &end
		root.EndAt = &end
		root.Version++
		tree[root.ID] = root
		e.inheritPlans(tree)
		previousEnd := *r.Until
		r.Until = ptr(today(target))
		r.Template = sortedTree(tree)
		if workdays {
			if err = e.reserveRestDays(tx, calendar, r, previousEnd, *r.Until); err != nil {
				return false, err
			}
		}
		if err = putRule(tx, r); err != nil {
			return false, err
		}
		// Keep only the current plan owner and the original anchor in sync.
		// Historical edits, completion times and content timestamps are immutable.
		_, err = tx.Exec(`WITH RECURSIVE inherited(id) AS (
    SELECT id FROM tasks WHERE rule_id=? AND status='pending' AND (id=? OR occurrence_date=? OR occurrence_date=?)
    UNION ALL
    SELECT t.id FROM tasks t JOIN inherited p ON t.parent_id=p.id
    WHERE t.follow_parent=1 AND t.status='pending'
    )
    UPDATE tasks SET ends_at=?,extended_until=?,version=version+1
    WHERE id IN inherited AND planned_end IS NOT NULL AND ends_at<?`, r.ID, root.ID, r.From, previousEnd, end, end, end)
		if err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

func activeOnDay(t Task, day string, loc *time.Location) bool {
	if day == "" {
		return true
	}
	return (t.StartAt == 0 || time.UnixMilli(t.StartAt).In(loc).Format("2006-01-02") <= day) && (t.EndAt == nil || time.UnixMilli(*t.EndAt).In(loc).Format("2006-01-02") >= day)
}

// A completed step remains part of its parent's history. Upcoming work
// still blocks completion, but an expired independent step does not.
func countsTowardCompletion(t Task, day string, loc *time.Location) bool {
	return day == "" || t.Status == "completed" || t.EndAt == nil || today(time.UnixMilli(*t.EndAt).In(loc)) >= day
}

func (e *Engine) aggregate(m map[string]Task, now int64) {
	if len(m) == 0 {
		return
	}
	if !e.periodModel {
		aggregate(m, now)
		return
	}
	visible := map[string]Task{}
	var root Task
	for _, t := range m {
		if t.ParentID == nil {
			root = t
		}
	}
	day := val(root.Date)
	var add func(string)
	add = func(id string) {
		for _, t := range m {
			if val(t.ParentID) != id {
				continue
			}
			if countsTowardCompletion(t, day, e.location()) {
				visible[t.ID] = t
				add(t.ID)
			}
		}
	}
	if root.Exception && val(root.Date) != val(root.OccurrenceDate) {
		aggregate(m, now)
		return
	}
	visible[root.ID] = root
	add(root.ID)
	aggregate(visible, now)
	for id, t := range visible {
		m[id] = t
	}
}

func (e *Engine) completionCutoff(root Task) string {
	if root.Date != nil {
		return *root.Date
	}
	day := today(time.UnixMilli(*root.CompletedAt).In(e.location()))
	if root.OccurrenceDate != nil {
		return min(day, *root.OccurrenceDate)
	}
	return day
}

func (e *Engine) stopCompletedPeriodTx(tx *sql.Tx, before, root Task) error {
	if e.periodModel && root.SeriesID != nil && root.Status == "completed" && before.Status != "completed" {
		return e.stopPeriodFromTx(tx, root, e.completionCutoff(root))
	}
	return nil
}

// Reconcile completion and scheduling in the same transaction as the task tree.
func (e *Engine) reconcileCompletionTx(tx *sql.Tx, before, tasks map[string]Task, rootID string) (bool, error) {
	if !e.periodModel {
		return false, nil
	}
	changed := false
	for id, task := range tasks {
		old := before[id]
		switch {
		case task.Status == "completed" && old.Status != "completed":
			task.EndAt = ptr(max(task.StartAt, *task.CompletedAt))
		case task.Status == "pending" && old.CompletedAt != nil:
			task.EndAt = effectiveEnd(task)
		default:
			continue
		}
		tasks[id] = task
		changed = true
	}
	root, old := tasks[rootID], before[rootID]
	if !changed || root.SeriesID == nil {
		return changed, nil
	}
	if root.Status != "pending" || old.CompletedAt == nil {
		return changed, nil
	}
	var stopped *string
	if err := tx.QueryRow("SELECT stopped_from FROM repeat_series WHERE id=?", *root.SeriesID).Scan(&stopped); err != nil {
		return false, err
	}
	if stopped == nil || *stopped != e.completionCutoff(old) {
		return changed, nil
	}
	// The user may have changed or cleared the planned end while completed.
	// Only the plan owner can update the rule. Undoing a dated exception
	// must not overwrite the other dates with its local settings.
	rule, err := ruleScan(tx.QueryRow("SELECT "+ruleColumns+" FROM repeat_rules WHERE id=?", val(root.RuleID)))
	if err != nil {
		return false, err
	}
	if val(root.Date) == rule.From || val(root.Date) == today(e.localNow()) {
		rule.Until = nil
		if root.EndAt != nil {
			rule.Until = ptr(today(time.UnixMilli(*root.EndAt).In(e.location())))
		}
		rule.Anchor = today(time.UnixMilli(root.StartAt).In(e.location()))
		rule.Template = sortedTree(tasks)
		if err = putRule(tx, rule); err != nil {
			return false, err
		}
	}
	if _, err = tx.Exec("UPDATE repeat_series SET stopped_from=NULL,version=version+1 WHERE id=?", *root.SeriesID); err != nil {
		return false, err
	}
	_, err = tx.Exec("UPDATE repeat_rules SET generated_through=min(generated_through,date(?,'-1 day')) WHERE series_id=?", *stopped, *root.SeriesID)
	return changed, err
}
