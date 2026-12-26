package todo

import (
	"database/sql"
	"encoding/json"
)

// Keep the last pre-gather layout separate from normal position updates so it
// survives moving/resizing a gathered window as well as a restart.
func (e *Engine) PreserveDisplayLayout(layout map[string]ViewWindowState) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(layout) == 0 {
		return nil
	}
	raw, err := json.Marshal(layout)
	if err != nil {
		return err
	}
	_, err = e.db.Exec("INSERT INTO app_meta(key,value) VALUES('display_restore',?) ON CONFLICT(key) DO NOTHING", string(raw))
	return err
}
func (e *Engine) DisplayLayout() (map[string]ViewWindowState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var raw string
	err := e.db.QueryRow("SELECT value FROM app_meta WHERE key='display_restore'").Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]ViewWindowState
	if err = json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	for k, st := range out {
		if !contains([]string{"main", "calendar", "focus", "review", "settings"}, k) || st.Width <= 0 || st.Height <= 0 || st.Width > 30000 || st.Height > 30000 {
			return nil, fail("VALIDATION_ERROR", "上次显示器布局无效")
		}
	}
	return out, nil
}
func (e *Engine) ClearDisplayLayout() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.db.Exec("DELETE FROM app_meta WHERE key='display_restore'")
	return err
}
