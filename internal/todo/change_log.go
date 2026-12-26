package todo

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// Snapshot only the trees touched by a command. Template rows are needed even
// when a date has never been materialised. Attachment bytes are not duplicated.
type changeData struct {
	Calendar *bulkCalendarChange `json:",omitempty"`
	Tasks    []Task
	Rules    []Rule
	Series   []Series
	Orders   map[string]int
	Alarms   map[string]ReminderRule
	Focus    map[string]string
}
type TrashItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Parent      string `json:"parent"`
	ParentTitle string `json:"parentTitle"`
	Count       int    `json:"count"`
	Removed     int64  `json:"removed"`
}
type ChangeList struct {
	Op       string      `json:"op"`
	Revision string      `json:"revision"`
	Undoable bool        `json:"undoable"`
	Items    []TrashItem `json:"items"`
}

func recordChangeTx(tx *sql.Tx, op string, roots, deleted []string, now int64) error {
	keys, _ := json.Marshal(roots)
	var data changeData
	var err error
	if op == "排序" || op == "提升层级" {
		query := "SELECT id,sort_order FROM tasks WHERE parent_id IS NULL"
		params := []any{}
		if op == "排序" {
			query += " AND id IN (SELECT value FROM json_each(?))"
			params = append(params, string(keys))
		}
		rs, er := tx.Query(query, params...)
		if er != nil {
			return er
		}
		data.Orders = map[string]int{}
		for rs.Next() {
			var id string
			var order int
			if er = rs.Scan(&id, &order); er != nil {
				rs.Close()
				return er
			}
			data.Orders[id] = order
		}
		if er = rs.Close(); er != nil {
			return er
		}
	}
	if op != "排序" {
		rs, er := tx.Query("SELECT "+columns+" FROM tasks WHERE root_id IN (SELECT value FROM json_each(?))", string(keys))
		if er != nil {
			return er
		}
		data.Tasks, err = readTasks(rs)
		if err != nil {
			return err
		}
		if len(data.Tasks) == 0 {
			return nil
		}
		if op == "批量改期" {
			data.Calendar, err = calendarForBulk(tx, data.Tasks)
			if err != nil {
				return err
			}
		}
		data.Alarms, err = reminderRules(tx, data.Tasks)
		if err != nil {
			return err
		}
		series := map[string]bool{}
		taskIDs := []string{}
		for _, t := range data.Tasks {
			if t.SeriesID != nil {
				series[*t.SeriesID] = true
			}
			taskIDs = append(taskIDs, t.ID)
		}
		ids, _ := json.Marshal(taskIDs)
		rs, er = tx.Query("SELECT id,task_id FROM focus_sessions WHERE task_id IN (SELECT value FROM json_each(?))", string(ids))
		if er != nil {
			return er
		}
		data.Focus = map[string]string{}
		for rs.Next() {
			var k, v string
			if er = rs.Scan(&k, &v); er != nil {
				rs.Close()
				return er
			}
			data.Focus[k] = v
		}
		if er = rs.Close(); er != nil {
			return er
		}
		for key := range series {
			var s Series
			if err = tx.QueryRow("SELECT id,stopped_from,version FROM repeat_series WHERE id=?", key).Scan(&s.ID, &s.StoppedFrom, &s.Version); err != nil {
				return err
			}
			data.Series = append(data.Series, s)
			rs, er := tx.Query("SELECT "+ruleColumns+" FROM repeat_rules WHERE series_id=?", key)
			if er != nil {
				return er
			}
			for rs.Next() {
				r, er := ruleScan(rs)
				if er != nil {
					rs.Close()
					return er
				}
				data.Rules = append(data.Rules, r)
			}
			if er = rs.Close(); er != nil {
				return er
			}
		}
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// Older non-deletion changes have no restore path after another revision.
	if _, err = tx.Exec("DELETE FROM task_changes WHERE NOT EXISTS(SELECT 1 FROM task_trash WHERE change_id=task_changes.id)"); err != nil {
		return err
	}
	row, err := tx.Exec("INSERT INTO task_changes(op,created_at,revision,snapshot_json) SELECT ?,?,CAST(value+1 AS TEXT),? FROM app_meta WHERE key='revision'", op, now, string(b))
	if err != nil {
		return err
	}
	changeID, err := row.LastInsertId()
	if err != nil {
		return err
	}
	if len(deleted) == 0 {
		return nil
	}
	index := map[string]Task{}
	for _, t := range data.Tasks {
		index[t.ID] = t
	}
	for _, id := range deleted {
		t, ok := index[id]
		if !ok {
			return fail("NOT_FOUND", "所选任务已删除")
		}
		branch := []Task{t}
		for key := range descendants(index, id) {
			if key != id {
				branch = append(branch, index[key])
			}
		}
		raw, err := json.Marshal(branch)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO task_trash VALUES(?,?,?,?,?,?)", ID(), changeID, t.Title, t.ParentID, now, string(raw)); err != nil {
			return err
		}
	}
	return nil
}
func (e *Engine) TaskChanges(search string) (ChangeList, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := ChangeList{Items: []TrashItem{}}
	err := e.db.QueryRow("SELECT c.op,c.revision,c.revision=a.value AND c.restored=0 FROM task_changes c, app_meta a WHERE a.key='revision' ORDER BY c.id DESC LIMIT 1").Scan(&out.Op, &out.Revision, &out.Undoable)
	if err != nil && err != sql.ErrNoRows {
		return out, err
	}
	rows, err := e.db.Query(`SELECT x.id,x.title,coalesce(x.parent_id,''),coalesce(t.title,''),json_array_length(x.branch_json),x.removed_at
 FROM task_trash x LEFT JOIN tasks t ON t.id=x.parent_id AND t.status!='skipped'
 WHERE instr(lower(x.title),lower(?))>0 ORDER BY x.removed_at DESC,x.rowid DESC`, strings.TrimSpace(search))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item TrashItem
		if err = rows.Scan(&item.ID, &item.Title, &item.Parent, &item.ParentTitle, &item.Count, &item.Removed); err != nil {
			return out, err
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}
func restoreAlarmTx(tx *sql.Tx, key string, r ReminderRule) error {
	_, err := tx.Exec(`INSERT INTO reminder_rules(logical_id,task_id,kind,fire_at,offset_minutes,allow_quiet,generation,clock)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(logical_id) DO UPDATE SET task_id=excluded.task_id,kind=excluded.kind,fire_at=excluded.fire_at,
 offset_minutes=excluded.offset_minutes,allow_quiet=excluded.allow_quiet,generation=excluded.generation,clock=excluded.clock`,
		key, r.TaskID, r.Kind, r.FireAt, r.Minutes, r.AllowQuiet, r.Generation, r.Clock)
	return err
}
func (e *Engine) UndoChange(revision string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	var raw, op string
	err = tx.QueryRow(`SELECT c.id,c.snapshot_json,c.op FROM task_changes c,app_meta a
 WHERE a.key='revision' AND c.revision=a.value AND c.revision=? AND restored=0 ORDER BY c.id DESC LIMIT 1`, revision).Scan(&id, &raw, &op)
	if err == sql.ErrNoRows {
		return fail("CONFLICT", "后续已有修改，无法直接撤销。已删除的任务可单独恢复。")
	}
	if err != nil {
		return err
	}
	var data changeData
	if err = json.Unmarshal([]byte(raw), &data); err != nil {
		return err
	}

	// Remove only the placeholder created by nesting, never an older skipped day.
	if op == "移动层级" || op == "批量移动" {
		for _, t := range data.Tasks {
			if t.SeriesID == nil {
				continue
			}
			if _, err = tx.Exec("DELETE FROM tasks WHERE series_id=? AND occurrence_date=? AND id<>? AND status='skipped'", t.SeriesID, t.OccurrenceDate, t.ID); err != nil {
				return err
			}
		}
	}
	var generated []string
	if op == "提升层级" || op == "批量改期" {
		for _, t := range data.Tasks {
			if t.SeriesID != nil {
				continue
			}
			var series *string
			if err = tx.QueryRow("SELECT series_id FROM tasks WHERE id=?", t.ID).Scan(&series); err != nil && err != sql.ErrNoRows {
				return err
			}
			if series != nil {
				generated = append(generated, *series)
			}
		}
	}
	if err = data.Calendar.restore(tx, data.Tasks); err != nil {
		return err
	}
	for _, s := range data.Series {
		if _, err = tx.Exec("UPDATE repeat_series SET stopped_from=?,version=version+1 WHERE id=?", s.StoppedFrom, s.ID); err != nil {
			return err
		}
	}
	for _, r := range data.Rules {
		if err = putRule(tx, r); err != nil {
			return err
		}
	}
	for _, t := range data.Tasks {
		var version int64
		if err = tx.QueryRow("SELECT coalesce((SELECT version FROM tasks WHERE id=?),0)", t.ID).Scan(&version); err != nil {
			return err
		}
		t.Version = max(t.Version+1, version) + 1
		if err = putTask(tx, t); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE tasks SET updated_at=? WHERE id=?", t.UpdatedAt, t.ID); err != nil {
			return err
		}
	}
	for _, s := range generated {
		if _, err = tx.Exec("DELETE FROM repeat_rules WHERE series_id=? AND NOT EXISTS (SELECT 1 FROM tasks WHERE series_id=?)", s, s); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM repeat_series WHERE id=? AND NOT EXISTS (SELECT 1 FROM tasks WHERE series_id=?)", s, s); err != nil {
			return err
		}
	}
	for k, order := range data.Orders {
		if _, err = tx.Exec("UPDATE tasks SET sort_order=?,version=version+1 WHERE id=?", order, k); err != nil {
			return err
		}
	}
	for k, r := range data.Alarms {
		if err = restoreAlarmTx(tx, k, r); err != nil {
			return err
		}
	}
	for k, v := range data.Focus {
		if _, err = tx.Exec("UPDATE focus_sessions SET task_id=? WHERE id=? AND task_id IS NULL", v, k); err != nil {
			return err
		}
	}
	for _, t := range data.Tasks {
		if t.ParentID == nil {
			if err = syncReminder(tx, t, e.now().UnixMilli()); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("DELETE FROM task_changes WHERE id=?", id); err != nil {
		return err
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

// parent is empty for the original placement and "-" for a standalone root.
// Restoring from trash merges just the saved branch into the live tree.
func (e *Engine) RestoreBranch(id, parent string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw, data string
	var changeID int64
	err = tx.QueryRow("SELECT t.branch_json,c.snapshot_json,c.id FROM task_trash t JOIN task_changes c ON c.id=t.change_id WHERE t.id=?", id).Scan(&raw, &data, &changeID)
	if err == sql.ErrNoRows {
		return fail("NOT_FOUND", "这项任务已恢复或清理")
	}
	if err != nil {
		return err
	}
	var branch []Task
	var history changeData
	if err = json.Unmarshal([]byte(raw), &branch); err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(data), &history); err != nil {
		return err
	}
	if len(branch) == 0 {
		return fail("NOT_FOUND", "删除记录为空")
	}
	first := branch[0]
	original := first.ParentID
	if parent == "" {
		parent = val(original)
	}
	rootID := first.ID
	if parent != "" && parent != "-" {
		if err = tx.QueryRow("SELECT root_id FROM tasks WHERE id=? AND status<>'skipped'", parent).Scan(&rootID); err != nil {
			return fail("NOT_FOUND", "原父任务已不存在，请选择新的落点")
		}
		first.ParentID = ptr(parent)
	} else if original != nil {
		first.ParentID = nil
		first.FollowParent = false
		first.Color = ptr("none")
		first.Postpone = ptr("inherit")
		first.Description = ptr("")
		if err = tx.QueryRow("SELECT coalesce((SELECT description FROM task_details WHERE logical_id=?),'')", first.LogicalID).Scan(first.Description); err != nil {
			return err
		}
	}
	if first.ParentID != nil && original == nil {
		return fail("VALIDATION_ERROR", "请先恢复原主任务，再移动到其他父级")
	}
	branch[0] = first
	m, err := treeTx(tx, rootID)
	if err != nil {
		return err
	}
	if first.ParentID != nil && (len(m) == 0 || m[rootID].Status == "skipped") {
		return fail("NOT_FOUND", "原父任务已不存在，请选择新的落点")
	}
	before := map[string]Task{}
	for k, v := range m {
		before[k] = v
	}
	now := e.now().UnixMilli()
	tags, err := tagNames(tx)
	if err != nil {
		return err
	}
	for _, t := range branch {
		var status string
		er := tx.QueryRow("SELECT status FROM tasks WHERE id=?", t.ID).Scan(&status)
		if er == nil && (t.ID != first.ID || status != "skipped") {
			return fail("CONFLICT", "任务已经存在，无法覆盖")
		}
		if er != nil && er != sql.ErrNoRows {
			return er
		}
		t.RootID = rootID
		t.Version += 2
		valid := []string{}
		for _, k := range t.TagIDs {
			if tags[k] != "" {
				valid = append(valid, k)
			}
		}
		t.TagIDs = valid
		m[t.ID] = t
		if r, ok := history.Alarms[t.LogicalID]; ok {
			var exists bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM reminder_rules WHERE logical_id=?)", t.LogicalID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				if err = restoreAlarmTx(tx, t.LogicalID, r); err != nil {
					return err
				}
			}
		}
	}
	if first.ParentID != nil {
		e.aggregate(m, now)
		markException(m, rootID)
	}
	e.inheritPlans(m)
	if err = validateTree(m, before); err != nil {
		return err
	}
	if first.SeriesID != nil {
		for _, s := range history.Series {
			if s.ID == *first.SeriesID {
				if _, err = tx.Exec("UPDATE repeat_series SET stopped_from=?,version=version+1 WHERE id=? AND stopped_from=?", s.StoppedFrom, s.ID, first.Date); err != nil {
					return err
				}
			}
		}
	}
	for _, t := range m {
		t.Version++
		if err = putTask(tx, t); err != nil {
			return err
		}
	}
	if first.ParentID != nil {
		if _, err = e.reconcileCompletionTx(tx, before, m, rootID); err != nil {
			return err
		}
		if err = e.refreshDailyTemplateTx(tx, m); err != nil {
			return err
		}
	}
	if err = syncReminder(tx, m[rootID], now); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM task_trash WHERE id=?", id); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE task_changes SET restored=1 WHERE id=?", changeID); err != nil {
		return err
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

func (e *Engine) DeleteImpact(rootID, id string) (map[string]int, error) {
	tasks, err := e.ReadTree(rootID)
	if err != nil {
		return nil, err
	}
	m := map[string]Task{}
	for _, t := range tasks {
		m[t.ID] = t
	}
	if _, ok := m[id]; !ok {
		return nil, fail("NOT_FOUND", "任务已删除")
	}
	stats := map[string]int{"children": 0, "done": 0, "reminders": 0, "files": 0}
	e.mu.Lock()
	defer e.mu.Unlock()
	rules, err := reminderRules(e.db, tasks)
	if err != nil {
		return nil, err
	}
	for k := range descendants(m, id) {
		t := m[k]
		if id != k {
			stats["children"]++
		}
		if t.Status == "completed" {
			stats["done"]++
		}
		if t.RemindAt != nil || rules[t.LogicalID].Kind != "" {
			stats["reminders"]++
		}
		if t.Details != nil {
			stats["files"] += t.Details.Files
		}
	}
	return stats, nil
}

// PurgeBranch discards one recoverable branch. Other dates and trash entries
// may refer to the same logical task and share its attachments.
func (e *Engine) PurgeBranch(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var change int64
	var branch string
	err = tx.QueryRow("SELECT change_id,branch_json FROM task_trash WHERE id=?", id).Scan(&change, &branch)
	if err == sql.ErrNoRows {
		return fail("NOT_FOUND", "删除记录已被处理")
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM task_trash WHERE id=?", id); err != nil {
		return err
	}
	// A partial purge makes an all-or-nothing undo unsafe. Individual siblings
	// still carry their independent restore data in task_trash.
	var history changeData
	var raw string
	if err = tx.QueryRow("SELECT snapshot_json FROM task_changes WHERE id=?", change).Scan(&raw); err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(raw), &history); err != nil {
		return err
	}
	// RestoreBranch needs the original schedule and reminder rules of the remaining entries.
	retained := changeData{Series: history.Series, Alarms: history.Alarms}
	data, err := json.Marshal(retained)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE task_changes SET restored=1, snapshot_json=? WHERE id=?", string(data), change); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM task_changes WHERE id=? AND NOT EXISTS(SELECT 1 FROM task_trash WHERE change_id=?)", change, change); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM task_details AS d
 WHERE logical_id IN(SELECT json_extract(value,'$.logicalId') FROM json_each(?))
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.logical_id=d.logical_id AND t.status!='skipped')
 AND NOT EXISTS(SELECT 1 FROM task_trash a,json_each(a.branch_json) n WHERE json_extract(n.value,'$.logicalId')=d.logical_id)
 AND NOT EXISTS(SELECT 1 FROM repeat_rules r JOIN repeat_series s ON s.id=r.series_id,json_each(r.template_tree_json) n
 WHERE s.stopped_from IS NULL AND json_extract(n.value,'$.logicalId')=d.logical_id)`, branch); err != nil {
		return err
	}
	if err = revisionTx(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return err
}
