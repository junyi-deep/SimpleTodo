package todo

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"
)

type BulkRequest struct {
	IDs      []string `json:"ids"`
	Revision string   `json:"revision"`
	Mode     string   `json:"mode"`
	Date     string   `json:"date"`
	Days     int      `json:"days"`
	Add      []string `json:"add"`
	Remove   []string `json:"remove"`
}

type BulkLine struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	End         string   `json:"end"`
	Children    int      `json:"children"`
	Independent int      `json:"independent"`
	Reminders   int      `json:"reminders"`
	Blocks      int      `json:"blocks"`
	Warnings    []string `json:"warnings"`
}
type BulkImpact struct {
	Count   int        `json:"count"`
	Blocked bool       `json:"blocked"`
	Lines   []BulkLine `json:"lines"`
}

func (e *Engine) BulkEdit(q BulkRequest, commit bool) (BulkImpact, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := BulkImpact{Lines: []BulkLine{}}
	if len(q.IDs) == 0 || len(q.IDs) > 10000 {
		return out, fail("VALIDATION_ERROR", "请选择 1—10000 项任务")
	}
	if q.Mode != "tags" && q.Mode != "date" && q.Mode != "shift" {
		return out, fail("VALIDATION_ERROR", "无效批量操作")
	}
	if q.Mode == "date" && validateDate(&q.Date) != nil || q.Mode == "shift" && (q.Days == 0 || q.Days < -3660 || q.Days > 3660) {
		return out, fail("VALIDATION_ERROR", "请设置有效日期或 1—3660 天的偏移量")
	}
	tx, err := e.db.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var rev string
	if err = tx.QueryRow("SELECT value FROM app_meta WHERE key='revision'").Scan(&rev); err != nil {
		return out, err
	}
	if rev != q.Revision {
		return out, fail("CONFLICT", "列表已变化，请重新选择任务")
	}
	if q.Mode == "tags" {
		if len(q.Add)+len(q.Remove) > 200 {
			return out, fail("VALIDATION_ERROR", "最多选择 200 个标签")
		}
		valid, er := tagNames(tx)
		if er != nil {
			return out, er
		}
		for _, id := range append(slices.Clone(q.Add), q.Remove...) {
			if valid[id] == "" {
				return out, fail("CONFLICT", "标签已变化，请重新选择")
			}
			delete(valid, id)
		}
	}
	if err = e.materializeTx(tx, q.IDs...); err != nil {
		return out, err
	}
	ids, _ := json.Marshal(q.IDs)
	rows, err := tx.Query("SELECT "+columns+" FROM tasks WHERE root_id IN (SELECT root_id FROM tasks WHERE id IN (SELECT value FROM json_each(?)))", string(ids))
	if err != nil {
		return out, err
	}
	tasks, err := readTasks(rows)
	if err != nil {
		return out, err
	}
	trees := map[string]map[string]Task{}
	parents := map[string]string{}
	for _, t := range tasks {
		if trees[t.RootID] == nil {
			trees[t.RootID] = map[string]Task{}
		}
		trees[t.RootID][t.ID] = t
		parents[t.ID] = t.RootID
	}
	selected := map[string]bool{}
	roots := []string{}
	used := map[string]bool{}
	for _, id := range q.IDs {
		root := parents[id]
		if root == "" || trees[root][root].Status == "skipped" {
			return out, fail("CONFLICT", "任务已移除，请重新选择")
		}
		selected[id] = true
		if !used[root] {
			roots = append(roots, root)
			used[root] = true
		}
	}
	now := e.now().UnixMilli()
	op := "批量改期"
	if q.Mode == "tags" {
		op = "批量标签"
	}
	if commit {
		if err = recordChangeTx(tx, op, roots, nil, now); err != nil {
			return out, err
		}
	}
	for _, rootID := range roots {
		m := trees[rootID]
		before := maps.Clone(m)
		root := m[rootID]
		command := Command{ID: rootID, RootID: rootID}
		if q.Mode == "tags" {
			count := 0
			for id, t := range m {
				if !selected[id] {
					continue
				}
				next := editTagIDs(t.TagIDs, q.Add, q.Remove)
				if slices.Equal(next, t.TagIDs) {
					continue
				}
				t.TagIDs = next
				m[id] = t
				count++
			}
			if count == 0 {
				continue
			}
			out.Count += count
			if !commit {
				continue
			}
			markException(m, rootID)
		} else {
			if !selected[rootID] {
				return out, fail("VALIDATION_ERROR", "批量改期按整棵任务树处理，请同时勾选主任务「"+root.Title+"」")
			}
			line, er := e.bulkPlan(tx, q, m, &command, now)
			if er != nil {
				return out, er
			}
			if line.To == line.From && len(line.Warnings) == 0 {
				continue
			}
			out.Lines = append(out.Lines, line)
			out.Count++
			if len(line.Warnings) > 0 {
				out.Blocked = true
				continue
			}
			if err = e.trackPlanEdit(tx, "move", before, m); err != nil {
				return out, err
			}
		}
		if err = validateTree(m, before); err != nil {
			return out, err
		}
		for id, t := range m {
			if !sameTaskContent(before[id], t) {
				t.UpdatedAt = now
			}
			t.Version++
			if err = putTask(tx, t); err != nil {
				return out, err
			}
			m[id] = t
		}
		if command.Span != nil {
			err = e.spanRulesTx(tx, command, m)
		} else if q.Mode == "tags" {
			err = e.refreshDailyTemplateTx(tx, m)
		}
		if err != nil {
			return out, err
		}
		if err = syncReminder(tx, m[rootID], now); err != nil {
			return out, err
		}
	}
	if !commit {
		return out, nil
	}
	if out.Blocked {
		return out, fail("CONFLICT", "存在冲突，请先处理提示中的任务或提醒")
	}
	if out.Count == 0 {
		return out, fail("VALIDATION_ERROR", "没有需要修改的任务")
	}
	if err = revisionTx(tx); err != nil {
		return out, err
	}
	if err = tx.Commit(); err == nil {
		if q.Mode != "tags" {
			e.lastDay = ""
		}
		e.signal()
	}
	return out, err
}

// Dry runs use the same transaction code as commit. Existing exceptions and
// completed history win over projected slots, including in a target tree.
func (e *Engine) bulkPlan(tx *sql.Tx, q BulkRequest, m map[string]Task, c *Command, now int64) (BulkLine, error) {
	t := m[c.RootID]
	before := maps.Clone(m)
	l := BulkLine{ID: t.ID, Title: t.Title, From: val(t.Date), To: q.Date, Warnings: []string{}}
	if t.Status != "pending" {
		l.Warnings = append(l.Warnings, "已完成任务不能改期")
		return l, nil
	}
	from := l.From
	if from == "" {
		from = today(e.localNow())
	}
	if q.Mode == "shift" {
		a, err := time.Parse(time.DateOnly, from)
		if err != nil {
			return l, err
		}
		l.To = today(a.AddDate(0, 0, q.Days))
	}
	if validateDate(&l.To) != nil {
		return l, fail("VALIDATION_ERROR", "改期超出日期范围")
	}
	if l.To == l.From {
		return l, nil
	}
	delta := calendarDays(from, l.To)
	// Anchor moves translate the whole plan. For an ongoing plan, move the
	// selected day only, preserving previous snapshots and the original start.
	anchor := l.From == "" || l.From == today(time.UnixMilli(t.StartAt).In(e.location())) && (t.OccurrenceDate == nil || l.From == *t.OccurrenceDate)
	if t.SeriesID != nil {
		var collision bool
		er := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM tasks WHERE parent_id IS NULL AND series_id=? AND id<>?
  AND (planned_date=? OR occurrence_date=?) AND (is_exception=1 OR status!='pending' OR occurrence_date=(SELECT effective_from FROM repeat_rules WHERE id=tasks.rule_id)))`, t.SeriesID, t.ID, l.To, l.To).Scan(&collision)
		if er != nil {
			return l, er
		}
		if collision || (!anchor && activeOnDay(t, l.To, e.location()) && l.To != val(t.OccurrenceDate)) {
			l.Warnings = append(l.Warnings, "目标日已有这项任务")
			return l, nil
		}
	}
	start, err := time.ParseInLocation(time.DateOnly, l.To, e.location())
	if err != nil {
		return l, err
	}
	t.Date = &l.To
	if l.From == "" {
		t.StartAt = start.UnixMilli()
		if l.To == today(e.localNow()) {
			t.StartAt = now
		}
		t.EndAt = ptr(start.AddDate(0, 0, 1).UnixMilli() - 1)
		t.PlannedEnd = t.EndAt
		c.Span = &TaskSpan{Start: t.StartAt, End: t.EndAt}
	}
	if er := e.calendarShiftReminder(&t, l.To, now); er != nil {
		l.Warnings = append(l.Warnings, "改期后的提醒已失效，请先修改或取消")
	} else if t.RemindAt != nil {
		l.Reminders++
	}
	m[t.ID] = t
	if t.SeriesID != nil {
		markException(m, t.ID)
	}
	if e.periodModel {
		if err = e.applyPlan(tx, c, "move", before, m); err != nil {
			return l, err
		}
		e.inheritPlans(m)
	} else if l.From != "" && anchor {
		if err = e.shiftPlan(m, l.From, l.To); err != nil {
			return l, err
		}
	}
	root := m[t.ID]
	if root.EndAt != nil && anchor {
		l.End = today(time.UnixMilli(*root.EndAt).In(e.location()))
		if validateDate(&l.End) != nil {
			l.Warnings = append(l.Warnings, "结束时间超出有效范围")
		}
	}
	all := sortedTree(m)
	alarms, err := reminderRules(tx, all)
	if err != nil {
		return l, err
	}
	for _, n := range all {
		if n.Status != "pending" {
			continue
		}
		if n.ParentID != nil {
			l.Children++
			if !n.FollowParent {
				l.Independent++
				if l.From == "" && !activeOnDay(n, l.To, e.location()) {
					l.Warnings = append(l.Warnings, "独立子任务「"+n.Title+"」不在目标范围")
				}
			}
		}
		if r, ok := alarms[reminderKey(n)]; ok && (r.TaskID == n.ID || r.Kind == "daily") {
			at, er := r.resolve(n, l.To, e.location())
			if er != nil {
				return l, er
			}
			invalid := at <= now
			if r.Kind == "once" && at > 0 {
				day := today(time.UnixMilli(at).In(e.location()))
				invalid = invalid || !activeOnDay(n, day, e.location())
			}
			if invalid {
				l.Warnings = append(l.Warnings, "「"+n.Title+"」的提醒会失效，请先调整")
			} else {
				l.Reminders++
			}
		}
		shifted, er := shiftCalendarExtras(tx, n.LogicalID, from, delta, anchor)
		if er != nil {
			return l, er
		}
		l.Blocks += shifted
	}
	return l, nil
}

func shiftCalendarExtras(tx *sql.Tx, id, from string, delta int, anchor bool) (int, error) {
	if delta == 0 {
		return 0, nil
	}
	order := "ASC"
	if delta > 0 {
		order = "DESC"
	}
	rows, err := tx.Query("SELECT day FROM calendar_blocks WHERE logical_id=? AND (day=? OR (day>=? AND ?)) ORDER BY day "+order, id, from, from, anchor)
	if err != nil {
		return 0, err
	}
	var days []string
	for rows.Next() {
		var d string
		if err = rows.Scan(&d); err != nil {
			rows.Close()
			return 0, err
		}
		days = append(days, d)
	}
	if err = rows.Close(); err != nil {
		return 0, err
	}
	for _, old := range days {
		d, er := time.Parse(time.DateOnly, old)
		if er != nil {
			return 0, er
		}
		target := today(d.AddDate(0, 0, delta))
		if validateDate(&target) != nil {
			return 0, fail("VALIDATION_ERROR", "执行时段超出有效日期")
		}
		if _, er = tx.Exec("UPDATE calendar_blocks SET day=? WHERE logical_id=? AND day=?", target, id, old); er != nil {
			return 0, fail("CONFLICT", "目标日期已有执行时段")
		}
	}
	if anchor {
		_, err = tx.Exec("UPDATE calendar_milestones SET day=date(day,?) WHERE logical_id=? AND day>=?", fmt.Sprintf("%+d days", delta), id, from)
	}
	return len(days), err
}

type bulkCalendarChange struct {
	Blocks      []CalendarBlock
	Milestones  map[string]string
	LastHistory int64
}

func calendarForBulk(tx *sql.Tx, tasks []Task) (*bulkCalendarChange, error) {
	change := &bulkCalendarChange{Milestones: map[string]string{}}
	ids := []string{}
	for _, t := range tasks {
		ids = append(ids, t.LogicalID)
	}
	raw, _ := json.Marshal(ids)
	if err := tx.QueryRow("SELECT coalesce(max(id),0) FROM task_plan_history").Scan(&change.LastHistory); err != nil {
		return nil, err
	}
	rows, err := tx.Query("SELECT logical_id,day,start_minute,end_minute FROM calendar_blocks WHERE logical_id IN (SELECT value FROM json_each(?))", string(raw))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b CalendarBlock
		if err = rows.Scan(&b.ID, &b.Day, &b.Start, &b.End); err != nil {
			rows.Close()
			return nil, err
		}
		change.Blocks = append(change.Blocks, b)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	rows, err = tx.Query("SELECT logical_id,day FROM calendar_milestones WHERE logical_id IN (SELECT value FROM json_each(?))", string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, d string
		if err = rows.Scan(&id, &d); err != nil {
			return nil, err
		}
		change.Milestones[id] = d
	}
	return change, rows.Err()
}

func (change *bulkCalendarChange) restore(tx *sql.Tx, tasks []Task) error {
	if change == nil {
		return nil
	}
	ids := []string{}
	for _, t := range tasks {
		ids = append(ids, t.LogicalID)
	}
	raw, _ := json.Marshal(ids)
	for _, table := range []string{"calendar_blocks", "calendar_milestones"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE logical_id IN (SELECT value FROM json_each(?))", string(raw)); err != nil {
			return err
		}
	}
	for _, b := range change.Blocks {
		if _, err := tx.Exec("INSERT INTO calendar_blocks VALUES(?,?,?,?)", b.ID, b.Day, b.Start, b.End); err != nil {
			return err
		}
	}
	for id, d := range change.Milestones {
		if _, err := tx.Exec("INSERT INTO calendar_milestones VALUES(?,?)", id, d); err != nil {
			return err
		}
	}
	_, err := tx.Exec("DELETE FROM task_plan_history WHERE id>? AND logical_id IN (SELECT value FROM json_each(?))", change.LastHistory, string(raw))
	return err
}
