package todo

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	pinyin "github.com/mozillazg/go-pinyin"
)

type TaskFilter struct {
	Text          string   `json:"text"`
	Tags          []string `json:"tags"`
	Exclude       []string `json:"exclude"`
	Mode          string   `json:"mode"`
	HideCompleted bool     `json:"hideCompleted"`
	Schedule      string   `json:"schedule"`
	Waiting       string   `json:"waiting"`
}

func searchKey(value string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) {
			return -1
		}
		if c >= 0xff01 && c <= 0xff5e {
			c -= 0xfee0
		}
		return unicode.ToLower(c)
	}, value)
}
func textRank(text, term string) int {
	if term == "" {
		return 1
	}
	x := searchKey(text)
	if x == term {
		return 4
	}
	if strings.HasPrefix(x, term) {
		return 3
	}
	if strings.Contains(x, term) {
		return 2
	}
	// Don't transliterate Chinese search terms or index files outside the local data.
	if strings.IndexFunc(term, func(c rune) bool { return c > 127 }) >= 0 {
		return 0
	}
	var initials strings.Builder
	for _, c := range x {
		if choices := pinyin.PinyinDict[int(c)]; len(choices) > 0 {
			initials.WriteByte(choices[0])
		} else {
			initials.WriteRune(c)
		}
	}
	if strings.Contains(initials.String(), term) {
		return 1
	}
	return 0
}
func (f TaskFilter) tagged(t Task) bool {
	if f.Mode == "none" {
		return len(t.TagIDs) == 0
	}
	for _, id := range f.Exclude {
		if contains(t.TagIDs, id) {
			return false
		}
	}
	if len(f.Tags) == 0 {
		return true
	}
	for _, id := range f.Tags {
		if contains(t.TagIDs, id) {
			if f.Mode != "all" {
				return true
			}
		} else if f.Mode == "all" {
			return false
		}
	}
	return f.Mode == "all"
}
func tagNames(db detailReader) (map[string]string, error) {
	rows, err := db.Query("SELECT id,name FROM tags")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var k, v string
		if err = rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		names[k] = v
	}
	return names, rows.Err()
}
func taskRank(t Task, term string, names map[string]string) int {
	rank := textRank(t.Title, term)
	if rank > 0 {
		return rank
	}
	if textRank(val(t.Description), term) > 0 || (t.Details != nil && (textRank(t.Details.Description, term) > 0 || textRank(t.Details.WaitingFor, term) > 0 || textRank(t.Details.SourceURL, term) > 0)) {
		return 1
	}
	for _, id := range t.TagIDs {
		if textRank(names[id], term) > 0 {
			return 1
		}
	}
	return 0
}
func (f TaskFilter) scheduled(t Task, now time.Time) bool {
	switch f.Schedule {
	case "inbox":
		return t.Date == nil
	case "today":
		return t.EndAt != nil && today(time.UnixMilli(*t.EndAt).In(now.Location())) == today(now)
	case "week":
		if t.EndAt == nil {
			return false
		}
		start := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
		end := today(time.UnixMilli(*t.EndAt).In(now.Location()))
		return end >= today(start) && end <= today(start.AddDate(0, 0, 6))
	case "overdue":
		return t.PlannedEnd != nil && *t.PlannedEnd < now.UnixMilli() && t.Status == "pending"
	}
	return true
}
func (e *Engine) filteredList(q Query, result *Snapshot, rootSQL string, args []any) error {
	filter := *q.Filter
	term := searchKey(filter.Text)
	names, err := tagNames(e.db)
	if err != nil {
		return err
	}
	rows, err := e.db.Query(strings.TrimSuffix(rootSQL, " LIMIT ?"), args...)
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
	type match struct {
		id        string
		rank      int
		keys      []string
		projected []Task
	}
	counts := result.Counts
	for _, k := range []string{"total", "done", "matched", "hiddenDate", "hiddenCompleted", "hiddenTag", "hiddenWaiting", "hiddenText", "minutes"} {
		counts[k] = 0
	}
	candidates := make([]match, 0, min(500, len(ids)))
	now := e.localNow()
	filtered := term != "" || len(filter.Tags) > 0 || len(filter.Exclude) > 0 || filter.Mode == "none"
	consume := func(tasks []Task, projected bool) error {
		if e.periodModel {
			tasks = visibleTasks(tasks, e.location())
		}
		if err := attachDetails(e.db, tasks); err != nil {
			return err
		}
		tree := map[string][]Task{}
		index := map[string]Task{}
		var roots []Task
		for _, t := range tasks {
			index[t.ID] = t
			tree[t.RootID] = append(tree[t.RootID], t)
			if t.ParentID == nil {
				roots = append(roots, t)
			}
		}
		for _, root := range roots {
			counts["total"]++
			if root.Status == "completed" {
				counts["done"]++
			}
			if root.Status == "completed" && filter.HideCompleted {
				counts["hiddenCompleted"]++
				continue
			}
			if !filter.scheduled(root, now) {
				counts["hiddenDate"]++
				continue
			}
			found := match{id: root.ID}
			visible := map[string]bool{}
			tagHit, active := false, false
			for _, t := range tree[root.ID] {
				if filter.HideCompleted && t.Status == "completed" {
					continue
				}
				paused := false
				parentEstimate := false
				for cur := t; cur.ID != ""; cur = index[val(cur.ParentID)] {
					if cur.Details != nil {
						if cur.Details.WaitingFor != "" && (cur.Details.FollowUp == "" || cur.Details.FollowUp > result.Today) {
							paused = true
						}
						if cur.ID != t.ID && cur.Details.Estimate > 0 {
							parentEstimate = true
						}
					}
					if cur.ParentID == nil {
						break
					}
				}
				if filter.Waiting == "active" && paused || filter.Waiting == "waiting" && !paused {
					continue
				}
				active = true
				if !filter.tagged(t) {
					continue
				}
				tagHit = true
				score := taskRank(t, term, names)
				if score == 0 {
					continue
				}
				found.rank = max(found.rank, score)
				if t.Status == "pending" && t.Details != nil && !parentEstimate {
					counts["minutes"] += t.Details.Estimate
				}
				if filtered || filter.Waiting != "" {
					for cur := t; cur.ID != "" && !visible[cur.ID]; cur = index[val(cur.ParentID)] {
						visible[cur.ID] = true
						found.keys = append(found.keys, cur.ID)
						if cur.ParentID == nil {
							break
						}
					}
				}
			}
			if found.rank == 0 {
				switch {
				case !active:
					counts["hiddenWaiting"]++
				case !tagHit:
					counts["hiddenTag"]++
				default:
					counts["hiddenText"]++
				}
				continue
			}
			if projected {
				found.projected = tree[root.ID]
			}
			candidates = append(candidates, found)
		}
		return nil
	}
	// Keep only IDs for non-page hits. Large inboxes are scanned in bounded batches,
	// never decoded into the WebView before filtering.
	for i := 0; i < len(ids); i += 300 {
		part, _ := json.Marshal(ids[i:min(i+300, len(ids))])
		rs, er := e.db.Query("SELECT "+columns+" FROM tasks WHERE root_id IN (SELECT value FROM json_each(?)) ORDER BY sort_order,id", string(part))
		if er != nil {
			return er
		}
		ts, er := readTasks(rs)
		if er != nil {
			return er
		}
		if er = consume(ts, false); er != nil {
			return er
		}
	}
	if q.View == "day" && e.periodModel {
		extra, _, er := e.projectRange(q.Date, q.Date, int(^uint(0)>>1))
		if er != nil {
			return er
		}
		if er = consume(extra, true); er != nil {
			return er
		}
	}
	if term != "" {
		sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].rank > candidates[j].rank })
	}
	counts["matched"] = len(candidates)
	result.Truncated = len(candidates) > q.Limit
	var chosen []string
	result.Ranks = map[string]int{}
	for _, item := range candidates[:min(q.Limit, len(candidates))] {
		if item.projected != nil {
			result.Tasks = append(result.Tasks, item.projected...)
		} else {
			chosen = append(chosen, item.id)
		}
		result.Matches = append(result.Matches, item.keys...)
		if term != "" {
			result.Ranks[item.id] = item.rank
		}
	}
	if len(chosen) > 0 {
		data, _ := json.Marshal(chosen)
		rs, er := e.db.Query("SELECT "+columns+" FROM tasks WHERE root_id IN (SELECT value FROM json_each(?)) ORDER BY sort_order,id", string(data))
		if er != nil {
			return er
		}
		ts, er := readTasks(rs)
		if er != nil {
			return er
		}
		if e.periodModel {
			ts = visibleTasks(ts, e.location())
		}
		result.Tasks = append(result.Tasks, ts...)
	}
	return nil
}

type SearchResult struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	RootID  string `json:"rootId"`
	Title   string `json:"title"`
	Day     string `json:"day"`
	Context string `json:"context"`
	Snippet string `json:"snippet"`
	Score   int    `json:"score"`
}

func searchSnippet(content, term string) string {
	line := strings.Join(strings.Fields(content), " ")
	at := strings.Index(strings.ToLower(line), term)
	start := 0
	if at > 0 {
		start = max(0, len([]rune(line[:at]))-20)
	}
	runes := []rune(line)
	return string(runes[start:min(start+100, len(runes))])
}
func (e *Engine) GlobalSearch(text string, offset int) ([]SearchResult, error) {
	term := searchKey(text)
	hits := []SearchResult{}
	if term == "" || offset < 0 {
		return hits, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	names, err := tagNames(e.db)
	if err != nil {
		return nil, err
	}
	// Limit retained results per relevance bucket even when content is large.
	buckets := [5][]SearchResult{}
	add := func(hit SearchResult) {
		if len(buckets[hit.Score]) < offset+51 {
			buckets[hit.Score] = append(buckets[hit.Score], hit)
		}
	}
	rows, err := e.db.Query(`SELECT t.id,t.root_id,t.title,coalesce(r.planned_date,''),coalesce(p.title,''),coalesce(nullif(t.description,''),d.description,''),t.tags_json
 FROM tasks t JOIN tasks r ON r.id=t.root_id LEFT JOIN tasks p ON p.id=t.parent_id
 LEFT JOIN task_details d ON t.logical_id=d.logical_id WHERE r.status!='skipped' ORDER BY t.updated_at DESC,t.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h SearchResult
		var tags, desc string
		if err = rows.Scan(&h.ID, &h.RootID, &h.Title, &h.Day, &h.Context, &desc, &tags); err != nil {
			rows.Close()
			return nil, err
		}
		t := Task{Title: h.Title, Description: &desc}
		if err = json.Unmarshal([]byte(tags), &t.TagIDs); err != nil {
			rows.Close()
			return nil, err
		}
		h.Score = taskRank(t, term, names)
		if h.Score == 0 {
			continue
		}
		h.Kind = "任务"
		if h.Context != "" {
			h.Kind = "子任务"
		}
		h.Snippet = searchSnippet(desc, term)
		add(h)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	rows, err = e.db.Query("SELECT id,title,content,created_at FROM notes ORDER BY updated_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h SearchResult
		var body string
		var at int64
		if err = rows.Scan(&h.ID, &h.Title, &body, &at); err != nil {
			return nil, err
		}
		h.Score = textRank(h.Title, term)
		if h.Score == 0 && textRank(body, term) > 0 {
			h.Score = 1
		}
		if h.Score > 0 {
			h.Kind = "笔记"
			h.Day = today(time.UnixMilli(at).In(e.location()))
			h.Snippet = searchSnippet(body, term)
			add(h)
		}
	}
	for i := 4; i > 0; i-- {
		hits = append(hits, buckets[i]...)
	}
	return hits[min(offset, len(hits)):min(len(hits), offset+51)], rows.Err()
}

// Include waiting tasks even when there is no occurrence today. A logical
// task spanning several days should offer just one place to follow up.
func (e *Engine) dueFollowUps(day string) ([]SearchResult, error) {
	rows, err := e.db.Query(`WITH due AS (
 SELECT t.id,t.root_id,t.title,t.status,d.follow_up,d.waiting_for,coalesce(p.title,'') AS parent_title,
 row_number() OVER (PARTITION BY d.logical_id ORDER BY r.planned_date DESC,t.updated_at DESC,t.id) AS n
 FROM task_details AS d JOIN tasks t ON t.logical_id=d.logical_id
 JOIN tasks r ON r.id=t.root_id LEFT JOIN tasks p ON p.id=t.parent_id
 WHERE d.follow_up<>'' AND d.follow_up<=? AND d.waiting_for<>''
 AND (r.planned_date IS NULL OR r.planned_date<=?) AND r.status<>'skipped'
 AND NOT EXISTS(SELECT 1 FROM repeat_series s WHERE s.id=r.series_id AND s.stopped_from<=?))
 SELECT id,root_id,title,follow_up,waiting_for,parent_title FROM due WHERE n=1 AND status='pending' ORDER BY follow_up,title,id`, day, day, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []SearchResult
	for rows.Next() {
		var x SearchResult
		if err = rows.Scan(&x.ID, &x.RootID, &x.Title, &x.Day, &x.Snippet, &x.Context); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
