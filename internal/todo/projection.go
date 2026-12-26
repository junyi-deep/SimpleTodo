package todo

import (
	"database/sql"
	"encoding/base64"
	"strings"
	"time"
)

// A dated view has a stable handle, distinct from the logical task and usable
// by the same commands as an existing SQLite row. Never trust a handle alone:
// reconstruct the active rule inside the transaction before accepting a write.
func occurrenceID(day, rule, key string) string {
	enc := base64.RawURLEncoding
	return "~" + day + "~" + enc.EncodeToString([]byte(rule)) + "~" + enc.EncodeToString([]byte(key))
}
func parseOccurrence(id string) (day, rule, key string) {
	if !strings.HasPrefix(id, "~") {
		return
	}
	parts := strings.Split(id, "~")
	if len(parts) != 4 {
		return
	}
	r, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return
	}
	k, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return
	}
	return parts[1], string(r), string(k)
}

func (e *Engine) projectRange(first, last string, limit int) ([]Task, bool, error) {
	rows, err := e.db.Query(`SELECT series_id,occurrence_date,planned_date FROM tasks
 WHERE parent_id IS NULL AND series_id IS NOT NULL AND
 (occurrence_date BETWEEN ? AND ? OR planned_date BETWEEN ? AND ?)`, first, last, first, last)
	if err != nil {
		return nil, false, err
	}
	type slot struct{ series, date string }
	occupied := map[slot]bool{}
	for rows.Next() {
		var series, date string
		var moved *string
		if err = rows.Scan(&series, &date, &moved); err != nil {
			rows.Close()
			return nil, false, err
		}
		occupied[slot{series, date}] = true
		occupied[slot{series, val(moved)}] = true
	}
	if err = rows.Close(); err != nil {
		return nil, false, err
	}
	rows, err = e.db.Query("SELECT "+ruleColumns+` FROM repeat_rules
 WHERE effective_from<=? AND (effective_to IS NULL OR effective_to>=?)
 AND NOT EXISTS (SELECT 1 FROM repeat_series s WHERE s.id=series_id AND s.stopped_from IS NOT NULL AND s.stopped_from<=?)
 ORDER BY effective_from,id`, last, first, first)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	rules := []Rule{}
	for rows.Next() {
		r, er := ruleScan(rows)
		if er != nil {
			return nil, false, er
		}
		rules = append(rules, r)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	// A stop can fall inside a multi-day query.
	stops := map[string]string{}
	if first != last {
		rs, er := e.db.Query("SELECT id,stopped_from FROM repeat_series WHERE stopped_from BETWEEN ? AND ?", first, last)
		if er != nil {
			return nil, false, er
		}
		defer rs.Close()
		for rs.Next() {
			var id, day string
			if er = rs.Scan(&id, &day); er != nil {
				return nil, false, er
			}
			stops[id] = day
		}
		if er = rs.Err(); er != nil {
			return nil, false, er
		}
	}
	start, _ := time.Parse(time.DateOnly, first)
	end, _ := time.Parse(time.DateOnly, last)
	var out []Task
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		for _, r := range rules {
			pos := slot{r.SeriesID, date}
			if occupied[pos] || stops[r.SeriesID] != "" && stops[r.SeriesID] <= date || !ruleMatches(r, d) {
				continue
			}
			if limit <= 0 {
				return out, true, nil
			}
			tree := cloneTree(r.Template, date, r.SeriesID, r.ID, e.now().UnixMilli(), false, e.location(), true, true)
			e.inheritPlans(tree)
			out = append(out, sortedTree(tree)...)
			occupied[pos] = true
			limit--
		}
	}
	return out, false, nil
}

func (e *Engine) materializeTx(tx *sql.Tx, ids ...string) error {
	if !e.periodModel {
		return nil
	}
	for _, id := range ids {
		day, rule, key := parseOccurrence(id)
		if key == "" {
			continue
		}
		var present bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM tasks WHERE id=?)", id).Scan(&present); err != nil {
			return err
		}
		if present {
			continue
		}
		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return fail("VALIDATION_ERROR", "无效任务日期")
		}
		r, err := ruleScan(tx.QueryRow("SELECT "+ruleColumns+` FROM repeat_rules WHERE id=?
  AND NOT EXISTS(SELECT 1 FROM repeat_series s WHERE s.id=series_id AND stopped_from<=?)
  AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.series_id=repeat_rules.series_id AND t.parent_id IS NULL AND (t.occurrence_date=? OR t.planned_date=?))`, rule, day, day, day))
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err != nil || !ruleMatches(r, d) {
			return fail("CONFLICT", "任务时间已变化，请刷新后重试")
		}
		tree := cloneTree(r.Template, day, r.SeriesID, r.ID, e.now().UnixMilli(), false, e.location(), true, true)
		e.inheritPlans(tree)
		if _, ok := tree[id]; !ok {
			return fail("CONFLICT", "任务已变化，请刷新后重试")
		}
		if err = validateTree(tree); err != nil {
			return err
		}
		var root Task
		for _, t := range tree {
			if err = putTask(tx, t); err != nil {
				return err
			}
			if t.ParentID == nil {
				root = t
			}
		}
		// Independent steps can have their own reminders. Insert every
		// sibling before resolving the tree, regardless of Go map order.
		if err = syncReminder(tx, root, e.now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// Count leaf work before applying date filters. A future step must not make
// an unfinished project look 100% complete.
func visibleTasks(tasks []Task, loc *time.Location) []Task {
	children := map[string][]Task{}
	var roots []Task
	for _, t := range tasks {
		if t.ParentID == nil {
			roots = append(roots, t)
		} else {
			children[*t.ParentID] = append(children[*t.ParentID], t)
		}
	}
	out := make([]Task, 0, len(tasks))
	var walk func(Task, string, bool) Progress
	walk = func(t Task, day string, parentVisible bool) Progress {
		visible := parentVisible && (t.Status == "completed" || activeOnDay(t, day, loc))
		index := len(out)
		if visible {
			out = append(out, t)
		}
		p := Progress{}
		for _, child := range children[t.ID] {
			if !countsTowardCompletion(child, day, loc) {
				continue
			}
			sub := walk(child, day, visible)
			p.Total += sub.Total
			p.Done += sub.Done
			p.Hidden += sub.Hidden
		}
		if p.Total == 0 {
			p.Total = 1
			if t.Status == "completed" {
				p.Done = 1
			}
			if !visible {
				p.Hidden = 1
			}
			return p
		}
		if visible {
			out[index].Progress = &p
		}
		return p
	}
	for _, r := range roots {
		date := val(r.Date)
		if r.Exception && date != val(r.OccurrenceDate) {
			date = ""
		}
		walk(r, date, true)
	}
	return out
}
