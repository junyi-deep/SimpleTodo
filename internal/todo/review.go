package todo

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type ReviewQuery struct {
	From     string   `json:"from"`
	Until    string   `json:"until"`
	Period   string   `json:"period"`
	Basis    string   `json:"basis"` // planned, created or completed
	Daily    bool     `json:"daily"`
	Children bool     `json:"children"`
	Status   string   `json:"status"`
	Tags     []string `json:"tags"`
	Search   string   `json:"search"`
	Drill    string   `json:"drill"`
	Value    string   `json:"value"`
	Offset   int      `json:"offset"`
	Rows     bool     `json:"rows"`
}

type ReviewRow struct {
	ID                                            string   `json:"id"`
	RootID                                        string   `json:"rootId"`
	LogicalID                                     string   `json:"logicalId"`
	Title                                         string   `json:"title"`
	Child                                         bool     `json:"child"`
	Date                                          string   `json:"date"`
	Created                                       string   `json:"created"`
	Completed                                     string   `json:"completed"`
	Deadline                                      string   `json:"deadline"`
	TagIDs                                        []string `json:"tagIds"`
	Age                                           int      `json:"age"`
	Stale                                         bool     `json:"stale"`
	Delayed                                       bool     `json:"delayed"`
	Late                                          bool     `json:"late"`
	Minutes                                       int      `json:"minutes"`
	Seconds                                       int      `json:"seconds"`
	createdAt, completedAt, deadlineAt, updatedAt int64
	hasChildren                                   bool
}

type ReviewPeriod struct {
	From     string `json:"from"`
	Until    string `json:"until"`
	Added    int    `json:"added"`
	Finished int    `json:"finished"`
}

type ReviewResult struct {
	Current    ReviewPeriod   `json:"current"`
	Previous   ReviewPeriod   `json:"previous"`
	Total      int            `json:"total"`
	Done       int            `json:"done"`
	Days       map[string]int `json:"days"`
	Tags       map[string]int `json:"tags"`
	Indicators map[string]int `json:"indicators"`
	Minutes    int            `json:"minutes"`
	Seconds    int            `json:"seconds"`
	Matches    int            `json:"matches"`
	Rows       []ReviewRow    `json:"rows"`
}

const reviewPageSize = 50

type reviewDates struct {
	start, end, previous, previousEnd time.Time // end is exclusive
}

func (e *Engine) reviewDates(q ReviewQuery) (reviewDates, error) {
	loc := e.location()
	if q.Until == "" {
		q.Until = today(e.localNow())
	}
	if q.From == "" {
		q.From = q.Until[:min(len(q.Until), 4)] + "-01-01"
	}
	if validateDate(&q.From) != nil || validateDate(&q.Until) != nil || q.From > q.Until || q.Offset < 0 {
		return reviewDates{}, fail("VALIDATION_ERROR", "请选择有效的日期范围")
	}
	a, _ := time.Parse(time.DateOnly, q.From)
	b, _ := time.Parse(time.DateOnly, q.Until)
	days := int(b.Sub(a)/(24*time.Hour)) + 1
	start, _ := time.ParseInLocation(time.DateOnly, q.From, loc)
	previous := start.AddDate(0, 0, -days)
	// Compare an in-progress week to the same weekdays, never the weekend
	// immediately preceding Monday. Quarter/year shortcuts also compare the
	// same elapsed number of calendar days from the previous period's start.
	if q.Until == today(e.localNow()) {
		switch q.Period {
		case "本周":
			if start.Weekday() == time.Monday && days <= 7 {
				previous = start.AddDate(0, 0, -7)
			}
		case "本月":
			if start.Day() == 1 && days <= 31 {
				previous = start.AddDate(0, -1, 0)
			}
		case "本季度":
			if start.Day() == 1 && (start.Month()-1)%3 == 0 && days <= 92 {
				previous = start.AddDate(0, -3, 0)
			}
		case "本年":
			if start.YearDay() == 1 && days <= 366 {
				previous = start.AddDate(-1, 0, 0)
			}
		}
	}
	if previous.AddDate(0, 0, days).After(start) {
		previous = start.AddDate(0, 0, -days)
	}
	return reviewDates{start, start.AddDate(0, 0, days), previous, previous.AddDate(0, 0, days)}, nil
}

func calendarDays(a, b string) int {
	start, _ := time.Parse(time.DateOnly, a)
	end, _ := time.Parse(time.DateOnly, b)
	return int(end.Sub(start) / (24 * time.Hour))
}

func (r ReviewRow) indicators() []string {
	keys := []string{}
	if r.Deadline == "" {
		keys = append(keys, "open")
	}
	if r.Completed != "" {
		keys = append(keys, "completed")
		if r.Deadline != "" {
			if r.Late {
				keys = append(keys, "late")
			} else {
				keys = append(keys, "onTime")
			}
		}
	} else {
		keys = append(keys, "pending")
		switch {
		case r.Age >= 30:
			keys = append(keys, "old")
		case r.Age >= 7:
			keys = append(keys, "week")
		default:
			keys = append(keys, "fresh")
		}
		if r.Stale {
			keys = append(keys, "stale")
		}
		if r.Delayed {
			keys = append(keys, "delayed")
		}
	}
	return keys
}

func (r ReviewRow) matches(q ReviewQuery) bool {
	switch q.Drill {
	case "tag":
		return contains(r.TagIDs, q.Value)
	case "indicator":
		return contains(r.indicators(), q.Value)
	case "day":
		return r.Completed == q.Value
	}
	return true
}

func (r ReviewRow) dateFor(basis string) string {
	switch basis {
	case "created":
		return r.Created
	case "completed":
		return r.Completed
	}
	return r.Date
}

func (r ReviewRow) statusMatches(status string) bool {
	return status == "" || status == "all" || (r.Completed != "") == (status == "completed")
}

// The three indexed reads serve different purposes: membership on the
// planning axis, creation flow, and actual completions. Never infer the last
// one from a plan date: it may fall in a different month or time zone.
func (e *Engine) reviewRead(q ReviewQuery, d reviewDates, basis string, visit func(ReviewRow)) error {
	loc := e.location()
	cols := `t.id,t.root_id,t.logical_id,t.title,t.parent_id IS NOT NULL,coalesce(r.planned_date,''),t.created_at,t.updated_at,
    coalesce(t.completed_at,0),coalesce(t.planned_end,0),t.tags_json,t.starts_at,coalesce(t.ends_at,0),
    coalesce(x.estimate_minutes,0),
    EXISTS(SELECT 1 FROM tasks ch WHERE ch.parent_id=t.id),
    EXISTS(SELECT 1 FROM task_plan_history h WHERE h.logical_id=t.logical_id AND h.changed_at<? AND h.action='auto' AND (h.previous_end IS NULL OR h.previous_end<h.current_end) LIMIT 1 OFFSET 1)`
	join := ` FROM tasks t JOIN tasks r ON r.id=t.root_id LEFT JOIN task_details x ON x.logical_id=t.logical_id `
	filter := `r.parent_id IS NULL AND r.status!='skipped' AND t.status!='skipped'`
	if !q.Children {
		filter += ` AND t.parent_id IS NULL`
	}
	search := strings.TrimSpace(q.Search)
	if search != "" {
		filter += ` AND instr(lower(t.title||' '||coalesce(t.description,'')||' '||coalesce(x.description,'')),lower(?))>0`
	}
	var args []any
	var expr string
	switch basis {
	case "created", "completed":
		expr = "t." + basis + "_at>=? AND t." + basis + "_at<?"
		args = []any{d.previous.UnixMilli(), d.end.UnixMilli()}
	default:
		expr = "r.planned_date>=? AND r.planned_date<?"
		args = []any{today(d.start), today(d.end)}
	}
	args = append([]any{d.end.UnixMilli()}, args...)
	if search != "" {
		args = append(args, search)
	}
	rs, err := e.db.Query("SELECT "+cols+join+" WHERE "+expr+" AND "+filter, args...)
	if err != nil {
		return err
	}
	defer rs.Close()
	day := func(ms int64) string {
		if ms <= 0 {
			return ""
		}
		return today(time.UnixMilli(ms).In(loc))
	}
	for rs.Next() {
		var r ReviewRow
		var tags string
		var start, end int64
		if err = rs.Scan(&r.ID, &r.RootID, &r.LogicalID, &r.Title, &r.Child, &r.Date, &r.createdAt, &r.updatedAt, &r.completedAt, &r.deadlineAt, &tags, &start, &end, &r.Minutes, &r.hasChildren, &r.Delayed); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(tags), &r.TagIDs); err != nil {
			return err
		}
		if len(q.Tags) > 0 {
			matched := false
			for _, id := range q.Tags {
				if contains(r.TagIDs, id) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if r.LogicalID == "" {
			r.LogicalID = r.ID
		}
		if basis == "planned" && r.Child && (r.Date < day(start) || end != 0 && r.Date > day(end) && (r.completedAt == 0 || r.completedAt >= d.end.UnixMilli())) {
			continue
		}

		r.Created = day(r.createdAt)
		r.Completed = day(r.completedAt)
		r.Deadline = day(r.deadlineAt)
		if r.completedAt >= d.end.UnixMilli() {
			r.Completed = ""
			r.completedAt = 0
		}
		r.Late = r.deadlineAt > 0 && r.completedAt > r.deadlineAt
		r.Age = max(0, calendarDays(r.Created, today(d.end))-1)
		r.Stale = r.updatedAt < d.end.AddDate(0, 0, -14).UnixMilli()
		visit(r)
	}
	return rs.Err()
}

// For the task count keep the last snapshot as of the selected end. A child
// carried forward after completion can occur in multiple snapshots with the
// same completed_at. Count that completion event just once.
func keepReviewRow(m map[string]ReviewRow, r ReviewRow, key string, cutoff string) {
	old, ok := m[key]
	if !ok || (r.Date < cutoff && old.Date >= cutoff) || (r.Date < cutoff) == (old.Date < cutoff) &&
		((r.Date < cutoff && r.Date > old.Date) || (r.Date >= cutoff && r.Date < old.Date) || r.Date == old.Date && (r.updatedAt > old.updatedAt || r.updatedAt == old.updatedAt && r.ID > old.ID)) {
		m[key] = r
	}
}

// Aggregate time only once per logical task even when the report shows every
// task-day. Unlisted descendants roll into their visible ancestor. A parent
// estimate takes precedence over its children's estimates.
func (e *Engine) reviewEffort(d reviewDates, selected map[string]ReviewRow) (map[string][2]int, error) {
	totals := map[string][2]int{}
	if len(selected) == 0 {
		return totals, nil
	}
	// The membership query already returned estimates for all visible rows.
	// Only trees containing children need a second lookup. Bind the exact
	// selected root snapshots, never a newly reparented task in a later month.
	roots := map[string]bool{}
	for id, r := range selected {
		if r.Child || r.hasChildren {
			roots[r.RootID] = true
		} else if r.Minutes > 0 {
			totals[id] = [2]int{r.Minutes, 0}
		}
	}
	if len(roots) > 0 {
		if err := e.reviewFamilyMinutes(roots, selected, totals); err != nil {
			return nil, err
		}
	}
	rows, err := e.db.Query(`WITH RECURSIVE lineage(session,id,parent_id,logical_id,seconds,depth) AS (
 SELECT f.id,t.id,t.parent_id,t.logical_id,f.net_seconds,1 FROM focus_sessions f JOIN tasks t ON f.task_id=t.id
 WHERE f.state IN ('completed','stopped') AND f.is_break=0 AND f.started_at>=? AND f.started_at<?
 UNION ALL SELECT l.session,t.id,t.parent_id,t.logical_id,l.seconds,l.depth+1 FROM lineage l JOIN tasks t ON l.parent_id=t.id WHERE l.depth<16)
 SELECT session,logical_id,seconds FROM lineage ORDER BY depth`, d.start.UnixMilli(), d.end.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var sid, id string
		var seconds int
		if err = rows.Scan(&sid, &id, &seconds); err != nil {
			return nil, err
		}
		if _, ok := selected[id]; ok && !seen[sid] {
			seen[sid] = true
			v := totals[id]
			v[1] += seconds
			totals[id] = v
		}
	}
	return totals, rows.Err()
}

// A hidden child's estimate rolls up to its nearest selected ancestor. A
// budget on that ancestor (or a hidden intermediate step) already covers it.
func (e *Engine) reviewFamilyMinutes(roots map[string]bool, selected map[string]ReviewRow, totals map[string][2]int) error {
	ids := make([]string, 0, len(roots))
	for id := range roots {
		ids = append(ids, id)
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := e.db.Query(`SELECT t.id,coalesce(t.parent_id,''),t.logical_id,coalesce(x.estimate_minutes,0),coalesce(r.planned_date,'')
 FROM tasks t JOIN tasks r ON t.root_id=r.id LEFT JOIN task_details x ON x.logical_id=t.logical_id
 WHERE t.root_id IN (SELECT value FROM json_each(?)) AND t.status!='skipped'`, string(raw))
	if err != nil {
		return err
	}
	defer rows.Close()
	type node struct {
		parent, logical, day string
		minutes              int
	}
	byID := map[string]node{}
	latest := map[string]string{}
	for rows.Next() {
		var id string
		var n node
		if err = rows.Scan(&id, &n.parent, &n.logical, &n.minutes, &n.day); err != nil {
			return err
		}
		byID[id] = n
		prev := latest[n.logical]
		if prev == "" || byID[prev].day < n.day || byID[prev].day == n.day && prev < id {
			latest[n.logical] = id
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for logical, id := range latest {
		if item, ok := selected[logical]; ok {
			id = item.ID
		}
		n := byID[id]
		if n.minutes == 0 {
			continue
		}
		owner := ""
		for key, depth := id, 0; key != "" && depth < 16; depth++ {
			c := byID[key]
			_, included := selected[c.logical]
			if depth > 0 && c.minutes > 0 && (included || owner == "") {
				owner = ""
				break
			}
			if owner == "" && included {
				owner = c.logical
			}
			key = c.parent
		}
		if owner != "" {
			v := totals[owner]
			v[0] += n.minutes
			totals[owner] = v
		}
	}
	return nil
}

func (e *Engine) ReviewReport(q ReviewQuery) (ReviewResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reviewReport(q, nil)
}

func (e *Engine) reviewReport(q ReviewQuery, all *[]ReviewRow) (ReviewResult, error) {
	out := ReviewResult{Rows: []ReviewRow{}, Days: map[string]int{}, Tags: map[string]int{}, Indicators: map[string]int{}}
	d, err := e.reviewDates(q)
	if err != nil {
		return out, err
	}
	out.Current = ReviewPeriod{From: today(d.start), Until: today(d.end.AddDate(0, 0, -1))}
	out.Previous = ReviewPeriod{From: today(d.previous), Until: today(d.previousEnd.AddDate(0, 0, -1))}
	if !contains([]string{"created", "completed", "planned"}, q.Basis) {
		q.Basis = "planned"
	}
	chosen := q.Basis
	if q.Drill == "day" {
		chosen = "completed"
	}
	pool := map[string]ReviewRow{}
	for _, basis := range []string{"created", "completed", "planned"} {
		if basis == "planned" && chosen != basis {
			continue
		}
		current := map[string]ReviewRow{}
		previous := map[string]ReviewRow{}
		err = e.reviewRead(q, d, basis, func(r ReviewRow) {
			date := r.dateFor(basis)
			key := r.LogicalID
			m, cutoff := current, today(d.end)
			if date < out.Current.From {
				if date > out.Previous.Until {
					return
				}
				m, cutoff = previous, today(d.previousEnd)
				if r.Completed >= cutoff {
					r.Completed = ""
					r.completedAt = 0
				}
			}
			if basis == "completed" {
				if q.Daily {
					key += fmt.Sprintf(":%d", r.completedAt)
				} else if prev, seen := m[key]; seen && prev.completedAt != r.completedAt {
					// When a later plan was checked off early, the most recent
					// actual completion may belong to an earlier plan date.
					if r.completedAt > prev.completedAt {
						m[key] = r
					}
					return
				}
			}
			if basis == "planned" && q.Daily {
				key = r.ID
			}
			keepReviewRow(m, r, key, cutoff)
		})
		if err != nil {
			return out, err
		}
		if basis == chosen {
			pool = current
		}
		for i, bucket := range []map[string]ReviewRow{current, previous} {
			period := &out.Current
			if i == 1 {
				period = &out.Previous
			}
			for _, r := range bucket {
				if !r.statusMatches(q.Status) {
					continue
				}
				switch basis {
				case "created":
					period.Added++
				case "completed":
					period.Finished++
					if i == 0 {
						out.Days[r.Completed]++
					}
				}
			}
		}
	}
	selected := map[string]ReviewRow{}
	var list []ReviewRow
	if q.Rows || all != nil {
		list = make([]ReviewRow, 0, min(len(pool), 1024))
	}
	for _, r := range pool {
		if !r.statusMatches(q.Status) {
			continue
		}
		out.Total++
		if r.Completed != "" {
			out.Done++
		}
		for _, tag := range r.TagIDs {
			out.Tags[tag]++
		}
		for _, key := range r.indicators() {
			out.Indicators[key]++
		}
		if r.matches(q) {
			out.Matches++
			if q.Rows || all != nil {
				list = append(list, r)
			}
			keepReviewRow(selected, r, r.LogicalID, today(d.end))
		}
	}

	effort, err := e.reviewEffort(d, selected)
	if err != nil {
		return out, err
	}
	for _, v := range effort {
		out.Minutes += v[0]
		out.Seconds += v[1]
	}
	if q.Rows || all != nil {
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a.dateFor(chosen) != b.dateFor(chosen) {
				return a.dateFor(chosen) > b.dateFor(chosen)
			}
			if a.createdAt != b.createdAt {
				return a.createdAt > b.createdAt
			}
			return a.ID < b.ID
		})
		for i, r := range list {
			if selected[r.LogicalID].ID == r.ID {
				list[i].Minutes = effort[r.LogicalID][0]
				list[i].Seconds = effort[r.LogicalID][1]
			} else {
				list[i].Minutes = 0
			}
		}
		if all != nil {
			*all = list
		}
		if q.Offset < len(list) {
			out.Rows = list[q.Offset:min(q.Offset+reviewPageSize, len(list))]
		}
	}
	return out, nil
}

func (e *Engine) ReviewDraft(q ReviewQuery) (Note, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var list []ReviewRow
	result, err := e.reviewReport(q, &list)
	if err != nil {
		return Note{}, err
	}
	period := result.Current
	title := fmt.Sprintf("工作复盘 · %s — %s", period.From, period.Until)
	var body strings.Builder
	fmt.Fprintf(&body, "## %s\n\n共 %d 项，预计 %d 分钟，实际专注 %d 分钟。\n", title, len(list), result.Minutes, result.Seconds/60)
	next := "下周行动"
	switch q.Period {
	case "本季度", "上季度":
		next = "下季度行动"
	case "本年", "去年":
		next = "下一年度行动"
	case "本月":
		next = "下月行动"
	}
	for _, section := range []string{"成果", "结转", next} {
		fmt.Fprintf(&body, "\n### %s\n\n", section)
		n := 0
		for _, r := range list {
			if (r.Completed != "") != (section == "成果") {
				continue
			}
			date := r.Date
			if r.Completed != "" {
				date = r.Completed
			}
			if date == "" {
				date = r.Created
			}
			marker := "-"
			if section == next {
				marker = "- [ ]"
				date = "跟进 " + date
			}
			fmt.Fprintf(&body, "%s %s · %s [[任务:%s]]\n", marker, date, r.Title, r.LogicalID)
			if body.Len() > 1000000 {
				return Note{}, fail("VALIDATION_ERROR", "报告超过 1 MB，请缩小统计范围")
			}
			n++
		}
		if n == 0 {
			body.WriteString("- 暂无\n")
		}
	}
	return Note{Title: title, Content: body.String()}, nil
}
