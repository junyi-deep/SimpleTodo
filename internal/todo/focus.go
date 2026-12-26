package todo

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const focusColumns = "id,task_id,task_title_snapshot,duration_seconds,remaining_seconds,deadline_at,state,started_at,finished_at,net_seconds,adjusted,is_break,away_seconds"

func scanFocus(row scanner) (f Focus, err error) {
	err = row.Scan(&f.ID, &f.TaskID, &f.Title, &f.Duration, &f.Remaining, &f.Deadline, &f.State, &f.StartedAt, &f.FinishedAt, &f.NetSeconds, &f.Adjusted, &f.Break, &f.Away)
	return
}
func insertFocus(tx *sql.Tx, f Focus) error {
	_, err := tx.Exec("INSERT INTO focus_sessions("+focusColumns+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", f.ID, f.TaskID, f.Title, f.Duration, f.Remaining, f.Deadline, f.State, f.StartedAt, f.FinishedAt, f.NetSeconds, f.Adjusted, f.Break, f.Away)
	return err
}
func (e *Engine) ActiveFocus() (*Focus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return activeFocus(e.db)
}
func activeFocus(db interface{ QueryRow(string, ...any) *sql.Row }) (*Focus, error) {
	f, err := scanFocus(db.QueryRow("SELECT " + focusColumns + " FROM focus_sessions WHERE state IN ('running','paused') LIMIT 1"))
	if err == sql.ErrNoRows {
		f, err = scanFocus(db.QueryRow("SELECT " + focusColumns + " FROM focus_sessions ORDER BY started_at DESC,rowid DESC LIMIT 1"))
	}
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &f, err
}

func (e *Engine) timeCommit(tx *sql.Tx) error {
	if err := revisionTx(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	e.signal()
	return nil
}
func (e *Engine) FocusAction(action string, minutes int, taskID *string) (*Focus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f, err := activeFocus(tx)
	if err != nil {
		return nil, err
	}
	now := e.now().UnixMilli()
	active := f != nil && (f.State == "running" || f.State == "paused")
	switch action {
	case "start", "break", "extend":
		if active {
			return nil, fail("CONFLICT", "已有专注，请先继续或停止")
		}
		if minutes < 1 || minutes > 180 {
			return nil, fail("VALIDATION_ERROR", "专注时长为 1—180 分钟")
		}
		title := "自由专注"
		if action == "break" {
			title = "休息"
			taskID = nil
		}
		if taskID != nil {
			if err = e.materializeTx(tx, *taskID); err != nil {
				return nil, err
			}
			if err = tx.QueryRow("SELECT title FROM tasks WHERE id=? AND status='pending'", *taskID).Scan(&title); err != nil {
				return nil, fail("NOT_FOUND", "关联任务已完成或不存在")
			}
			if _, err = tx.Exec("DELETE FROM focus_queue WHERE task_id=?", *taskID); err != nil {
				return nil, err
			}
		}
		if action == "start" {
			if _, err = tx.Exec("UPDATE settings SET value_json=? WHERE key='focusMinutes'", fmt.Sprint(minutes)); err != nil {
				return nil, err
			}
		}
		f = &Focus{ID: ID(), TaskID: taskID, Title: title, Duration: minutes * 60, Remaining: minutes * 60, Deadline: now + int64(minutes)*60000, State: "running", StartedAt: now, Break: action == "break"}
		if err = insertFocus(tx, *f); err != nil {
			return nil, err
		}
	case "pause", "stop":
		if !active || (action == "pause" && f.State != "running") {
			return nil, fail("CONFLICT", "专注已结束或已暂停")
		}
		if f.State == "running" {
			f.Remaining = min(f.Remaining, max(0, int((f.Deadline-now+999)/1000)))
			f.NetSeconds = f.Duration - f.Remaining
		}
		switch {
		case f.Remaining == 0:
			f.State = "completed"
			f.FinishedAt = ptr(f.Deadline)
		case action == "pause":
			f.State = "paused"
		default:
			f.State = "stopped"
			f.FinishedAt = ptr(now)
		}
	case "resume":
		if !active || f.State != "paused" {
			return nil, fail("CONFLICT", "没有暂停的专注")
		}
		f.State = "running"
		f.Deadline = now + int64(f.Remaining)*1000
	default:
		return nil, fail("VALIDATION_ERROR", "未知操作")
	}
	if _, err = tx.Exec("UPDATE focus_sessions SET remaining_seconds=?,deadline_at=?,state=?,finished_at=?,net_seconds=? WHERE id=?", f.Remaining, f.Deadline, f.State, f.FinishedAt, f.NetSeconds, f.ID); err != nil {
		return nil, err
	}
	if f.State != "completed" {
		if _, err = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='focus' AND source_id=? AND state IN ('pending','quiet')", f.ID); err != nil {
			return nil, err
		}
	}
	if f.State == "running" {
		title := "专注完成 · " + f.Title
		if f.Break {
			title = "休息结束，可以开始下一段专注"
		}
		_, err = tx.Exec("INSERT INTO notification_jobs(id,source_type,source_id,generation,cycle_key,fire_at,state,title) VALUES(?,'focus',?,?,?,?,'pending',?) ON CONFLICT(source_type,source_id,generation,cycle_key) DO UPDATE SET state='pending',fire_at=excluded.fire_at", ID(), f.ID, 0, fmt.Sprint(f.Deadline), f.Deadline, title)
		if err != nil {
			return nil, err
		}
	}
	return f, e.timeCommit(tx)
}

// Mark only the overlap with a running session. A timer may already have expired
// while the machine was asleep. No time is discarded without an explicit choice.
func (e *Engine) MarkFocusAway(id string, from, to int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if to-from < 15000 {
		return nil
	}
	result, err := e.db.Exec(`UPDATE focus_sessions SET away_seconds=min(duration_seconds,away_seconds+max(0,(min(deadline_at,?)-max(started_at,?))/1000)) WHERE id=? AND state IN ('running','completed') AND deadline_at>? AND is_break=0`, to, from, id, from)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n > 0 {
		e.signal()
	}
	return nil
}
func (e *Engine) ResolveAway(id string, deduct bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := scanFocus(tx.QueryRow("SELECT "+focusColumns+" FROM focus_sessions WHERE id=? AND away_seconds>0", id))
	if err != nil {
		return fail("CONFLICT", "已处理这段离席记录")
	}
	if deduct {
		f.Adjusted = true
		if f.State == "running" {
			f.Deadline += int64(f.Away) * 1000
			if _, err = tx.Exec("UPDATE notification_jobs SET fire_at=? WHERE source_type='focus' AND source_id=? AND state='pending'", f.Deadline, id); err != nil {
				return err
			}
		} else {
			f.NetSeconds = max(0, f.NetSeconds-f.Away)
			f.Remaining = f.Duration - f.NetSeconds
		}
	}
	if _, err = tx.Exec("UPDATE focus_sessions SET net_seconds=?,remaining_seconds=?,deadline_at=?,adjusted=?,away_seconds=0 WHERE id=?", f.NetSeconds, f.Remaining, f.Deadline, f.Adjusted, id); err != nil {
		return err
	}
	return e.timeCommit(tx)
}

type FocusChoice struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Path   string `json:"path"`
	Date   string `json:"date"`
	Queued bool   `json:"queued"`
}

func (e *Engine) FocusChoices(search string) ([]FocusChoice, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	day := today(e.localNow())
	// Keep one actionable occurrence of each logical task, preferring today's.
	rows, err := e.db.Query(`WITH ranked AS (
 SELECT t.id,t.title,r.planned_date,t.sort_order,p.title AS parent,g.title AS grand,gg.title AS great,CASE WHEN gg.parent_id IS NOT NULL THEN r.title END AS top,q.position,
 row_number() OVER (PARTITION BY coalesce(nullif(t.logical_id,''),t.id)
 ORDER BY q.position IS NULL, r.planned_date=? DESC,r.planned_date>=? DESC,
 CASE WHEN r.planned_date>=? THEN r.planned_date END,r.planned_date DESC) AS n
 FROM tasks t JOIN tasks r ON r.id=t.root_id
 LEFT JOIN tasks p ON t.parent_id=p.id LEFT JOIN tasks g ON p.parent_id=g.id LEFT JOIN tasks gg ON g.parent_id=gg.id
 LEFT JOIN focus_queue q ON q.task_id=t.id AND q.day=?
 WHERE t.status='pending' AND r.status='pending'
 AND NOT EXISTS (SELECT 1 FROM repeat_series s WHERE s.id=r.series_id AND s.stopped_from<=? AND NOT (r.is_exception=1 AND r.planned_date>s.stopped_from))
 AND (?='' OR instr(lower(t.title||' '||coalesce(p.title,'')||' '||coalesce(g.title,'')||' '||coalesce(gg.title,'')||' '||r.title||' '||coalesce(r.planned_date,'')),lower(?))>0 OR q.position IS NOT NULL))
 SELECT id,title,coalesce(planned_date,''),coalesce(parent,''),coalesce(grand,''),coalesce(great,''),coalesce(top,''),position IS NOT NULL
 FROM ranked WHERE n=1 ORDER BY position IS NULL,position,planned_date=? DESC,planned_date DESC,sort_order,id LIMIT 500`, day, day, day, day, day, search, search, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FocusChoice{}
	for rows.Next() {
		var c FocusChoice
		var p, g, gg, top string
		if err = rows.Scan(&c.ID, &c.Title, &c.Date, &p, &g, &gg, &top, &c.Queued); err != nil {
			return nil, err
		}
		for _, part := range []string{top, gg, g, p} {
			if part != "" {
				if c.Path != "" {
					c.Path += " / "
				}
				c.Path += part
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (e *Engine) SaveFocusQueue(ids []string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(ids) > 50 {
		return fail("VALIDATION_ERROR", "队列最多保留 50 项")
	}
	day := today(e.localNow())
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM focus_queue WHERE day<=?", day); err != nil {
		return err
	}
	for i, id := range ids {
		res, er := tx.Exec(`INSERT INTO focus_queue SELECT ?,t.id,? FROM tasks t JOIN tasks r ON r.id=t.root_id WHERE t.status='pending' AND r.status='pending' AND r.planned_date=? AND t.id=?`, day, i, day, id)
		if er != nil {
			return er
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fail("CONFLICT", "仅可加入今天未完成的任务，请刷新队列")
		}
	}
	return e.timeCommit(tx)
}
func (e *Engine) FocusHistory(day string) ([]Focus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	at, err := time.ParseInLocation(time.DateOnly, day, e.location())
	if err != nil {
		return nil, err
	}
	rows, err := e.db.Query("SELECT "+focusColumns+" FROM focus_sessions WHERE started_at>=? AND started_at<? AND state IN ('completed','stopped') ORDER BY started_at DESC", at.UnixMilli(), at.AddDate(0, 0, 1).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Focus{}
	for rows.Next() {
		f, er := scanFocus(rows)
		if er != nil {
			return nil, er
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

type FocusCorrection struct {
	ID        string  `json:"id"`
	StartedAt int64   `json:"startedAt"`
	TaskID    *string `json:"taskId"`
	Seconds   int     `json:"seconds"`
}

func (e *Engine) CorrectFocus(c FocusCorrection) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c.Seconds < 1 || c.Seconds > 10800 {
		return fail("VALIDATION_ERROR", "专注时长须为 1 秒到 180 分钟")
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	title := "自由专注"
	if c.TaskID != nil {
		if err = tx.QueryRow("SELECT title FROM tasks WHERE id=? AND status<>'skipped'", *c.TaskID).Scan(&title); err != nil {
			return fail("NOT_FOUND", "任务不存在")
		}
	}
	if strings.TrimSpace(c.ID) == "" {
		end := c.StartedAt + int64(c.Seconds)*1000
		if c.StartedAt <= 0 || end > e.now().UnixMilli() || end < c.StartedAt {
			return fail("VALIDATION_ERROR", "补记的时间须在当前时刻之前")
		}
		f := Focus{ID: ID(), TaskID: c.TaskID, Title: title, Duration: max(60, c.Seconds), NetSeconds: c.Seconds, Remaining: max(0, 60-c.Seconds), State: "stopped", StartedAt: c.StartedAt, FinishedAt: &end, Deadline: end, Adjusted: true}
		if err = insertFocus(tx, f); err != nil {
			return err
		}
	} else {
		res, er := tx.Exec("UPDATE focus_sessions SET task_id=?,task_title_snapshot=?,net_seconds=?,remaining_seconds=duration_seconds-?,adjusted=1,away_seconds=0 WHERE id=? AND state IN ('completed','stopped') AND net_seconds>=? AND is_break=0", c.TaskID, title, c.Seconds, c.Seconds, c.ID, c.Seconds)
		if er != nil {
			return er
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fail("CONFLICT", "只能缩短已结束的专注时长")
		}
	}
	return e.timeCommit(tx)
}
