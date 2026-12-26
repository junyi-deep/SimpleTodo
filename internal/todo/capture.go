package todo

import (
	"database/sql"
	"strings"
)

// Insert only missing tags, in the same transaction as their task. Replacing
// the tags list from a quick-entry window could overwrite a concurrent edit.
func captureTagsTx(tx *sql.Tx, ids, names []string) ([]string, error) {
	if len(names) == 0 {
		return ids, nil
	}
	if len(names) > 200 {
		return nil, fail("VALIDATION_ERROR", "最多 200 个标签")
	}
	current, err := tagNames(tx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]string, len(current))
	for id, name := range current {
		byName[name] = id
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || len([]rune(name)) > 40 {
			return nil, fail("VALIDATION_ERROR", "标签名称须为 1–40 字")
		}
		id, ok := byName[name]
		if !ok {
			if len(byName) >= 200 {
				return nil, fail("VALIDATION_ERROR", "最多 200 个标签，请先整理标签")
			}
			id = ID()
			if _, err = tx.Exec("INSERT INTO tags(id,name,sort_order,color) SELECT ?,?,coalesce(max(sort_order)+1,0),? FROM tags", id, name, defaultTagColor); err != nil {
				return nil, err
			}
			byName[name] = id
		}
		if !contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

type CaptureTitle struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Fetch titles for one date once per draft, not a global search per keystroke.
func (e *Engine) CaptureTitles(day string) ([]CaptureTitle, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var date *string
	if day != "" {
		date = &day
		if err := validateDate(date); err != nil {
			return nil, err
		}
	}
	rows, err := e.db.Query("SELECT id,title FROM tasks WHERE parent_id IS NULL AND planned_date IS ? AND status!='skipped' ORDER BY updated_at DESC LIMIT 5000", date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CaptureTitle{}
	for rows.Next() {
		var item CaptureTitle
		if err = rows.Scan(&item.ID, &item.Title); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
