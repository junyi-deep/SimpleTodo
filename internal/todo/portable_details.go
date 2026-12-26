package todo

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// Task exchange includes only live detail records. Keep bytes out of list,
// preview, clipboard and template operations that don't need them.
const exchangeLimit = 20 << 20

type PortableDetails struct {
	TaskDetails
	Attachments []FileEdit `json:"attachments,omitempty"`
}

func (d Transfer) owners() map[string]Task {
	owners := map[string]Task{}
	add := func(items []Task) {
		for _, t := range items {
			initPlan(&t)
			if t.Status != "skipped" {
				owners[t.LogicalID] = t
			}
		}
	}
	for _, r := range d.Rules {
		add(r.Template)
	}
	add(d.Tasks)
	return owners
}

func (e *Engine) exportDetails(d *Transfer) error {
	owners := d.owners()
	ids := make([]string, 0, len(owners))
	for k := range owners {
		ids = append(ids, k)
	}
	keys, _ := json.Marshal(ids)
	rows, err := e.db.Query(`SELECT logical_id,description,estimate_minutes,waiting_for,follow_up,source_url FROM task_details WHERE logical_id IN (SELECT value FROM json_each(?))`, string(keys))
	if err != nil {
		return err
	}
	defer rows.Close()
	d.Details = map[string]PortableDetails{}
	for rows.Next() {
		var k string
		var item PortableDetails
		if err = rows.Scan(&k, &item.Description, &item.Estimate, &item.WaitingFor, &item.FollowUp, &item.SourceURL); err != nil {
			return err
		}
		d.Details[k] = item
	}
	if err = rows.Err(); err != nil {
		return err
	}
	files, err := e.db.Query(`SELECT f.logical_id,f.name,c.content FROM task_files f JOIN file_content c ON f.digest=c.digest WHERE f.logical_id IN (SELECT value FROM json_each(?)) ORDER BY f.created_at,f.id`, string(keys))
	if err != nil {
		return err
	}
	defer files.Close()
	total := 0
	for files.Next() {
		var k string
		var file FileEdit
		if err = files.Scan(&k, &file.Name, &file.Content); err != nil {
			return err
		}
		total += len(file.Content)
		if total > exchangeLimit*3/4 {
			return exchangeTooLarge()
		}
		item := d.Details[k]
		item.Attachments = append(item.Attachments, file)
		d.Details[k] = item
	}
	return files.Err()
}
func exchangeTooLarge() error {
	return fail("VALIDATION_ERROR", "任务和附件超过 JSON 交换的 20 MiB 上限，请在设置中使用完整备份")
}

func (d Transfer) validateDetails() error {
	if len(d.Details) == 0 {
		return nil
	}
	owners := d.owners()
	for k, item := range d.Details {
		if _, ok := owners[k]; !ok || k == "" || len(item.Attachments) > 64 {
			return fail("VALIDATION_ERROR", "任务详情归属或附件数量无效")
		}
		if err := validateDetails(item.TaskDetails); err != nil {
			return err
		}
		seen := map[[32]byte]bool{}
		for _, file := range item.Attachments {
			digest := sha256.Sum256(file.Content)
			if seen[digest] || !validFileName(file.Name) || len(file.Content) == 0 || file.ID != "" {
				return fail("VALIDATION_ERROR", "附件内容重复或文件名无效")
			}
			seen[digest] = true
		}
	}
	return nil
}
func (d Transfer) importDetails(tx *sql.Tx, now int64) error {
	if len(d.Details) == 0 {
		return nil
	}
	owners := d.owners()
	for key, item := range d.Details {
		item.Version = 0
		if err := saveDetailsTx(tx, owners[key], DetailEdit{TaskDetails: item.TaskDetails, Add: item.Attachments}, now); err != nil {
			return err
		}
	}
	return nil
}
