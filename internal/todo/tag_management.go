package todo

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
)

type TagUse struct {
	ID      string `json:"id"`
	Tasks   int    `json:"tasks"`
	Records int    `json:"records"`
	Notes   int    `json:"notes"`
	Last    int64  `json:"last"`
}

type TagMerge struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Revision  string `json:"revision"`
	Tasks     int    `json:"tasks"`
	Records   int    `json:"records"`
	Notes     int    `json:"notes"`
	Templates int    `json:"templates"`
	Filters   int    `json:"filters"`
	History   int    `json:"history"`
}

func (e *Engine) TagUsage() ([]TagUse, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(`WITH usage AS (
 SELECT j.value id,count(DISTINCT t.logical_id) tasks,count(*) records
 FROM tasks t,json_each(t.tags_json) j WHERE t.status<>'skipped' AND t.tags_json<>'[]' GROUP BY j.value
 ), linked AS (
 SELECT a.tag_id id,count(*) notes FROM note_tags a JOIN notes n ON n.id=a.note_id GROUP BY a.tag_id
 ) SELECT g.id,coalesce(u.tasks,0),coalesce(u.records,0),coalesce(l.notes,0),coalesce(ev.last_used,0)
 FROM tags g LEFT JOIN tag_usage_events ev ON g.id=ev.tag_id LEFT JOIN usage u ON g.id=u.id LEFT JOIN linked l ON g.id=l.id ORDER BY g.sort_order,g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []TagUse{}
	for rows.Next() {
		var u TagUse
		if err = rows.Scan(&u.ID, &u.Tasks, &u.Records, &u.Notes, &u.Last); err != nil {
			return nil, err
		}
		result = append(result, u)
	}
	return result, rows.Err()
}

func (e *Engine) TagTasks(tag string, offset int) ([]NoteLink, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(`SELECT id,root_id,logical_id,title,day FROM (
 SELECT t.id,t.root_id,t.logical_id,t.title,coalesce(r.planned_date,'') day,t.updated_at,
 row_number() OVER(PARTITION BY t.logical_id ORDER BY abs(julianday(r.planned_date)-julianday(?)),r.planned_date DESC,t.id) rn
 FROM tasks t JOIN tasks r ON t.root_id=r.id WHERE r.status<>'skipped' AND t.tags_json<>'[]'
 AND EXISTS(SELECT 1 FROM json_each(t.tags_json) WHERE value=?))
 WHERE rn=1 ORDER BY updated_at DESC,id LIMIT 40 OFFSET ?`, today(e.localNow()), tag, max(0, offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NoteLink{}
	for rows.Next() {
		var l NoteLink
		if err = rows.Scan(&l.ID, &l.RootID, &l.LogicalID, &l.Title, &l.Date); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Replace only structured tag-id arrays, never a tag-like string in prose,
// attachment names, task IDs, or the text of a saved search.
func replaceTagJSON(raw string, replacements map[string]string, topArray bool) (string, bool, error) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", false, err
	}
	changed := false
	var walk func(any, bool) any
	walk = func(v any, ids bool) any {
		switch item := v.(type) {
		case map[string]any:
			for k, sub := range item {
				low := strings.ToLower(k)
				item[k] = walk(sub, low == "tagids" || low == "tags" || low == "exclude" || low == "filtertags" || low == "excludetags")
			}
		case []any:
			if ids {
				out := make([]any, 0, len(item))
				seen := map[string]bool{}
				for _, elem := range item {
					if id, ok := elem.(string); ok {
						if updated, matched := replacements[id]; matched {
							changed = true
							id = updated
							elem = updated
						}
						if id == "" || seen[id] {
							continue
						}
						seen[id] = true
					}
					out = append(out, elem)
				}
				return out
			}
			for i, sub := range item {
				item[i] = walk(sub, false)
			}
		}
		return v
	}
	result := walk(value, topArray)
	if !changed {
		return raw, false, nil
	}
	b, err := json.Marshal(result)
	return string(b), true, err
}

func (e *Engine) MergeTag(plan TagMerge, apply bool) (TagMerge, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := TagMerge{Source: plan.Source, Target: plan.Target}
	tx, err := e.db.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	catalog, err := tagNames(tx)
	if err != nil {
		return p, err
	}
	if p.Source == p.Target || catalog[p.Source] == "" || catalog[p.Target] == "" {
		return p, fail("VALIDATION_ERROR", "请选择两个不同的现有标签")
	}
	if err = tx.QueryRow("SELECT value FROM app_meta WHERE key='revision'").Scan(&p.Revision); err != nil {
		return p, err
	}
	if apply && plan.Revision != p.Revision {
		return p, fail("CONFLICT", "数据已变化，请重新预览")
	}
	if err = tx.QueryRow("SELECT count(*) FROM note_tags WHERE tag_id=?", p.Source).Scan(&p.Notes); err != nil {
		return p, err
	}
	if err = tx.QueryRow(`SELECT count(DISTINCT logical_id),count(*) FROM tasks
	 WHERE tags_json<>'[]' AND EXISTS(SELECT 1 FROM json_each(tags_json) WHERE value=?)`, p.Source).Scan(&p.Tasks, &p.Records); err != nil {
		return p, err
	}
	if apply {
		// Increment every touched root exactly once. Keep large descriptions and
		// attachment metadata out of memory, and leave text timestamps unchanged.
		if _, err = tx.Exec(`UPDATE tasks SET version=version+1 WHERE parent_id IS NULL
		 AND id IN (SELECT root_id FROM tasks WHERE tags_json<>'[]' AND EXISTS(SELECT 1 FROM json_each(tags_json) WHERE value=?))`, p.Source); err != nil {
			return p, err
		}
		if _, err = tx.Exec(`UPDATE tasks SET version=version+(parent_id IS NOT NULL),
		 tags_json=(SELECT json_group_array(id) FROM
		  (SELECT DISTINCT CASE WHEN value=? THEN ? ELSE value END AS id FROM json_each(tasks.tags_json) ORDER BY id))
		 WHERE tags_json<>'[]' AND EXISTS(SELECT 1 FROM json_each(tags_json) WHERE value=?)`, p.Source, p.Target, p.Source); err != nil {
			return p, err
		}
	}
	if err = retargetTagReferences(tx, &p, apply, map[string]string{p.Source: p.Target}, map[string]string{catalog[p.Source]: catalog[p.Target]}); err != nil {
		return p, err
	}
	if !apply {
		return p, nil
	}
	if p != plan {
		return p, fail("CONFLICT", "标签引用已变化，请重新预览")
	}
	if _, err = tx.Exec("UPDATE notes SET version=version+1 WHERE id IN (SELECT note_id FROM note_tags WHERE tag_id=?)", p.Source); err != nil {
		return p, err
	}
	if _, err = tx.Exec("INSERT OR IGNORE INTO note_tags(note_id,tag_id) SELECT note_id,? FROM note_tags WHERE tag_id=?", p.Target, p.Source); err != nil {
		return p, err
	}
	if _, err = tx.Exec(`INSERT INTO tag_usage_events(tag_id,last_used) SELECT ?,last_used FROM tag_usage_events WHERE tag_id=?
	 ON CONFLICT(tag_id) DO UPDATE SET last_used=max(last_used,excluded.last_used)`, p.Target, p.Source); err != nil {
		return p, err
	}
	if _, err = tx.Exec("DELETE FROM tags WHERE id=?", p.Source); err != nil {
		return p, err
	}
	if err = revisionTx(tx); err != nil {
		return p, err
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return p, err
}

func editTagIDs(current, add, remove []string) []string {
	ids := map[string]bool{}
	for _, k := range current {
		ids[k] = true
	}
	for _, k := range add {
		ids[k] = true
	}
	for _, k := range remove {
		delete(ids, k)
	}
	out := make([]string, 0, len(ids))
	for k := range ids {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Capture presets store display names. All other links use immutable IDs.
func retargetTagReferences(tx *sql.Tx, p *TagMerge, apply bool, ids, names map[string]string) error {
	// All identifiers below are constants. rowid is stable inside this transaction.
	for _, src := range []struct {
		table, column, where string
		counter              *int
		array                bool
	}{
		{"task_collections", "data_json", "kind='filter'", &p.Filters, false},
		{"task_collections", "data_json", "kind='tree'", &p.Templates, false},
		{"task_collections", "data_json", "kind='capture'", &p.Templates, false},
		{"repeat_rules", "template_tree_json", "1", &p.Templates, false},
		{"task_trash", "branch_json", "1", &p.History, false},
		{"task_changes", "snapshot_json", "1", &p.History, false},
		{"note_trash", "tags_json", "1", &p.History, true},
		{"note_drafts", "draft_json", "1", &p.History, false},
		{"settings", "value_json", "key IN ('dayFilterTags','inboxFilterTags')", &p.Filters, true},
	} {
		replacements := ids
		if src.where == "kind='capture'" {
			replacements = names
		}
		if len(replacements) == 0 {
			continue
		}
		where := src.where
		if src.table == "settings" {
			where += " AND json_valid(value_json)"
		}
		suffix := ""
		if src.table == "settings" || src.table == "repeat_rules" {
			suffix = ",version=version+1"
		}
		// Work by primary key and flush after bounded chunks. In a long-lived
		// database a single snapshot can contain several complete task trees.
		var last int64
		for {
			rows, er := tx.Query("SELECT rowid,"+src.column+" FROM "+src.table+" WHERE ("+where+") AND rowid>? ORDER BY rowid LIMIT 200", last)
			if er != nil {
				return er
			}
			patch := map[int64]string{}
			count, bytes := 0, 0
			for rows.Next() {
				var raw string
				if er = rows.Scan(&last, &raw); er != nil {
					rows.Close()
					return er
				}
				count++
				value, dirty, er := replaceTagJSON(raw, replacements, src.array)
				if er != nil {
					rows.Close()
					return er
				}
				if dirty {
					*src.counter++
					if apply {
						patch[last] = value
						bytes += len(value)
						if bytes >= 2<<20 {
							break
						}
					}
				}
			}
			if er = rows.Err(); er != nil {
				rows.Close()
				return er
			}
			if er = rows.Close(); er != nil {
				return er
			}
			for key, value := range patch {
				if _, er = tx.Exec("UPDATE "+src.table+" SET "+src.column+"=?"+suffix+" WHERE rowid=?", value, key); er != nil {
					return er
				}
			}
			if count < 200 && bytes < 2<<20 {
				break
			}
		}
	}
	return nil
}

// A task-only replacement leaves local notebooks, templates, and filters
// intact. Keep their exact tag IDs (and colors) even if another installation
// used the same ID for a different name. Call before touching the catalog.
func retainLocalTags(tx *sql.Tx, incoming map[string]string) error {
	const local = `WITH keep(id) AS (
	 SELECT tag_id FROM note_tags
	 UNION ALL SELECT j.value FROM note_trash n,json_each(n.tags_json) j
	 UNION ALL SELECT j.value FROM note_drafts n,json_each(n.draft_json,'$.tags') j
	 UNION ALL SELECT j.value FROM task_collections c,json_each(c.data_json,'$.tags') j WHERE c.kind='filter'
	 UNION ALL SELECT j.value FROM task_collections c,json_each(c.data_json,'$.exclude') j WHERE c.kind='filter'
	 UNION ALL SELECT j.value FROM task_collections c,json_each(c.data_json) item,json_each(item.value,'$.tagIds') j WHERE c.kind='tree'
	 UNION ALL SELECT t.id FROM task_collections c,json_each(c.data_json,'$.tags') j JOIN tags t ON t.name=j.value WHERE c.kind='capture'
	 UNION ALL SELECT j.value FROM settings s,json_each(CASE WHEN json_valid(s.value_json) THEN s.value_json ELSE '[]' END) j
	  WHERE (s.key='dayFilterTags' AND ?) OR (s.key='inboxFilterTags' AND ?)
	) DELETE FROM tags WHERE id NOT IN (SELECT id FROM keep WHERE id IS NOT NULL)`
	_, day := incoming["dayFilterTags"]
	_, inbox := incoming["inboxFilterTags"]
	_, err := tx.Exec(local, !day, !inbox)
	return err
}

func importTags(tx *sql.Tx, d Transfer, replace bool) (map[string]string, error) {
	if replace && d.Tags != nil {
		if err := retainLocalTags(tx, d.Settings); err != nil {
			return nil, err
		}
	}
	current, err := readTags(tx)
	if err != nil {
		return nil, err
	}
	byName, tagMap := map[string]string{}, map[string]string{}
	known := map[string]bool{}
	next := 0
	for _, t := range current {
		byName[t.Name] = t.ID
		known[t.ID] = true
		next = max(next, t.Order+1)
	}
	for _, tag := range d.Tags {
		if id := byName[tag.Name]; id != "" {
			tagMap[tag.ID] = id
			continue
		}
		if len(known) >= 200 {
			return nil, fail("VALIDATION_ERROR", "连同本地笔记和已存视图使用的标签超过 200 个，请先合并重复标签")
		}
		id := tag.ID
		if known[id] || id == "" {
			id = ID()
		}
		if _, err = tx.Exec("INSERT INTO tags(id,name,sort_order,color) VALUES(?,?,?,?)", id, tag.Name, next, tagColor(tag.Color)); err != nil {
			return nil, fail("VALIDATION_ERROR", "导入的标签名称或标识无效")
		}
		next++
		known[id] = true
		byName[tag.Name] = id
		tagMap[tag.ID] = id
	}
	if replace && d.Tags != nil {
		pos := 0
		order := func(id string) error {
			if !known[id] {
				return nil
			}
			delete(known, id)
			_, err := tx.Exec("UPDATE tags SET sort_order=? WHERE id=?", pos, id)
			pos++
			return err
		}
		for _, tag := range d.Tags {
			if err = order(tagMap[tag.ID]); err != nil {
				return nil, err
			}
		}
		for _, tag := range current {
			if err = order(tag.ID); err != nil {
				return nil, err
			}
		}
	}
	return tagMap, nil
}
