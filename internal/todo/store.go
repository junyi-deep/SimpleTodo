package todo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed migrations/*.sql
var migrations embed.FS

const schemaVersion = 9

type Engine struct {
	zone        atomic.Pointer[time.Location]
	lock        *flock.Flock
	mu          sync.Mutex
	db          *sql.DB
	Dir         string
	now         func() time.Time
	Changed     func()
	Notify      func(Notice) error
	Report      func(error)
	previews    map[string]pendingImport
	lastDay     string
	periodModel bool
}

var defaults = map[string]string{"weekMode": "monday", "motionLevel": "full", "typingStars": "true", "typeSize": "normal", "density": "compact", "rollWorkdays": "false", "skippedUpdateVersion": "", "dayFilterTags": "[]", "inboxFilterTags": "[]", "showTags": "false", "calendarShowChildren": "false", "calendarShowCompleted": "false", "reviewNoteWidth": "33", "expandDepth": "2", "dayShowCompleted": "true", "inboxShowCompleted": "false", "dayShowRecurring": "true", "inboxShowRecurring": "true", "theme": "system", "autoPostpone": "true", "completedBottom": "true", "titleClick": "edit", "tabEntry": "false", "sound": "true", "focusMinutes": "25", "emoji": "☺", "miniView": "today", "miniPending": "true", "edgeHide": "false", "releaseURL": "", "shortcutMain": "", "shortcutMini": "", "shortcutQuick": "", "shortcutSelection": "", "onboarding": "false", "animation": "true", "notificationPrompted": "false", "autostartConfigured": "false"}

func Open(dir string) (*Engine, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	e := &Engine{Dir: dir, now: time.Now, previews: map[string]pendingImport{}}
	e.lock = flock.New(filepath.Join(dir, ".simpletodo.lock"))
	locked, err := e.lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, fail("DB_BUSY", "此数据目录正由另一个进程使用")
	}
	if err := e.openDB(); err != nil {
		_ = e.lock.Unlock()
		return nil, err
	}
	return e, nil
}
func (e *Engine) openDB() error {
	path := filepath.Join(e.Dir, "simpletodo.db")
	db, err := sql.Open("sqlite", sqliteURI(path)+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL;"); err != nil {
		db.Close()
		return err
	}
	var n int
	err = db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='schema_migrations'").Scan(&n)
	if err != nil {
		db.Close()
		return err
	}
	if n == 0 {
		var existing int
		_ = db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&existing)
		if existing != 0 {
			db.Close()
			return fail("SCHEMA_ERROR", "数据库不是 SimpleTodo 数据库")
		}
		data, _ := migrations.ReadFile("migrations/001_init.sql")
		tx, er := db.Begin()
		if er != nil {
			db.Close()
			return er
		}
		if _, er = tx.Exec(string(data)); er == nil {
			sum := sha256.Sum256(data)
			_, er = tx.Exec("INSERT INTO schema_migrations VALUES(1,?,?)", hex.EncodeToString(sum[:]), e.now().UnixMilli())
		}
		if er != nil {
			tx.Rollback()
			db.Close()
			return er
		}
		if er = tx.Commit(); er != nil {
			db.Close()
			return er
		}
	} else {
		var version int
		if er := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); er != nil || version < 1 || version > schemaVersion {
			db.Close()
			return fail("SCHEMA_ERROR", "数据库版本不受当前版本支持，请保留原文件")
		}
		data, _ := migrations.ReadFile("migrations/001_init.sql")
		want := fmt.Sprintf("%x", sha256.Sum256(data))
		var checksum string
		if er := db.QueryRow("SELECT checksum FROM schema_migrations WHERE version=1").Scan(&checksum); er != nil || checksum != want {
			db.Close()
			return fail("SCHEMA_ERROR", "迁移校验不匹配，请保留数据库并使用匹配版本恢复")
		}
	}
	var version int
	if err = db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil {
		db.Close()
		return err
	}
	// Back up the original file once, even when skipping several releases.
	files := []string{"002_interaction_calendar.sql", "003_workspace.sql", "004_tag_colors.sql", "005_task_plans.sql", "006_tasks.sql", "007_review.sql", "008_calendar.sql", "009_time.sql"}
	for i, name := range files {
		v := i + 2
		data, er := migrations.ReadFile("migrations/" + name)
		if er != nil {
			db.Close()
			return er
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(data))
		if v <= version {
			var actual string
			if er = db.QueryRow("SELECT checksum FROM schema_migrations WHERE version=?", v).Scan(&actual); er != nil || actual != checksum {
				db.Close()
				return fail("SCHEMA_ERROR", "迁移校验不匹配，请保留数据库")
			}
			continue
		}
		if n != 0 && v == version+1 {
			dir := filepath.Join(e.Dir, "backups")
			if er = os.MkdirAll(dir, 0700); er == nil {
				_, er = db.Exec("VACUUM INTO ?", filepath.Join(dir, fmt.Sprintf("pre-schema-v%d-%s.db", v, e.now().UTC().Format("20060102T150405.000000000"))))
			}
			if er != nil {
				db.Close()
				return fmt.Errorf("升级前备份失败：%w", er)
			}
		}
		tx, er := db.Begin()
		if er != nil {
			db.Close()
			return er
		}
		if _, er = tx.Exec(string(data)); er == nil {
			_, er = tx.Exec("INSERT INTO schema_migrations VALUES(?,?,?)", v, checksum, e.now().UnixMilli())
		}
		if er != nil {
			tx.Rollback()
			db.Close()
			return er
		}
		if er = tx.Commit(); er != nil {
			db.Close()
			return er
		}
	}
	e.db = db
	var periodReady int
	_ = db.QueryRow("SELECT count(*) FROM app_meta WHERE key='period_model_ready'").Scan(&periodReady)
	e.periodModel = periodReady > 0
	e.loadTimezone(db)
	for k, v := range defaults {
		if _, err = db.Exec("INSERT INTO settings(key,value_json) VALUES(?,?) ON CONFLICT(key) DO NOTHING", k, v); err != nil {
			db.Close()
			return err
		}
	}
	_, err = db.Exec("UPDATE notification_jobs SET state='uncertain' WHERE state='claimed'")
	return err
}
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	err := e.db.Close()
	if e.lock != nil {
		_ = e.lock.Unlock()
	}
	return err
}
func (e *Engine) signal() {
	if e.Changed != nil {
		e.Changed()
	}
}

type scanner interface{ Scan(...any) error }

const columns = "id,parent_id,root_id,title,description,planned_date,original_planned_date,status,color,sort_order,completed_at,auto_postpone_policy,series_id,rule_id,occurrence_date,is_exception,remind_at,reminder_local_time,reminder_timezone,reminder_generation,version,created_at,updated_at,starts_at,ends_at,tags_json,logical_id,planned_end,extended_until,follow_parent"

func scanTask(s scanner) (t Task, err error) {
	var tags string
	err = s.Scan(&t.ID, &t.ParentID, &t.RootID, &t.Title, &t.Description, &t.Date, &t.OriginalDate, &t.Status, &t.Color, &t.Order, &t.CompletedAt, &t.Postpone, &t.SeriesID, &t.RuleID, &t.OccurrenceDate, &t.Exception, &t.RemindAt, &t.ReminderTime, &t.ReminderZone, &t.ReminderGeneration, &t.Version, &t.CreatedAt, &t.UpdatedAt, &t.StartAt, &t.EndAt, &tags, &t.LogicalID, &t.PlannedEnd, &t.ExtendedUntil, &t.FollowParent)
	if err == nil {
		err = json.Unmarshal([]byte(tags), &t.TagIDs)
	}
	return
}
func readTasks(rows *sql.Rows) ([]Task, error) {
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func putTask(tx *sql.Tx, t Task) error {
	initPlan(&t)
	parts := strings.Split(columns, ",")
	updates := []string{}
	for _, k := range parts[1:] {
		if k == "updated_at" {
			updates = append(updates, "updated_at=CASE WHEN tasks.title IS NOT excluded.title OR COALESCE(tasks.description,'')<>COALESCE(excluded.description,'') OR tasks.starts_at IS NOT excluded.starts_at OR tasks.planned_end IS NOT excluded.planned_end OR tasks.follow_parent IS NOT excluded.follow_parent OR tasks.auto_postpone_policy IS NOT excluded.auto_postpone_policy OR tasks.tags_json IS NOT excluded.tags_json OR tasks.remind_at IS NOT excluded.remind_at THEN excluded.updated_at ELSE tasks.updated_at END")
		} else if k != "created_at" {
			updates = append(updates, k+"=excluded."+k)
		}
	}
	if t.StartAt == 0 {
		t.StartAt = t.CreatedAt
	}
	if t.TagIDs == nil {
		t.TagIDs = []string{}
	}
	tagJSON, _ := json.Marshal(t.TagIDs)
	_, err := tx.Exec("INSERT INTO tasks("+columns+") VALUES("+strings.TrimSuffix(strings.Repeat("?,", len(parts)), ",")+") ON CONFLICT(id) DO UPDATE SET "+strings.Join(updates, ","), t.ID, t.ParentID, t.RootID, t.Title, t.Description, t.Date, t.OriginalDate, t.Status, t.Color, t.Order, t.CompletedAt, t.Postpone, t.SeriesID, t.RuleID, t.OccurrenceDate, t.Exception, t.RemindAt, t.ReminderTime, t.ReminderZone, t.ReminderGeneration, t.Version, t.CreatedAt, t.UpdatedAt, t.StartAt, t.EndAt, string(tagJSON), t.LogicalID, t.PlannedEnd, t.ExtendedUntil, t.FollowParent)
	return err
}
func treeTx(tx *sql.Tx, id string) (map[string]Task, error) {
	rows, err := tx.Query("SELECT "+columns+" FROM tasks WHERE root_id=?", id)
	if err != nil {
		return nil, err
	}
	ts, err := readTasks(rows)
	m := map[string]Task{}
	for _, t := range ts {
		m[t.ID] = t
	}
	return m, err
}
func revisionTx(tx *sql.Tx) error {
	_, err := tx.Exec("UPDATE app_meta SET value=CAST(value AS INTEGER)+1 WHERE key='revision'")
	return err
}
func (e *Engine) Revision() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var s string
	_ = e.db.QueryRow("SELECT value FROM app_meta WHERE key='revision'").Scan(&s)
	return s
}
func validateDate(s *string) error {
	if s == nil {
		return nil
	}
	t, err := time.Parse("2006-01-02", *s)
	if err != nil || t.Format("2006-01-02") != *s || *s < "2000-01-01" || *s > "2100-12-31" {
		return fail("VALIDATION_ERROR", "日期范围为 2000—2100 年")
	}
	return nil
}
func (e *Engine) Settings() (map[string]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.settingsLocked()
}
func (e *Engine) settingsLocked() (map[string]string, error) {
	rows, err := e.db.Query("SELECT key,value_json FROM settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err = rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		m[k] = v
	}
	return m, rows.Err()
}
func (e *Engine) SaveSettings(m map[string]string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range m {
		if _, ok := defaults[k]; !ok {
			return fail("VALIDATION_ERROR", "未知设置项")
		}
		switch k {
		case "dayFilterTags", "inboxFilterTags":
			var ids []string
			if json.Unmarshal([]byte(v), &ids) != nil || len(ids) > 200 {
				return fail("VALIDATION_ERROR", "标签筛选值无效")
			}
		case "weekMode":
			if !contains([]string{"monday", "sunday", "workweek"}, v) {
				return fail("VALIDATION_ERROR", "无效周模式")
			}
		case "typeSize":
			if !contains([]string{"normal", "medium", "large"}, v) {
				return fail("VALIDATION_ERROR", "无效字号")
			}
		case "density":
			if !contains([]string{"compact", "standard", "relaxed"}, v) {
				return fail("VALIDATION_ERROR", "无效密度")
			}
		case "motionLevel":
			if !contains([]string{"full", "light", "off"}, v) {
				return fail("VALIDATION_ERROR", "无效动效")
			}
		case "expandDepth":
			n, er := strconv.Atoi(v)
			if er != nil || n < 1 || n > 5 {
				return fail("VALIDATION_ERROR", "展开层级为 1—5 层")
			}
		case "theme":
			if !contains([]string{"system", "light", "dark"}, v) {
				return fail("VALIDATION_ERROR", "无效主题")
			}
		case "titleClick":
			if !contains([]string{"edit", "complete"}, v) {
				return fail("VALIDATION_ERROR", "无效点击行为")
			}
		case "miniView":
			if !contains([]string{"today", "pending"}, v) {
				return fail("VALIDATION_ERROR", "无效浮窗模式")
			}
		case "reviewNoteWidth":
			n, er := strconv.Atoi(v)
			if er != nil || n < 25 || n > 50 {
				return fail("VALIDATION_ERROR", "笔记区域宽度为25%—50%")
			}
		case "focusMinutes":
			n, er := strconv.Atoi(v)
			if er != nil || n < 1 || n > 180 {
				return fail("VALIDATION_ERROR", "专注时长为 1—180 分钟")
			}
		case "typingStars", "rollWorkdays", "dayShowCompleted", "inboxShowCompleted", "dayShowRecurring", "inboxShowRecurring", "autoPostpone", "completedBottom", "tabEntry", "sound", "miniPending", "edgeHide", "onboarding", "animation", "notificationPrompted", "autostartConfigured", "showTags", "calendarShowChildren", "calendarShowCompleted":
			if v != "true" && v != "false" {
				return fail("VALIDATION_ERROR", "无效开关值")
			}
		}
		if len(v) > 1000 {
			return fail("VALIDATION_ERROR", "设置值过长")
		}
		if _, err = tx.Exec("UPDATE settings SET value_json=?,version=version+1 WHERE key=?", v, k); err != nil {
			return err
		}
	}
	if err = revisionTx(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		if _, ok := m["autoPostpone"]; ok || m["rollWorkdays"] != "" {
			e.lastDay = ""
		}
		e.signal()
	}
	return err
}
func (e *Engine) Query(q Query) (Snapshot, error) {
	if q.View == "day" || q.View == "month" {
		if err := validateDate(&q.Date); err != nil {
			return Snapshot{}, err
		}
		if q.End == "" {
			q.End = q.Date
		}
		if err := validateDate(&q.End); err != nil {
			return Snapshot{}, err
		}
		if q.End < q.Date {
			return Snapshot{}, fail("VALIDATION_ERROR", "日期范围顺序不正确")
		}
		end, _ := time.Parse("2006-01-02", q.End)
		start, _ := time.Parse("2006-01-02", q.Date)
		if end.Sub(start) > 366*24*time.Hour {
			return Snapshot{}, fail("VALIDATION_ERROR", "日期范围最多 366 天")
		}
		e.mu.Lock()
		legacy := !e.periodModel
		e.mu.Unlock()
		if legacy {
			if err := e.EnsureThrough(q.End); err != nil {
				return Snapshot{}, err
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	result := Snapshot{Tasks: []Task{}, Counts: map[string]int{}, Today: today(e.localNow())}
	where := "parent_id IS NULL AND status<>'skipped'"
	activeSeries := "1=1"
	if e.periodModel {
		activeSeries = "NOT EXISTS (SELECT 1 FROM repeat_series s WHERE s.id=tasks.series_id AND s.stopped_from<=? AND NOT (tasks.is_exception=1 AND tasks.planned_date>s.stopped_from))"
	}
	args := []any{}
	switch q.View {
	case "all":
		where += " AND (status<>'pending' OR " + activeSeries + ")"
	case "day", "month":
		where += " AND planned_date BETWEEN ? AND ?"
		args = append(args, q.Date, q.End)
	case "inbox":
		where += " AND planned_date IS NULL"
	case "pending":
		where = "parent_id IS NULL AND status='pending' AND " + activeSeries
	default:
		return result, fail("VALIDATION_ERROR", "未知视图")
	}
	if q.Limit < 1 {
		q.Limit = 500
	}
	if q.Limit > 10000 {
		q.Limit = 10000
	}
	rootSQL := "SELECT id FROM tasks WHERE " + where + " ORDER BY planned_date IS NULL,planned_date,sort_order,id LIMIT ?"
	if e.periodModel && (q.View == "all" || q.View == "pending") {
		rootSQL = "SELECT id FROM (SELECT id,planned_date,sort_order,row_number() OVER (PARTITION BY coalesce(series_id,id) ORDER BY abs(julianday(planned_date)-julianday(?)),planned_date DESC,id) rn FROM tasks WHERE " + where + ") WHERE rn=1 ORDER BY planned_date IS NULL,planned_date,sort_order,id LIMIT ?"
		args = append(args, result.Today, result.Today)
	}
	if q.Filter != nil && (q.View == "day" && q.Date == q.End || q.View == "inbox" || q.View == "all") {
		if err := e.filteredList(q, &result, rootSQL, args); err != nil {
			return result, err
		}
	} else {
		args = append(args, q.Limit+1)
		rows, err := e.db.Query(rootSQL, args...)
		if err != nil {
			return result, err
		}
		ids := []any{}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return result, err
			}
			ids = append(ids, id)
		}
		if err = rows.Close(); err != nil {
			return result, err
		}
		if len(ids) > q.Limit {
			result.Truncated = true
			ids = ids[:q.Limit]
		}
		if len(ids) > 0 {
			rows, err = e.db.Query("SELECT "+columns+" FROM tasks WHERE root_id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+") ORDER BY sort_order,id", ids...)
			if err != nil {
				return result, err
			}
			result.Tasks, err = readTasks(rows)
			if err != nil {
				return result, err
			}
		}
		if e.periodModel {
			if q.View == "day" || q.View == "month" {
				extra, truncated, er := e.projectRange(q.Date, q.End, q.Limit-len(ids))
				if er != nil {
					return result, er
				}
				result.Tasks = append(result.Tasks, extra...)
				result.Truncated = result.Truncated || truncated
			}
			result.Tasks = visibleTasks(result.Tasks, e.location())
		}
	}
	if err := attachDetails(e.db, result.Tasks); err != nil {
		return result, err
	}
	if err := e.attachReminders(e.db, result.Tasks); err != nil {
		return result, err
	}
	var err error
	if q.Filter != nil && (q.View == "all" || q.View == "day" && q.Date == result.Today) {
		result.FollowUps, err = e.dueFollowUps(result.Today)
		if err != nil {
			return result, err
		}
	}
	pendingCount := "count(*)"
	if e.periodModel {
		pendingCount = "count(DISTINCT coalesce(series_id,id))"
	}
	for k, sqlq := range map[string]string{"inbox": "SELECT count(*) FROM tasks WHERE parent_id IS NULL AND status='pending' AND planned_date IS NULL", "pending": "SELECT " + pendingCount + " FROM tasks WHERE parent_id IS NULL AND status='pending' AND " + activeSeries, "today": "SELECT count(*) FROM tasks WHERE parent_id IS NULL AND status='pending' AND planned_date=?"} {
		var n int
		if k == "today" || k == "pending" && e.periodModel {
			err = e.db.QueryRow(sqlq, result.Today).Scan(&n)
		} else {
			err = e.db.QueryRow(sqlq).Scan(&n)
		}
		if err != nil {
			return result, err
		}
		result.Counts[k] = n
	}
	err = e.db.QueryRow("SELECT value FROM app_meta WHERE key='revision'").Scan(&result.Revision)
	return result, err
}
func (e *Engine) mutate(c Command, op string, fn func(map[string]Task, int64) error) ([]Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	raw, _ := json.Marshal(struct {
		Op string
		C  Command
	}{op, c})
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if c.CommandID != "" {
		var h, result string
		er := tx.QueryRow("SELECT request_hash,result_json FROM command_receipts WHERE command_id=?", c.CommandID).Scan(&h, &result)
		if er == nil {
			if h != hash {
				return nil, fail("CONFLICT", "请求编号已用于其他操作")
			}
			var out []Task
			er = json.Unmarshal([]byte(result), &out)
			return out, er
		}
		if er != sql.ErrNoRows {
			return nil, er
		}
	}
	if err = e.materializeTx(tx, c.RootID, c.AfterID); err != nil {
		return nil, err
	}
	if op == "calendar-range" {
		if err = e.resolveCalendarAnchor(tx, &c); err != nil {
			return nil, err
		}
	}
	m, err := treeTx(tx, c.RootID)
	if err != nil {
		return nil, err
	}
	old := map[string]Task{}
	for k, v := range m {
		old[k] = v
	}
	if len(m) > 0 {
		root := m[c.RootID]
		if c.ExpectedVersion == "" || fmt.Sprint(root.Version) != c.ExpectedVersion {
			return nil, fail("CONFLICT", "任务已在其他窗口更新，请刷新后重试")
		}
	} else if op != "create" {
		return nil, fail("NOT_FOUND", "任务不存在")
	}
	now := e.now().UnixMilli()
	if label := map[string]string{"delete": "删除任务", "complete": "更改完成状态", "reparent": "移动层级"}[op]; label != "" {
		var deleted []string
		if op == "delete" {
			deleted = []string{c.ID}
		}
		if err = recordChangeTx(tx, label, []string{c.RootID}, deleted, now); err != nil {
			return nil, err
		}
	}
	if (op == "create" || op == "create-node" || op == "tags") && len(c.TagIDs) > 0 {
		valid, er := tagNames(tx)
		if er != nil {
			return nil, er
		}
		seen := map[string]bool{}
		for _, k := range c.TagIDs {
			if seen[k] || valid[k] == "" {
				return nil, fail("VALIDATION_ERROR", "标签已变化，请重新选择")
			}
			seen[k] = true
		}
	}
	if fn == nil && c.Calendar != nil {
		err = e.applyCalendarEdit(c, m, now)
	} else {
		err = fn(m, now)
	}
	if err != nil {
		return nil, err
	}
	if (op == "create" || op == "create-node") && (len(c.TagIDs) != 0 || len(c.CaptureTags) != 0) {
		node := m[c.ID]
		if node.TagIDs, err = captureTagsTx(tx, c.TagIDs, c.CaptureTags); err != nil {
			return nil, err
		}
		m[c.ID] = node
	}
	// Resolve omitted scheduled creation bounds after receipt validation so retries keep
	// their original request hash. Explicitly empty end times remain unbounded.
	if e.periodModel && op == "move" && c.Date != nil && old[c.ID].Date == nil && c.Span == nil {
		t := m[c.ID]
		day, er := time.ParseInLocation(time.DateOnly, *c.Date, e.location())
		if er != nil {
			return nil, er
		}
		t.StartAt = day.UnixMilli()
		if *c.Date == today(e.localNow()) {
			t.StartAt = now
		}
		m[c.ID] = t
	}
	if e.periodModel && (op == "create" || op == "move" && old[c.ID].Date == nil) && c.Date != nil && c.Span == nil && c.RepeatRule == nil {
		t := m[c.ID]
		start := t.StartAt
		if start == 0 {
			start = now
		}
		at := time.UnixMilli(start).In(e.location())
		end := time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, e.location()).UnixMilli() - 1
		c.Span = &TaskSpan{Start: start, End: &end}
	}
	if c.Span != nil {
		if c.Span.Start <= 0 || c.Span.End != nil && *c.Span.End < c.Span.Start {
			return nil, fail("VALIDATION_ERROR", "任务时间范围无效")
		}
		if t, ok := m[c.ID]; ok && !e.periodModel {
			t.StartAt = c.Span.Start
			t.EndAt = c.Span.End
			m[c.ID] = t
		}
	}
	if e.periodModel {
		if err = e.applyPlan(tx, &c, op, old, m); err != nil {
			return nil, err
		}
		e.inheritPlans(m)
	}
	if c.Span != nil {
		e.aggregate(m, now)
	}
	// Insert the new sibling in the same transaction as creation, including root peers.
	if c.AfterID != "" && (op == "create" || op == "create-node") {
		created := m[c.ID]
		if op == "create-node" {
			after, ok := m[c.AfterID]
			if !ok || val(after.ParentID) != val(created.ParentID) {
				return nil, fail("CONFLICT", "同级任务已变化，请刷新后重试")
			}
			for id, t := range m {
				if id != created.ID && val(t.ParentID) == val(created.ParentID) && t.Order > after.Order {
					t.Order++
					m[id] = t
				}
			}
			created.Order = after.Order + 1
		} else {
			rows, er := tx.Query("SELECT "+columns+" FROM tasks WHERE parent_id IS NULL AND planned_date IS ? ORDER BY sort_order,id", created.Date)
			if er != nil {
				return nil, er
			}
			peers, er := readTasks(rows)
			if er != nil {
				return nil, er
			}
			found, order := false, 0
			for _, t := range peers {
				t.Order = order
				order++
				if t.ID == c.AfterID {
					found = true
					created.Order = order
					order++
				}
				t.Version++
				t.UpdatedAt = now
				if er = putTask(tx, t); er != nil {
					return nil, er
				}
			}
			if !found {
				return nil, fail("CONFLICT", "同级任务已变化，请刷新后重试")
			}
		}
		m[c.ID] = created
	}
	completionChanged, err := e.reconcileCompletionTx(tx, old, m, c.RootID)
	if err != nil {
		return nil, err
	}
	e.inheritPlans(m)
	if err = validateTree(m, old); err != nil {
		return nil, err
	}
	for id := range old {
		if _, ok := m[id]; !ok {
			if _, err = tx.Exec("DELETE FROM tasks WHERE id=?", id); err != nil {
				return nil, err
			}
		}
	}
	for id, t := range m {
		t.Version++
		t.UpdatedAt = now
		if before, ok := old[id]; ok && sameTaskContent(before, t) {
			t.UpdatedAt = before.UpdatedAt
		}
		if t.CreatedAt == 0 {
			t.CreatedAt = now
		}
		if t.StartAt == 0 {
			t.StartAt = t.CreatedAt
		}
		m[id] = t
		if err = putTask(tx, t); err != nil {
			return nil, err
		}
	}
	if err = e.stopCompletedPeriodTx(tx, old[c.RootID], m[c.RootID]); err != nil {
		return nil, err
	}
	if c.StopPeriod || e.periodModel && op == "delete" && c.ID == c.RootID {
		if root, ok := m[c.RootID]; ok && root.SeriesID != nil {
			if err = e.stopPeriodTx(tx, root); err != nil {
				return nil, err
			}
		}
	}
	if c.RepeatRule != nil {
		if c.ID != c.RootID {
			return nil, fail("VALIDATION_ERROR", "只能为根任务设置重复")
		}
		if err = e.repeatTx(tx, RepeatRequest{Command: c, Rule: *c.RepeatRule, Following: c.Following}, m); err != nil {
			return nil, err
		}
	}
	if c.Span != nil {
		if c.ID != c.RootID {
			err = e.refreshDailyTemplateTx(tx, m)
		} else {
			err = e.spanRulesTx(tx, c, m)
		}
		if err != nil {
			return nil, err
		}
	} else if c.RepeatRule == nil && (completionChanged || contains([]string{"create-node", "split", "update", "tags", "reparent", "delete"}, op)) {
		if err = e.refreshDailyTemplateTx(tx, m); err != nil {
			return nil, err
		}
	}
	if err = e.applyReminderRuleTx(tx, c, m, old, op); err != nil {
		return nil, err
	}
	if root, ok := m[c.RootID]; ok {
		if err = syncReminder(tx, root, now); err != nil {
			return nil, err
		}
	} else {
		if _, err = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id=? AND state='pending'", c.RootID); err != nil {
			return nil, err
		}
	}
	if err = e.calendarMutationTx(tx, c, op, old, m); err != nil {
		return nil, err
	}
	if c.Details != nil {
		t, ok := m[c.ID]
		if !ok || !contains([]string{"create", "create-node", "update"}, op) {
			return nil, fail("VALIDATION_ERROR", "此操作不能更新任务详情")
		}
		if err = saveDetailsTx(tx, t, *c.Details, now); err != nil {
			return nil, err
		}
	}
	out := []Task{}
	for _, t := range m {
		out = append(out, t)
	}
	if err = revisionTx(tx); err != nil {
		return nil, err
	}
	if c.CommandID != "" {
		b, _ := json.Marshal(out)
		if _, err = tx.Exec("INSERT INTO command_receipts VALUES(?,?,?,?)", c.CommandID, hash, string(b), now); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err == nil {
		policyChanged := op == "update" && val(old[c.RootID].Postpone) != val(m[c.RootID].Postpone)
		rangeChanged := c.Span != nil && (op != "create" || val(m[c.RootID].Date) < today(e.localNow()))
		if c.RepeatRule != nil || completionChanged || rangeChanged || policyChanged {
			e.lastDay = ""
		}
		e.signal()
	}
	return out, err
}

func (e *Engine) DataDir() string { e.mu.Lock(); defer e.mu.Unlock(); return e.Dir }

func sqliteURI(path string) string {
	absolute, err := filepath.Abs(path)
	if err == nil {
		path = absolute
	}
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}
