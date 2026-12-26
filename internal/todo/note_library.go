package todo

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type NoteDocument struct {
	Note
	Pinned   bool     `json:"pinned"`
	Archived bool     `json:"archived"`
	Tags     []string `json:"tags"`
}

type NoteSearch struct {
	Search    string `json:"search"`
	Folder    string `json:"folder"`
	Tag       string `json:"tag"`
	LogicalID string `json:"logicalId"`
	Offset    int    `json:"offset"`
}

type NotePage struct {
	Items []NoteDocument `json:"items"`
	Total int            `json:"total"`
}

type NoteTemplate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

const docJoin = ` FROM notes n LEFT JOIN note_attributes a ON n.id=a.note_id `
const docColumns = `n.id,n.title,n.content,n.created_at,n.updated_at,n.version,coalesce(a.pinned,0),coalesce(a.archived,0),
 (SELECT json_group_array(tag_id) FROM note_tags WHERE note_id=n.id)`

func scanDocument(row scanner) (NoteDocument, error) {
	var doc NoteDocument
	var tags string
	err := row.Scan(&doc.ID, &doc.Title, &doc.Content, &doc.CreatedAt, &doc.UpdatedAt, &doc.Version, &doc.Pinned, &doc.Archived, &tags)
	if err == nil {
		err = json.Unmarshal([]byte(tags), &doc.Tags)
	}
	return doc, err
}

func (e *Engine) ReadNote(id string) (NoteDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return scanDocument(e.db.QueryRow("SELECT "+docColumns+docJoin+"WHERE n.id=?", id))
}

func (e *Engine) RelatedNotes(logicalID string) (NotePage, error) {
	if logicalID == "" {
		return NotePage{}, fail("VALIDATION_ERROR", "缺少任务标识")
	}
	return e.NoteList(NoteSearch{LogicalID: logicalID})
}

func (e *Engine) NoteList(q NoteSearch) (NotePage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	page := NotePage{Items: []NoteDocument{}}
	base := docJoin
	columns := docColumns
	filter := " WHERE 1"
	order := " ORDER BY coalesce(a.pinned,0) DESC,n.updated_at DESC,n.id"
	q.Search = strings.TrimSpace(q.Search)
	var args []any
	switch q.Folder {
	case "trash":
		base = " FROM note_trash n "
		columns = "n.id,n.title,n.content,n.created_at,n.updated_at,n.version,n.pinned,n.archived,n.tags_json"
		order = " ORDER BY n.deleted_at DESC,n.id"
	case "archive":
		filter += " AND a.archived=1"
	case "pinned":
		filter += " AND a.pinned=1"
	default:
		if q.Search == "" && q.LogicalID == "" {
			filter += " AND coalesce(a.archived,0)=0"
		}
	}
	if q.Search != "" {
		filter += " AND (instr(lower(n.title),lower(?))>0 OR instr(lower(n.content),lower(?))>0)"
		args = append(args, q.Search, q.Search)
	}
	if q.Tag != "" && q.Folder != "trash" {
		filter += " AND EXISTS (SELECT 1 FROM note_tags nt WHERE nt.note_id=n.id AND nt.tag_id=?)"
		args = append(args, q.Tag)
	}
	if q.LogicalID != "" {
		filter += " AND instr(n.content,?)>0"
		args = append(args, "[[任务:"+q.LogicalID+"]]")
	}
	if err := e.db.QueryRow("SELECT count(*)"+base+filter, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	// Only send a small snippet. The editor loads full content on demand.
	snippet := "''"
	if q.Search != "" {
		snippet = "substr(n.content,max(1,instr(lower(n.content),lower(?))-24),?)"
		args = append([]any{q.Search, min(256, utf8.RuneCountInString(q.Search)+70)}, args...)
	}
	columns = strings.Replace(columns, "n.content", snippet, 1)
	rows, err := e.db.Query("SELECT "+columns+base+filter+order+" LIMIT 40 OFFSET ?", append(args, max(0, q.Offset))...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		doc, er := scanDocument(rows)
		if er != nil {
			return page, er
		}
		page.Items = append(page.Items, doc)
	}
	return page, rows.Err()
}

func validateNote(doc NoteDocument, draft bool) error {
	if (!draft && strings.TrimSpace(doc.Title) == "") || utf8.RuneCountInString(doc.Title) > 200 || len(doc.Content) > 1000000 || len(doc.Tags) > 200 {
		return fail("VALIDATION_ERROR", "笔记标题必填（最多 200 字），内容最多 1 MB")
	}
	return nil
}

func persistNote(tx *sql.Tx, doc NoteDocument, now int64, imported bool) (NoteDocument, error) {
	doc.Title = strings.TrimSpace(doc.Title)
	doc.Tags = editTagIDs(doc.Tags, nil, nil)
	if err := validateNote(doc, false); err != nil {
		return doc, err
	}
	if doc.ID == "" {
		doc.ID = ID()
		if !imported || doc.CreatedAt <= 0 {
			doc.CreatedAt = now
		}
		doc.UpdatedAt = now
		doc.Version = 1
		if _, err := tx.Exec("INSERT INTO notes(id,title,content,created_at,updated_at,version) VALUES(?,?,?,?,?,?)", doc.ID, doc.Title, doc.Content, doc.CreatedAt, doc.UpdatedAt, doc.Version); err != nil {
			return doc, err
		}
	} else {
		old, err := scanDocument(tx.QueryRow("SELECT "+docColumns+docJoin+"WHERE n.id=?", doc.ID))
		if err == sql.ErrNoRows || err == nil && old.Version != doc.Version {
			return doc, fail("CONFLICT", "笔记已被修改或删除")
		}
		if err != nil {
			return doc, err
		}
		doc.Version++
		doc.CreatedAt = old.CreatedAt
		doc.UpdatedAt = old.UpdatedAt
		if doc.Title != old.Title || doc.Content != old.Content {
			doc.UpdatedAt = now
		}
		if _, err = tx.Exec("UPDATE notes SET title=?,content=?,updated_at=?,version=? WHERE id=?", doc.Title, doc.Content, doc.UpdatedAt, doc.Version, doc.ID); err != nil {
			return doc, err
		}
	}
	if _, err := tx.Exec("INSERT INTO note_attributes VALUES(?,?,?) ON CONFLICT(note_id) DO UPDATE SET archived=excluded.archived,pinned=excluded.pinned", doc.ID, doc.Pinned, doc.Archived); err != nil {
		return doc, err
	}
	tags, err := json.Marshal(doc.Tags)
	if err != nil {
		return doc, err
	}
	if _, err := tx.Exec("DELETE FROM note_tags WHERE note_id=? AND tag_id NOT IN (SELECT value FROM json_each(?))", doc.ID, string(tags)); err != nil {
		return doc, err
	}
	for _, id := range doc.Tags {
		if _, err := tx.Exec("INSERT INTO note_tags VALUES(?,?) ON CONFLICT DO NOTHING", doc.ID, id); err != nil {
			return doc, fail("CONFLICT", "标签已发生变化，请重新选择")
		}
	}
	return doc, nil
}

func (e *Engine) SaveDocument(doc NoteDocument, key string) (NoteDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return doc, err
	}
	defer tx.Rollback()
	doc, err = persistNote(tx, doc, e.now().UnixMilli(), false)
	if err != nil {
		return doc, err
	}
	if _, err = tx.Exec("DELETE FROM note_drafts WHERE draft_key=?", key); err != nil {
		return doc, err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return doc, err
}

func (e *Engine) KeepNoteDraft(key string, doc NoteDocument) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if key == "" || len(key) > 255 {
		return fail("VALIDATION_ERROR", "草稿标识无效")
	}
	if err := validateNote(doc, true); err != nil {
		return err
	}
	doc.Tags = editTagIDs(doc.Tags, nil, nil)
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = e.db.Exec("INSERT INTO note_drafts VALUES(?,?,?) ON CONFLICT(draft_key) DO UPDATE SET draft_json=excluded.draft_json,updated_at=excluded.updated_at", key, string(data), e.now().UnixMilli())
	return err
}

type NoteDraft struct {
	Key       string       `json:"key"`
	UpdatedAt int64        `json:"updatedAt"`
	Document  NoteDocument `json:"document"`
}

// Return ten draft titles and a lookahead for the recovery panel. Loading
// all Markdown bodies every time a task changes made large notebooks stall.
func (e *Engine) NoteDrafts(offset int) ([]NoteDraft, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(`SELECT draft_key,updated_at,json_extract(draft_json,'$.title') FROM note_drafts ORDER BY updated_at DESC,draft_key LIMIT 11 OFFSET ?`, max(0, offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []NoteDraft{}
	for rows.Next() {
		var d NoteDraft
		if err = rows.Scan(&d.Key, &d.UpdatedAt, &d.Document.Title); err != nil {
			return nil, err
		}
		items = append(items, d)
	}
	return items, rows.Err()
}
func (e *Engine) ReadNoteDraft(key string) (NoteDraft, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	d := NoteDraft{Key: key}
	var raw string
	err := e.db.QueryRow("SELECT updated_at,draft_json FROM note_drafts WHERE draft_key=?", key).Scan(&d.UpdatedAt, &raw)
	if err == sql.ErrNoRows {
		return d, fail("CONFLICT", "草稿已保存或移除，请查看笔记列表")
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal([]byte(raw), &d.Document)
	return d, err
}

func (e *Engine) ForgetNoteDraft(key string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.db.Exec("DELETE FROM note_drafts WHERE draft_key=?", key)
	return err
}

func (e *Engine) NoteHistory(id string, offset int) ([]Note, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT note_id,title,updated_at,version FROM note_versions WHERE note_id=? ORDER BY version DESC LIMIT 30 OFFSET ?", id, max(0, offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		if err = rows.Scan(&n.ID, &n.Title, &n.UpdatedAt, &n.Version); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (e *Engine) NoteVersion(id string, version int64) (Note, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := Note{ID: id, Version: version}
	err := e.db.QueryRow("SELECT title,content,updated_at FROM note_versions WHERE note_id=? AND version=?", id, version).Scan(&n.Title, &n.Content, &n.UpdatedAt)
	return n, err
}

func (e *Engine) RecoverNote(id string) (NoteDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return NoteDocument{}, err
	}
	defer tx.Rollback()
	doc, err := scanDocument(tx.QueryRow("SELECT id,title,content,created_at,updated_at,version,pinned,archived,tags_json FROM note_trash WHERE id=?", id))
	if err != nil {
		return doc, err
	}
	doc.Version++
	if _, err = tx.Exec("INSERT INTO notes VALUES(?,?,?,?,?,?)", id, doc.Title, doc.Content, doc.CreatedAt, doc.UpdatedAt, doc.Version); err != nil {
		return doc, err
	}
	if _, err = tx.Exec("INSERT INTO note_attributes VALUES(?,?,?)", id, doc.Pinned, doc.Archived); err != nil {
		return doc, err
	}
	for _, tag := range doc.Tags {
		if _, err = tx.Exec("INSERT INTO note_tags SELECT ?,id FROM tags WHERE id=?", id, tag); err != nil {
			return doc, err
		}
	}
	if _, err = tx.Exec("DELETE FROM note_trash WHERE id=?", id); err != nil {
		return doc, err
	}
	doc, err = scanDocument(tx.QueryRow("SELECT "+docColumns+docJoin+"WHERE n.id=?", id))
	if err != nil {
		return doc, err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return doc, err
}

func (e *Engine) PurgeNote(id string, version int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("DELETE FROM note_trash WHERE id=? AND version=?", id, version)
	if err != nil {
		return err
	}
	if n, er := res.RowsAffected(); er != nil || n != 1 {
		return fail("CONFLICT", "笔记已被处理")
	}
	if _, err = tx.Exec("DELETE FROM note_versions WHERE note_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) NoteTemplates() ([]NoteTemplate, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT id,name,title,content FROM note_templates ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NoteTemplate{}
	for rows.Next() {
		var n NoteTemplate
		if err = rows.Scan(&n.ID, &n.Name, &n.Title, &n.Content); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (e *Engine) SetNoteTemplate(t NoteTemplate, remove bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if remove {
		_, err := e.db.Exec("DELETE FROM note_templates WHERE id=?", t.ID)
		return err
	}
	if t.ID == "" {
		t.ID = ID()
	}
	if strings.TrimSpace(t.Name) == "" || utf8.RuneCountInString(t.Name) > 40 || utf8.RuneCountInString(t.Title) > 200 || len(t.Content) > 1000000 {
		return fail("VALIDATION_ERROR", "请填写模板名称（最多 40 字）、标题最多 200 字，正文最多 1 MB")
	}
	_, err := e.db.Exec("INSERT INTO note_templates VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,title=excluded.title,content=excluded.content", t.ID, t.Name, t.Title, t.Content)
	return err
}

type NoteLink struct {
	ID        string `json:"id"`
	RootID    string `json:"rootId"`
	LogicalID string `json:"logicalId"`
	Title     string `json:"title"`
	Date      string `json:"date"`
}

func (e *Engine) NoteLinks(ids []string) ([]NoteLink, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(ids) > 5000 {
		return nil, fail("VALIDATION_ERROR", "引用任务过多")
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := e.db.Query(`SELECT id,root_id,logical_id,title,day FROM (
 SELECT t.id,t.root_id,t.logical_id,t.title,coalesce(r.planned_date,'') day,
 row_number() OVER(PARTITION BY t.logical_id ORDER BY abs(julianday(r.planned_date)-julianday(?)),r.planned_date DESC,t.id) rn
 FROM tasks t JOIN tasks r ON t.root_id=r.id WHERE r.status<>'skipped' AND t.logical_id IN (SELECT value FROM json_each(?))) WHERE rn=1`, today(e.localNow()), string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []NoteLink{}
	for rows.Next() {
		var l NoteLink
		if err = rows.Scan(&l.ID, &l.RootID, &l.LogicalID, &l.Title, &l.Date); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

var noteChecklist = regexp.MustCompile(`^([ \t]*)(?:[-*+] |[0-9]+[.)] )(?:\[[ xX]\] )?(.+)$`)

// Convert complete selected lines and write task references back in the same
// SQLite transaction. A retry with the old revision or linked lines is a no-op.
func (e *Engine) ConvertNoteList(id string, version int64, first, last int) (NoteDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return NoteDocument{}, err
	}
	defer tx.Rollback()
	doc, err := scanDocument(tx.QueryRow("SELECT "+docColumns+docJoin+"WHERE n.id=?", id))
	if err != nil {
		return doc, err
	}
	if doc.Version != version {
		return doc, fail("CONFLICT", "笔记已变化，请重新打开")
	}
	lines := strings.Split(doc.Content, "\n")
	if first < 0 || last < first || last >= len(lines) || last-first >= 200 {
		return doc, fail("VALIDATION_ERROR", "请选中 1—200 行 Markdown 清单")
	}
	var levels []int
	var ids []string
	trees := map[string]map[string]Task{}
	now := e.localNow()
	day := today(now)
	endMS := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location()).UnixMilli() - 1
	for i := first; i <= last; i++ {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		parts := noteChecklist.FindStringSubmatch(lines[i])
		if len(parts) != 3 || strings.TrimSpace(parts[2]) == "" {
			return doc, fail("VALIDATION_ERROR", fmt.Sprintf("第 %d 行不是有效的 Markdown 清单", i+1))
		}
		if strings.Contains(lines[i], "[[任务:") {
			return doc, fail("CONFLICT", "已关联的清单行无需再次转换")
		}
		spaces := len(strings.ReplaceAll(parts[1], "\t", "    "))
		for len(levels) > 0 && spaces <= levels[len(levels)-1] {
			levels = levels[:len(levels)-1]
			ids = ids[:len(ids)-1]
		}
		t := Task{ID: ID(), Title: strings.TrimSpace(parts[2]), Status: "pending", CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli(), StartAt: now.UnixMilli(), EndAt: &endMS, Version: 1, Order: i}
		if len(ids) == 0 {
			t.RootID = t.ID
			t.Date = &day
			t.Color = ptr("none")
			t.Postpone = ptr("inherit")
			t.Order += int(now.UnixMilli())
			trees[t.ID] = map[string]Task{}
		} else {
			t.ParentID = ptr(ids[len(ids)-1])
			t.RootID = ids[0]
			t.FollowParent = true
		}
		initPlan(&t)
		trees[t.RootID][t.ID] = t
		levels = append(levels, spaces)
		ids = append(ids, t.ID)
		lines[i] += " [[任务:" + t.LogicalID + "]]"
	}
	if len(trees) == 0 {
		return doc, fail("VALIDATION_ERROR", "没有清单行")
	}
	for root, m := range trees {
		if err = validateTree(m); err != nil {
			return doc, err
		}
		if e.periodModel {
			if err = e.repeatTx(tx, RepeatRequest{Command: Command{ID: root, RootID: root}, Rule: Rule{Frequency: "daily", Interval: 1, Until: &day}}, m); err != nil {
				return doc, err
			}
		}
		for _, t := range m {
			if err = putTask(tx, t); err != nil {
				return doc, err
			}
		}
	}
	doc.Content = strings.Join(lines, "\n")
	doc, err = persistNote(tx, doc, now.UnixMilli(), false)
	if err != nil {
		return doc, err
	}
	if err = revisionTx(tx); err != nil {
		return doc, err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return doc, err
}
