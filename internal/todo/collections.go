package todo

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type TaskCollection struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Data  string `json:"data"`
}

func (e *Engine) Collections(kind string) ([]TaskCollection, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT id,kind,title,CASE WHEN kind='tree' THEN '' ELSE data_json END FROM task_collections WHERE kind=? ORDER BY updated_at DESC,id", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskCollection{}
	for rows.Next() {
		var c TaskCollection
		if err = rows.Scan(&c.ID, &c.Kind, &c.Title, &c.Data); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (e *Engine) SaveCollection(c TaskCollection) error {
	c.Title = strings.TrimSpace(c.Title)
	if len([]rune(c.Title)) > 80 || c.Title == "" || !contains([]string{"tree", "filter", "capture"}, c.Kind) {
		return fail("VALIDATION_ERROR", "请输入 1–80 字的名称")
	}
	if c.Kind == "tree" {
		items, err := e.ReadTree(c.Data)
		if err != nil {
			return err
		}
		for i := range items {
			t := &items[i]
			t.Alarm = nil
			t.RemindAt = nil
			t.ReminderTime = nil
			t.ReminderZone = nil
			t.ReminderGeneration = 0
			if t.Details != nil {
				t.Details.Files = 0
				t.Details.Version = 0
				t.Details.WaitingFor = ""
				t.Details.FollowUp = ""
			}
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return err
		}
		c.Data = string(raw)
	} else if len(c.Data) > 40000 || !json.Valid([]byte(c.Data)) {
		return fail("VALIDATION_ERROR", "预设格式不正确")
	}
	if c.ID == "" {
		c.ID = ID()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.db.Exec("INSERT INTO task_collections VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title,data_json=excluded.data_json,updated_at=excluded.updated_at WHERE excluded.kind=task_collections.kind", c.ID, c.Kind, c.Title, c.Data, e.now().UnixMilli())
	if err == nil {
		e.signal()
	}
	return err
}
func (e *Engine) RemoveCollection(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.db.Exec("DELETE FROM task_collections WHERE id=?", id)
	if err == nil {
		e.signal()
	}
	return err
}
func (e *Engine) UseTemplate(id, day string) (string, error) {
	if err := validateDate(&day); err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var raw string
	var items []Task
	if err = tx.QueryRow("SELECT data_json FROM task_collections WHERE id=? AND kind='tree'", id).Scan(&raw); err != nil {
		return "", err
	}
	if err = json.Unmarshal([]byte(raw), &items); err != nil || len(items) == 0 {
		return "", fail("VALIDATION_ERROR", "任务模板为空")
	}
	now := e.now().UnixMilli()
	start := today(time.UnixMilli(items[0].StartAt).In(e.location()))
	diff := func(s string) int {
		a, _ := time.Parse(time.DateOnly, start)
		b, _ := time.Parse(time.DateOnly, s)
		return int(b.Sub(a).Hours() / 24)
	}(day)
	shift := func(ms int64) int64 { return time.UnixMilli(ms).In(e.location()).AddDate(0, 0, diff).UnixMilli() }
	ids := map[string]string{}
	for _, t := range items {
		ids[t.ID] = ID()
	}
	root := ids[items[0].ID]
	tags, err := tagNames(tx)
	if err != nil {
		return "", err
	}
	m := map[string]Task{}
	for _, t := range items {
		t.ID = ids[t.ID]
		t.LogicalID = t.ID
		t.RootID = root
		if t.ParentID != nil {
			t.ParentID = ptr(ids[*t.ParentID])
		} else {
			t.Date = ptr(day)
			t.Order = int(now)
		}
		t.OriginalDate = nil
		t.Exception = false
		t.SeriesID = nil
		t.RuleID = nil
		t.OccurrenceDate = nil
		t.Version = 1
		t.CreatedAt = now
		t.UpdatedAt = now
		t.CompletedAt = nil
		t.Status = "pending"
		t.StartAt = shift(t.StartAt)
		t.ExtendedUntil = nil
		if t.PlannedEnd != nil {
			t.PlannedEnd = ptr(shift(*t.PlannedEnd))
		}
		t.EndAt = t.PlannedEnd
		if !t.FollowParent && t.ParentID == nil && items[0].Date == nil {
			d, _ := time.ParseInLocation(time.DateOnly, day, e.location())
			t.PlannedEnd = ptr(d.AddDate(0, 0, 1).UnixMilli() - 1)
			t.EndAt = t.PlannedEnd
		}
		valid := []string{}
		for _, k := range t.TagIDs {
			if tags[k] != "" {
				valid = append(valid, k)
			}
		}
		t.TagIDs = valid
		if t.Details != nil {
			if err = saveDetailsTx(tx, t, DetailEdit{TaskDetails: *t.Details}, now); err != nil {
				return "", err
			}
			t.Details = nil
		}
		m[t.ID] = t
	}
	e.inheritPlans(m)
	if err = validateTree(m); err != nil {
		return "", err
	}
	for _, t := range m {
		if err = putTask(tx, t); err != nil {
			return "", err
		}
	}
	if e.periodModel {
		if err = e.spanRulesTx(tx, Command{ID: root, RootID: root, Span: &TaskSpan{Start: m[root].StartAt, End: m[root].EndAt}}, m); err != nil {
			return "", err
		}
	}
	if err = revisionTx(tx); err != nil {
		return "", err
	}
	if err = tx.Commit(); err == nil {
		e.lastDay = ""
		e.signal()
	}
	return root, err
}

type BranchLine struct {
	Title string `json:"title"`
	Depth int    `json:"depth"`
}

func (e *Engine) SplitTask(c Command, lines []BranchLine) ([]Task, error) {
	if len(lines) == 0 || len(lines) > 200 {
		return nil, fail("VALIDATION_ERROR", "请选择 1–200 个步骤")
	}
	c.Lines = lines
	return e.mutate(c, "split", func(m map[string]Task, now int64) error {
		return e.addLines(m, c, now)
	})
}
func (e *Engine) addLines(m map[string]Task, c Command, now int64) error {
	lines := c.Lines
	if len(lines) > 200 {
		return fail("VALIDATION_ERROR", "请选择 1–200 个步骤")
	}
	p, ok := m[c.ID]
	if !ok || p.Status == "skipped" {
		return fail("NOT_FOUND", "目标任务不存在")
	}
	stack := []string{p.ID}
	order := 0
	for _, n := range m {
		if val(n.ParentID) == p.ID {
			order = max(order, n.Order+1)
		}
	}
	for i, l := range lines {
		if l.Depth < 0 || l.Depth >= len(stack) || l.Depth >= MaxTaskDepth-1 {
			return fail("VALIDATION_ERROR", fmt.Sprintf("第 %d 行缩进无效", i+1))
		}
		stack = stack[:l.Depth+1]
		parent := stack[l.Depth]
		id := ID()
		t := Task{ID: id, LogicalID: id, RootID: c.RootID, ParentID: &parent, Title: strings.TrimSpace(l.Title), Order: order + i, Status: "pending", FollowParent: true, StartAt: m[parent].StartAt}
		m[id] = t
		stack = append(stack, id)
	}
	e.aggregate(m, now)
	markException(m, c.RootID)
	return nil
}

// Move a group of pending siblings in one transaction, after validating every
// branch against the destination. Preserve relative order even if picked backwards.
func (e *Engine) MoveSiblings(ids []string, parent, beforeID, revision string) error {
	if len(ids) < 2 || len(ids) > 200 || parent == "" {
		return fail("VALIDATION_ERROR", "请选择同级待办和目标父任务")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRow("SELECT value FROM app_meta WHERE key='revision'").Scan(&current); err != nil {
		return err
	}
	if current != revision {
		return fail("CONFLICT", "列表已变化，请重新拖动")
	}
	if err = e.materializeTx(tx, append(append([]string{}, ids...), parent)...); err != nil {
		return err
	}
	trees := map[string]map[string]Task{}
	roots := []string{}
	previous := map[string]Task{}
	get := func(id string) (Task, error) {
		var key string
		if er := tx.QueryRow("SELECT root_id FROM tasks WHERE id=?", id).Scan(&key); er != nil {
			return Task{}, er
		}
		if trees[key] == nil {
			m, er := treeTx(tx, key)
			if er != nil {
				return Task{}, er
			}
			trees[key] = m
			roots = append(roots, key)
			for k, n := range m {
				previous[k] = n
			}
		}
		return trees[key][id], nil
	}
	dest, err := get(parent)
	if err != nil {
		return err
	}
	if dest.Status != "pending" {
		return fail("VALIDATION_ERROR", "请选择未完成的目标父任务")
	}
	seen := map[string]bool{}
	ordered := []Task{}
	for _, id := range ids {
		t, er := get(id)
		if er != nil {
			return er
		}
		if seen[id] || t.Status != "pending" || len(ordered) > 0 && val(t.ParentID) != val(ordered[0].ParentID) {
			return fail("VALIDATION_ERROR", "仅可一起移动同级、未完成的任务")
		}
		seen[id] = true
		if descendants(trees[t.RootID], id)[parent] || beforeID == id {
			return fail("VALIDATION_ERROR", "不能移动到自身或后代")
		}
		ordered = append(ordered, t)
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.Order == b.Order {
			return a.ID < b.ID
		}
		return a.Order < b.Order
	})
	now := e.now().UnixMilli()
	if err = recordChangeTx(tx, "批量移动", roots, nil, now); err != nil {
		return err
	}
	target := trees[dest.RootID]
	var markers []Task
	for _, t := range ordered {
		source := trees[t.RootID]
		if t.SeriesID != nil {
			tomb := t
			tomb.ID = ID()
			tomb.RootID = tomb.ID
			tomb.Status = "skipped"
			tomb.RemindAt = nil
			tomb.Exception = true
			markers = append(markers, tomb)
		}
		branch := descendants(source, t.ID)
		if source[t.ID].RootID != dest.RootID {
			if from, to := val(source[t.RootID].Date), val(target[dest.RootID].Date); from != "" && to != "" && from != to {
				sub := map[string]Task{}
				for k := range branch {
					sub[k] = source[k]
				}
				if err = e.shiftPlan(sub, from, to); err != nil {
					return err
				}
				for k, n := range sub {
					source[k] = n
				}
			}
		}
		for k := range branch {
			n := source[k]
			delete(source, k)
			n.RootID = dest.RootID
			if n.ID == t.ID {
				if n.ParentID == nil {
					if err = moveDescriptionTx(tx, n, now); err != nil {
						return err
					}
					n.Description = nil
					n.Postpone = nil
					n.Color = nil
					n.Date = nil
					n.OriginalDate = nil
					n.SeriesID = nil
					n.RuleID = nil
					n.OccurrenceDate = nil
					n.Exception = false
					n.RemindAt = nil
					n.ReminderTime = nil
					n.ReminderZone = nil
					n.ReminderGeneration = 0
					n.FollowParent = true
				}
				n.ParentID = &parent
			}
			target[k] = n
		}
		reorder(target, t.ID, beforeID)
	}
	for key, m := range trees {
		if len(m) == 0 {
			continue
		}
		e.aggregate(m, now)
		e.inheritPlans(m)
		if err = validateTree(m); err != nil {
			return fail("VALIDATION_ERROR", "移动后最多允许 5 层、201 个节点，请减少选择或调整落点")
		}
		if _, err = e.reconcileCompletionTx(tx, previous, m, key); err != nil {
			return err
		}
		markException(m, key)
		for _, n := range m {
			n.Version++
			if err = putTask(tx, n); err != nil {
				return err
			}
		}
		if err = e.refreshDailyTemplateTx(tx, m); err != nil {
			return err
		}
		if err = syncReminder(tx, m[key], now); err != nil {
			return err
		}
	}
	for _, n := range markers {
		if err = putTask(tx, n); err != nil {
			return err
		}
		if err = e.stopPeriodTx(tx, n); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id=? AND state='pending'", previousIDForMarker(ordered, n)); err != nil {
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
func previousIDForMarker(ordered []Task, t Task) string {
	for _, n := range ordered {
		if n.LogicalID == t.LogicalID {
			return n.ID
		}
	}
	return ""
}
func moveDescriptionTx(tx *sql.Tx, n Task, now int64) error {
	if val(n.Description) == "" {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO task_details(logical_id,description,updated_at) VALUES(?,?,?)
 ON CONFLICT(logical_id) DO UPDATE SET description=excluded.description,version=version+1,updated_at=excluded.updated_at`, n.LogicalID, n.Description, now)
	return err
}
