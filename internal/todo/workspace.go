package todo

import (
	"database/sql"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

func sameTaskContent(a, b Task) bool {
	return a.Title == b.Title && val(a.Description) == val(b.Description) && a.StartAt == b.StartAt && val(a.PlannedEnd) == val(b.PlannedEnd) && a.FollowParent == b.FollowParent && val(a.Postpone) == val(b.Postpone) && reflect.DeepEqual(a.TagIDs, b.TagIDs) && val(a.RemindAt) == val(b.RemindAt)
}

type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Order int    `json:"order"`
	Color string `json:"color"`
}

const defaultTagColor = "#64748b"

var tagColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func tagColor(color string) string {
	if color == "" {
		return defaultTagColor
	}
	return strings.ToLower(color)
}

func (e *Engine) Tags() ([]Tag, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return readTags(e.db)
}

func readTags(db detailReader) ([]Tag, error) {
	rows, err := db.Query("SELECT id,name,sort_order,color FROM tags ORDER BY sort_order,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var t Tag
		if err = rows.Scan(&t.ID, &t.Name, &t.Order, &t.Color); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (e *Engine) SaveTags(tags []Tag) error {
	return e.saveTags(tags, nil)
}

// Updating the whole catalog from an old window must never delete a tag
// created by another window. Compare just the catalog, not unrelated tasks.
func (e *Engine) SaveTagsIfCurrent(tags, expected []Tag) error {
	if expected == nil {
		return fail("VALIDATION_ERROR", "请先读取标签列表")
	}
	return e.saveTags(tags, expected)
}

func (e *Engine) saveTags(tags, expected []Tag) error {
	if len(tags) > 200 {
		return fail("VALIDATION_ERROR", "最多200个标签")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, er := readTags(tx)
	if er != nil {
		return er
	}
	if expected != nil && !slices.Equal(current, expected) {
		return fail("CONFLICT", "标签已在其他窗口更改，请先重新加载标签")
	}
	names := map[string]bool{}
	updatedNames := map[string]string{}
	for _, t := range tags {
		if t.Color != "" && !tagColorPattern.MatchString(t.Color) {
			return fail("VALIDATION_ERROR", "标签颜色须为六位十六进制颜色")
		}
		name := strings.TrimSpace(t.Name)
		if name == "" || len([]rune(name)) > 40 || names[name] {
			return fail("VALIDATION_ERROR", "标签名称须为1—40字且不能重复")
		}
		names[name] = true
	}
	if _, err = tx.Exec("UPDATE tags SET name=?||id", ID()); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i, t := range tags {
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" || len([]rune(t.Name)) > 40 || seen[t.ID] {
			return fail("VALIDATION_ERROR", "标签名称须为1—40字且不能重复")
		}
		if t.ID == "" {
			t.ID = ID()
		}
		seen[t.ID] = true
		updatedNames[t.ID] = t.Name
		if t.Color == "" {
			_ = tx.QueryRow("SELECT color FROM tags WHERE id=?", t.ID).Scan(&t.Color)
		}
		if _, err = tx.Exec("INSERT INTO tags(id,name,sort_order,color) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,sort_order=excluded.sort_order,color=excluded.color", t.ID, t.Name, i, tagColor(t.Color)); err != nil {
			return fail("VALIDATION_ERROR", "标签名称不能重复")
		}
	}
	removed := map[string]string{}
	renamed := map[string]string{}
	for _, tag := range current {
		name := updatedNames[tag.ID]
		if name != tag.Name {
			renamed[tag.Name] = name
		}
		if !seen[tag.ID] {
			removed[tag.ID] = ""
		}
	}
	if len(renamed) > 0 {
		if err = retargetTagReferences(tx, &TagMerge{}, true, removed, renamed); err != nil {
			return err
		}
	}
	for id := range removed {
		if _, err = tx.Exec("UPDATE notes SET version=version+1 WHERE id IN (SELECT note_id FROM note_tags WHERE tag_id=?)", id); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM tags WHERE id=?", id); err != nil {
			return err
		}
	}
	if len(removed) > 0 {
		// Use the catalog to remove obsolete IDs without loading every tree.
		// A changed child also invalidates an editor on its root.
		if _, err = tx.Exec(`UPDATE tasks SET version=version+1 WHERE parent_id IS NULL AND id IN (
		 SELECT root_id FROM tasks WHERE tags_json<>'[]' AND EXISTS(SELECT 1 FROM json_each(tags_json) WHERE value NOT IN (SELECT id FROM tags)))`); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE tasks SET version=version+(parent_id IS NOT NULL),
		 tags_json=(SELECT json_group_array(value) FROM json_each(tasks.tags_json) WHERE value IN (SELECT id FROM tags))
		 WHERE tags_json<>'[]' AND EXISTS(SELECT 1 FROM json_each(tags_json) WHERE value NOT IN (SELECT id FROM tags))`); err != nil {
			return err
		}
	}
	if err = revisionTx(tx); err != nil {
		return err
	}
	err = tx.Commit()
	if err == nil {
		e.signal()
	}
	return err
}
func (e *Engine) SetTaskTags(c Command, ids []string) ([]Task, error) {
	if len(ids) > 200 {
		return nil, fail("VALIDATION_ERROR", "标签过多")
	}
	ids = append([]string(nil), ids...)
	sort.Strings(ids)
	c.TagIDs = ids
	return e.mutate(c, "tags", func(m map[string]Task, now int64) error {
		t, ok := m[c.ID]
		if !ok {
			return fail("NOT_FOUND", "任务不存在")
		}
		t.TagIDs = ids
		m[c.ID] = t
		markException(m, c.RootID)
		return nil
	})
}

type Note struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	Version   int64  `json:"version"`
}

func (e *Engine) Notes(search string) ([]Note, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT id,title,content,created_at,updated_at,version FROM notes WHERE instr(lower(title||' '||content),lower(?))>0 ORDER BY updated_at DESC,id LIMIT 1000", search)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		if err = rows.Scan(&n.ID, &n.Title, &n.Content, &n.CreatedAt, &n.UpdatedAt, &n.Version); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
func (e *Engine) SaveNote(n Note) (Note, error) {
	n.Title = strings.TrimSpace(n.Title)
	if n.Title == "" || len([]rune(n.Title)) > 200 || len(n.Content) > 1000000 {
		return n, fail("VALIDATION_ERROR", "笔记标题必填（最多200字），内容最多1MB")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now().UnixMilli()
	if n.ID == "" {
		n.ID = ID()
		n.CreatedAt = now
		n.UpdatedAt = now
		n.Version = 1
		_, err := e.db.Exec("INSERT INTO notes VALUES(?,?,?,?,?,?)", n.ID, n.Title, n.Content, n.CreatedAt, n.UpdatedAt, n.Version)
		if err == nil {
			e.signal()
		}
		return n, err
	}
	var old Note
	err := e.db.QueryRow("SELECT title,content,created_at,updated_at,version FROM notes WHERE id=?", n.ID).Scan(&old.Title, &old.Content, &old.CreatedAt, &old.UpdatedAt, &old.Version)
	if err != nil {
		return n, err
	}
	if old.Version != n.Version {
		return n, fail("CONFLICT", "笔记已在其他窗口更新，请保留草稿后重新打开")
	}
	n.CreatedAt = old.CreatedAt
	n.UpdatedAt = old.UpdatedAt
	if old.Title != n.Title || old.Content != n.Content {
		n.UpdatedAt = now
	}
	n.Version++
	_, err = e.db.Exec("UPDATE notes SET title=?,content=?,updated_at=?,version=? WHERE id=? AND version=?", n.Title, n.Content, n.UpdatedAt, n.Version, n.ID, old.Version)
	if err == nil {
		e.signal()
	}
	return n, err
}
func (e *Engine) DeleteNote(id string, version int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.db.Exec("DELETE FROM notes WHERE id=? AND version=?", id, version)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return fail("CONFLICT", "笔记已变化")
	}
	e.signal()
	return nil
}
func (e *Engine) TaskReport(q Query) ([]Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	query := "SELECT " + columns + " FROM tasks WHERE status<>'skipped' ORDER BY created_at,id"
	var args []any
	if q.View == "gantt" {
		args = append(args, today(e.localNow()))
		query = "SELECT t." + strings.ReplaceAll(columns, ",", ",t.") + " FROM tasks t JOIN tasks r ON r.id=t.root_id LEFT JOIN repeat_series s ON s.id=r.series_id WHERE t.status<>'skipped' AND (s.stopped_from IS NULL OR s.stopped_from>? OR r.status='completed' OR (r.is_exception=1 AND r.planned_date>s.stopped_from)) ORDER BY t.created_at,t.id"
	}
	rows, err := e.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return readTasks(rows)
}

// Time ranges control the days on which a task can appear.
func (e *Engine) SetTaskSpan(c Command, start int64, end *int64) ([]Task, error) {
	if start <= 0 || end != nil && *end < start {
		return nil, fail("VALIDATION_ERROR", "结束时间不能早于开始时间")
	}
	c.Span = &TaskSpan{Start: start, End: end, FollowParent: c.Span != nil && c.Span.FollowParent}
	return e.mutate(c, "span", func(m map[string]Task, now int64) error {
		t, ok := m[c.ID]
		if !ok {
			return fail("NOT_FOUND", "任务不存在")
		}
		t.StartAt = start
		t.EndAt = end
		m[c.ID] = t
		markException(m, c.RootID)
		return nil
	})
}
func (e *Engine) spanRulesTx(tx *sql.Tx, c Command, m map[string]Task) error {
	root, ok := m[c.RootID]
	if !ok || c.ID != c.RootID || e.periodModel && root.Status == "completed" {
		return nil
	}
	if root.SeriesID == nil {
		if root.Date == nil {
			d := time.UnixMilli(c.Span.Start).In(e.location()).Format("2006-01-02")
			root.Date = &d
			m[root.ID] = root
		}
		var until *string
		if c.Span.End != nil {
			d := time.UnixMilli(*c.Span.End).In(e.location()).Format("2006-01-02")
			until = &d
		}
		if err := e.repeatTx(tx, RepeatRequest{Command: c, Rule: Rule{Frequency: "daily", Interval: 1, Until: until}}, m); err != nil {
			return err
		}
		root = m[c.RootID]
	}
	var stopped *string
	if er := tx.QueryRow("SELECT stopped_from FROM repeat_series WHERE id=?", *root.SeriesID).Scan(&stopped); er != nil {
		return er
	}
	if stopped != nil {
		return nil
	}
	r, err := ruleScan(tx.QueryRow("SELECT "+ruleColumns+" FROM repeat_rules WHERE id=?", val(root.RuleID)))
	if err != nil {
		return err
	}
	from := time.UnixMilli(c.Span.Start).In(e.location()).Format("2006-01-02")
	var until *string
	if c.Span.End != nil {
		s := time.UnixMilli(*c.Span.End).In(e.location()).Format("2006-01-02")
		until = &s
	}
	if from < r.From {
		var earlier bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM repeat_rules WHERE series_id=? AND effective_from<?)", r.SeriesID, r.From).Scan(&earlier); err != nil {
			return err
		}
		if earlier {
			return fail("CONFLICT", "该时间与之前的计划重叠")
		}
		r.From = from
	}
	r.Frequency = "daily"
	r.Interval = 1
	r.Until = until
	r.Anchor = from
	r.Template = sortedTree(m)
	r.GeneratedThrough = e.localNow().AddDate(0, 0, -1).Format(time.DateOnly)
	if err = putRule(tx, r); err != nil {
		return err
	}
	cutoff := today(e.localNow())
	return discardProjections(tx, *root.SeriesID, cutoff, root.ID)
}
func (e *Engine) refreshDailyTemplateTx(tx *sql.Tx, m map[string]Task) error {
	var root Task
	for _, t := range m {
		if t.ParentID == nil {
			root = t
			break
		}
	}
	if root.SeriesID == nil || root.Status != "pending" {
		return nil
	}
	now := today(e.localNow())
	if val(root.Date) < now {
		// A backdated task can be edited before the first maintenance tick.
		// Use the latest snapshot, never an older edit over a newer day.
		var newer bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM tasks
			WHERE parent_id IS NULL AND series_id=? AND planned_date>? AND planned_date<=?)`,
			*root.SeriesID, root.Date, now).Scan(&newer); err != nil {
			return err
		}
		if newer {
			return nil
		}
	}
	r, err := ruleScan(tx.QueryRow("SELECT "+ruleColumns+" FROM repeat_rules WHERE id=?", val(root.RuleID)))
	if err != nil {
		return err
	}
	if r.Frequency != "daily" {
		return nil
	}
	// A future exception must not project its completion backwards.
	if e.periodModel && val(root.Date) > now && val(root.Date) != r.From {
		return nil
	}
	r.Template = sortedTree(m)
	r.GeneratedThrough = min(r.GeneratedThrough, val(root.Date))
	if err = putRule(tx, r); err != nil {
		return err
	}
	return discardProjections(tx, *root.SeriesID, val(root.Date), root.ID)
}

func (e *Engine) stopPeriodTx(tx *sql.Tx, root Task) error {
	cut := val(root.Date)
	if cut == "" {
		cut = today(e.localNow())
	}
	return e.stopPeriodFromTx(tx, root, cut)
}

func (e *Engine) stopPeriodFromTx(tx *sql.Tx, root Task, cut string) error {
	if _, err := tx.Exec("UPDATE repeat_series SET stopped_from=CASE WHEN stopped_from IS NULL OR stopped_from>? THEN ? ELSE stopped_from END,version=version+1 WHERE id=?", cut, cut, *root.SeriesID); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND state='pending' AND source_id IN (SELECT id FROM tasks WHERE series_id=? AND planned_date>=? AND (is_exception=0 OR id=?))", *root.SeriesID, cut, root.ID); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM tasks WHERE parent_id IS NULL AND series_id=? AND planned_date>=? AND id<>? AND status='pending' AND is_exception=0", *root.SeriesID, cut, root.ID)
	return err
}
