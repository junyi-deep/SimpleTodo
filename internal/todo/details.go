package todo

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

type TaskDetails struct {
	Description string `json:"description"`
	Estimate    int    `json:"estimate"`
	WaitingFor  string `json:"waitingFor"`
	FollowUp    string `json:"followUp"`
	SourceURL   string `json:"sourceUrl"`
	Version     int64  `json:"version"`
	Files       int    `json:"files"`
}
type TaskFile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"createdAt"`
}
type FileEdit struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content []byte `json:"content,omitempty"`
}
type DetailEdit struct {
	TaskDetails
	Add    []FileEdit `json:"add,omitempty"`
	Rename []FileEdit `json:"rename,omitempty"`
	Remove []string   `json:"remove,omitempty"`
}
type detailReader interface {
	Query(string, ...any) (*sql.Rows, error)
}

func attachDetails(db detailReader, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}
	ids := map[string]bool{}
	for _, t := range tasks {
		ids[t.LogicalID] = true
	}
	b, _ := json.Marshal(ids)
	rows, err := db.Query(`SELECT logical_id,description,estimate_minutes,waiting_for,follow_up,source_url,version,
 (SELECT count(*) FROM task_files f WHERE f.logical_id=d.logical_id),updated_at
 FROM task_details d WHERE logical_id IN (SELECT key FROM json_each(?))`, string(b))
	if err != nil {
		return err
	}
	defer rows.Close()
	details := map[string]*TaskDetails{}
	modified := map[string]int64{}
	for rows.Next() {
		var id string
		var d TaskDetails
		var ms int64
		if err = rows.Scan(&id, &d.Description, &d.Estimate, &d.WaitingFor, &d.FollowUp, &d.SourceURL, &d.Version, &d.Files, &ms); err != nil {
			return err
		}
		details[id] = &d
		modified[id] = ms
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for i := range tasks {
		t := &tasks[i]
		if d := details[t.LogicalID]; d != nil {
			t.Details = d
			t.UpdatedAt = max(t.UpdatedAt, modified[t.LogicalID])
		}
	}
	return nil
}

func validFileName(name string) bool {
	return name != "" && name != "." && name != ".." && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "/\\:*?\"<>|") && len(name) <= 240 && !strings.ContainsFunc(name, unicode.IsControl)
}

const maxAttachmentBytes = 16 << 20

func validateDetails(d TaskDetails) error {
	if d.Estimate < 0 || d.Estimate > 525600 || utf8.RuneCountInString(d.Description) > 20000 || utf8.RuneCountInString(d.WaitingFor) > 200 || d.FollowUp != "" && (d.WaitingFor == "" || validateDate(&d.FollowUp) != nil) {
		return fail("VALIDATION_ERROR", "请检查描述、预计耗时和等待跟进日期")
	}
	if d.SourceURL != "" {
		u, err := url.Parse(d.SourceURL)
		if err != nil || len(d.SourceURL) > 4096 || u.Host == "" || u.User != nil || !contains([]string{"https", "http"}, u.Scheme) {
			return fail("VALIDATION_ERROR", "请输入有效的 HTTP 或 HTTPS 来源链接")
		}
	}
	return nil
}

// Called inside the tree transaction, so cancelling the editor or an invalid file
// never leaves partial edits. Version is shared by all dates of the logical task.
func saveDetailsTx(tx *sql.Tx, t Task, d DetailEdit, now int64) error {
	if t.ParentID == nil {
		d.Description = ""
	} // root description remains compatible with task JSON
	if err := validateDetails(d.TaskDetails); err != nil {
		return err
	}
	var version int64
	err := tx.QueryRow("SELECT version FROM task_details WHERE logical_id=?", t.LogicalID).Scan(&version)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if d.Version != version {
		return fail("CONFLICT", "任务详情已在另一个窗口修改，请先比较差异")
	}
	_, err = tx.Exec(`INSERT INTO task_details(logical_id,description,estimate_minutes,waiting_for,follow_up,source_url,version,updated_at)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(logical_id) DO UPDATE SET description=excluded.description,
 estimate_minutes=excluded.estimate_minutes,waiting_for=excluded.waiting_for,follow_up=excluded.follow_up,
 source_url=excluded.source_url,version=excluded.version,updated_at=excluded.updated_at`, t.LogicalID, d.Description, d.Estimate, strings.TrimSpace(d.WaitingFor), d.FollowUp, d.SourceURL, version+1, now)
	if err != nil {
		return err
	}
	for _, id := range d.Remove {
		r, er := tx.Exec("DELETE FROM task_files WHERE id=? AND logical_id=?", id, t.LogicalID)
		if er != nil {
			return er
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fail("CONFLICT", "附件已被移除")
		}
	}
	for _, file := range d.Rename {
		if !validFileName(file.Name) {
			return fail("VALIDATION_ERROR", "附件文件名无效")
		}
		r, er := tx.Exec("UPDATE task_files SET name=? WHERE id=? AND logical_id=?", file.Name, file.ID, t.LogicalID)
		if er != nil {
			return er
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fail("CONFLICT", "要重命名的附件不存在")
		}
	}
	var n int
	if err = tx.QueryRow("SELECT count(*) FROM task_files WHERE logical_id=?", t.LogicalID).Scan(&n); err != nil {
		return err
	}
	if n+len(d.Add) > 64 {
		return fail("VALIDATION_ERROR", "单个任务最多保存 64 个附件")
	}
	size := 0
	for _, file := range d.Add {
		size += len(file.Content)
		if size > maxAttachmentBytes || len(file.Content) == 0 || !validFileName(file.Name) {
			return fail("VALIDATION_ERROR", "附件文件名无效、内容为空或本次添加超过 16 MB")
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(file.Content))
		if _, err = tx.Exec("INSERT OR IGNORE INTO file_content VALUES(?,?)", sum, file.Content); err != nil {
			return err
		}
		r, er := tx.Exec("INSERT INTO task_files VALUES(?,?,?,?,?,?,?) ON CONFLICT(logical_id,digest) DO NOTHING", ID(), t.LogicalID, file.Name, http.DetectContentType(file.Content), len(file.Content), now, sum)
		if er != nil {
			return er
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fail("VALIDATION_ERROR", "该任务已包含相同内容的附件："+file.Name)
		}
	}
	return nil
}
func (e *Engine) TaskFiles(logicalID string) ([]TaskFile, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query("SELECT id,name,media_type,bytes,created_at FROM task_files WHERE logical_id=? ORDER BY created_at,id", logicalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskFile{}
	for rows.Next() {
		var f TaskFile
		if err = rows.Scan(&f.ID, &f.Name, &f.MediaType, &f.Size, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
func (e *Engine) ReadTaskFile(logicalID, id string) (FileEdit, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var f FileEdit
	var digest string
	err := e.db.QueryRow("SELECT f.id,f.name,f.digest,b.content FROM task_files f JOIN file_content b USING(digest) WHERE f.logical_id=? AND f.id=?", logicalID, id).Scan(&f.ID, &f.Name, &digest, &f.Content)
	if err == sql.ErrNoRows {
		return FileEdit{}, fail("NOT_FOUND", "附件已被移除")
	}
	if err != nil {
		return FileEdit{}, err
	}
	if !validFileName(f.Name) || digest != fmt.Sprintf("%x", sha256.Sum256(f.Content)) {
		return FileEdit{}, fail("DATA_ERROR", "附件内容异常，请从完整备份恢复")
	}
	return f, nil
}
