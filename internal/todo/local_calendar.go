package todo

import (
	"changeme/internal/localcalendar"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type CalendarSourceState struct {
	localcalendar.Calendar
	BusyOnly bool   `json:"busyOnly"`
	LastSync int64  `json:"lastSync"`
	From     int64  `json:"from"`
	Until    int64  `json:"until"`
	Error    string `json:"error"`
}
type LocalCalendarState struct {
	Sources  []string              `json:"sources"`
	LastSync int64                 `json:"lastSync"`
	Events   []localcalendar.Event `json:"events"`
	Details  []CalendarSourceState `json:"details"`
	Stale    bool                  `json:"stale"`
}

func (e *Engine) LocalCalendarState(from, to int64) (LocalCalendarState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calendarState(from, to)
}
func (e *Engine) calendarState(from, to int64) (LocalCalendarState, error) {
	out := LocalCalendarState{Sources: []string{}, Events: []localcalendar.Event{}, Details: []CalendarSourceState{}}
	var raw string
	if err := e.db.QueryRow("SELECT sources_json,last_sync FROM local_calendar_config WHERE id=1").Scan(&raw, &out.LastSync); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out.Sources); err != nil {
		return out, err
	}
	rows, err := e.db.Query("SELECT id,name,account,busy_only,synced,covered_from,covered_until,error FROM calendar_sources ORDER BY account,name")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var src CalendarSourceState
		if err = rows.Scan(&src.ID, &src.Name, &src.Source, &src.BusyOnly, &src.LastSync, &src.From, &src.Until, &src.Error); err != nil {
			return out, err
		}
		if src.Error != "" || src.From > from || src.Until < to || e.now().UnixMilli()-src.LastSync > int64(10*time.Minute/time.Millisecond) {
			out.Stale = true
		}
		out.Details = append(out.Details, src)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = e.db.Query("SELECT event_json FROM local_calendar_events WHERE start_at<? AND end_at>? ORDER BY start_at,id", to, from)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var event localcalendar.Event
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		if err = json.Unmarshal([]byte(raw), &event); err != nil {
			return out, err
		}
		out.Events = append(out.Events, event)
	}
	return out, rows.Err()
}

// SaveLocalCalendar replaces the entire selection. An explicit removal also
// erases the source's cached meetings and task links (never the user tasks).
func (e *Engine) SaveLocalCalendar(ids []string, events []localcalendar.Event) error {
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	for _, ev := range events {
		if !selected[ev.CalendarID] {
			return fail("VALIDATION_ERROR", "日历不在所选来源中")
		}
	}
	return e.CacheCalendars(ids, localcalendar.Result{Events: events}, nil, 0, 0, "")
}

func (e *Engine) CacheCalendars(ids []string, res localcalendar.Result, failures map[string]string, from, until int64, only string) error {
	if len(ids) > 50 || len(res.Events) > 10000 {
		return fail("VALIDATION_ERROR", "本机日历数据过多")
	}
	names := map[string]localcalendar.Calendar{}
	for _, src := range res.Calendars {
		names[src.ID] = src
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if ids == nil {
		ids = []string{}
	}
	raw, _ := json.Marshal(ids)
	now := e.now().UnixMilli()
	for _, table := range []string{"local_calendar_events", "calendar_links", "calendar_sources"} {
		key := "calendar_id"
		if table == "calendar_sources" {
			key = "id"
		}
		if _, err = tx.Exec("DELETE FROM "+table+" WHERE "+key+" NOT IN (SELECT value FROM json_each(?))", string(raw)); err != nil {
			return err
		}
	}
	newSync := false
	selected := map[string]bool{}
	for _, id := range ids {
		if id == "" || len(id) > 4096 || selected[id] {
			return fail("VALIDATION_ERROR", "日历标识无效")
		}
		selected[id] = true
		if only != "" && only != id {
			continue
		}
		src := names[id]
		if _, err = tx.Exec(`INSERT INTO calendar_sources(id,name,account,error) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=coalesce(nullif(excluded.name,''),name),account=coalesce(nullif(excluded.account,''),account),error=excluded.error`, id, src.Name, src.Source, failures[id]); err != nil {
			return err
		}
		if failures[id] != "" {
			continue
		}
		var privacy bool
		if err = tx.QueryRow("SELECT busy_only FROM calendar_sources WHERE id=?", id).Scan(&privacy); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM local_calendar_events WHERE calendar_id=?", id); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE calendar_sources SET synced=?,covered_from=?,covered_until=? WHERE id=?", now, from, until, id); err != nil {
			return err
		}
		// A missing occurrence is considered cancelled only within a successful
		// refresh, and only if the old occurrence was inside the queried interval.
		if _, err = tx.Exec("UPDATE calendar_links SET cancelled=1,new_start=NULL,new_end=NULL WHERE calendar_id=? AND event_start<? AND event_end>?", id, until, from); err != nil {
			return err
		}
		for _, ev := range res.Events {
			if ev.CalendarID != id {
				continue
			}
			if ev.ID == "" || len(ev.Title) > 5000 || len(ev.Location) > 5000 || ev.End < ev.Start {
				return fail("VALIDATION_ERROR", "本机日程数据无效")
			}
			if ev.End == ev.Start {
				ev.End++
			}
			if ev.AllDay && ev.Day != "" && ev.Until != "" {
				start, a := time.ParseInLocation(time.DateOnly, ev.Day, e.location())
				end, b := time.ParseInLocation(time.DateOnly, ev.Until, e.location())
				if a == nil && b == nil && end.After(start) {
					ev.Start = start.UnixMilli()
					ev.End = end.UnixMilli()
				}
			}
			if privacy {
				ev.Title = "忙碌"
				ev.Location = ""
			}
			if ev.StableID == "" {
				ev.StableID = ev.ID
			}
			b, _ := json.Marshal(ev)
			if _, err = tx.Exec("INSERT INTO local_calendar_events VALUES(?,?,?,?,?)", ev.ID, id, ev.Start, ev.End, string(b)); err != nil {
				return fmt.Errorf("保存本机日程失败：%w", err)
			}
			if _, err = tx.Exec("UPDATE calendar_links SET new_start=?,new_end=?,cancelled=0 WHERE calendar_id=? AND event_key=?", ev.Start, ev.End, id, ev.StableID); err != nil {
				return err
			}
		}
		newSync = true
	}
	if _, err = tx.Exec("UPDATE local_calendar_config SET sources_json=?, last_sync=CASE WHEN ? THEN 0 WHEN ? THEN ? ELSE last_sync END WHERE id=1", string(raw), len(ids) == 0, newSync, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Enabling privacy is immediate, even when a source is currently unavailable.
// Turning it off does not recover details until the next successful refresh.
func (e *Engine) CalendarPrivacy(id string, enabled bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if id == "" || len(id) > 4096 {
		return fail("VALIDATION_ERROR", "日历标识无效")
	}
	if _, err = tx.Exec(`INSERT INTO calendar_sources(id,name,account,busy_only) VALUES (?,'','',?) ON CONFLICT(id) DO UPDATE SET busy_only=excluded.busy_only`, id, enabled); err != nil {
		return err
	}
	if enabled {
		if _, err = tx.Exec(`UPDATE local_calendar_events SET event_json=json_set(event_json,'$.title','忙碌','$.location','') WHERE calendar_id=?`, id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		e.signal()
	}
	return err
}

type CalendarHours struct {
	Start      int `json:"start"`
	End        int `json:"end"`
	LunchStart int `json:"lunchStart"`
	LunchEnd   int `json:"lunchEnd"`
	Before     int `json:"before"`
	After      int `json:"after"`
}
type ClockSlot struct {
	Start int `json:"start"`
	End   int `json:"end"`
}
type Availability struct {
	Date    string      `json:"date"`
	Slots   []ClockSlot `json:"slots"`
	Minutes int         `json:"minutes"`
	Stale   bool        `json:"stale"`
}

func readHours(db *sql.DB) (CalendarHours, error) {
	var h CalendarHours
	err := db.QueryRow("SELECT work_start,work_end,lunch_start,lunch_end,buffer_before,buffer_after FROM calendar_preferences WHERE id=1").Scan(&h.Start, &h.End, &h.LunchStart, &h.LunchEnd, &h.Before, &h.After)
	return h, err
}
func (e *Engine) CalendarHours() (CalendarHours, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return readHours(e.db)
}
func (e *Engine) SaveCalendarHours(h CalendarHours) error {
	if h.Start < 0 || h.Start >= h.End || h.End > 1440 || h.LunchStart < 0 || h.LunchStart > h.LunchEnd || h.LunchEnd > 1440 || h.Before < 0 || h.After < 0 || h.After > 240 || h.Before > 240 {
		return fail("VALIDATION_ERROR", "请检查工作时间、午休及会议留白（0 至 240 分钟）")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.db.Exec("UPDATE calendar_preferences SET work_start=?,work_end=?,lunch_start=?,lunch_end=?,buffer_before=?,buffer_after=? WHERE id=1", h.Start, h.End, h.LunchStart, h.LunchEnd, h.Before, h.After)
	if err == nil {
		e.signal()
	}
	return err
}
func (e *Engine) CalendarAvailability(day string) (Availability, error) {
	out := Availability{Date: day, Slots: []ClockSlot{}}
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := time.ParseInLocation(time.DateOnly, day, e.location())
	if err != nil {
		return out, fail("VALIDATION_ERROR", "日期无效")
	}
	h, err := readHours(e.db)
	if err != nil {
		return out, err
	}
	end := d.AddDate(0, 0, 1)
	state, err := e.calendarState(d.Add(time.Duration(-h.Before-h.After)*time.Minute).UnixMilli(), end.Add(time.Duration(h.Before+h.After)*time.Minute).UnixMilli())
	if err != nil {
		return out, err
	}
	out.Stale = state.Stale
	blocked := [1440]bool{}
	mark := func(a, b int) {
		for i := max(0, a); i < min(1440, b); i++ {
			blocked[i] = true
		}
	}
	mark(h.LunchStart, h.LunchEnd)
	minute := func(t time.Time) int {
		if t.Before(d) {
			return 0
		}
		if !t.Before(end) {
			return 1440
		}
		return t.Hour()*60 + t.Minute()
	}
	for _, ev := range state.Events {
		if ev.Free {
			continue
		}
		a, b := time.UnixMilli(ev.Start).In(e.location()), time.UnixMilli(ev.End).In(e.location())
		mark(minute(a.Add(-time.Duration(h.Before)*time.Minute)), minute(b.Add(time.Duration(h.After)*time.Minute+time.Minute-time.Millisecond)))
	}
	for i := h.Start; i < h.End; {
		if blocked[i] {
			i++
			continue
		}
		a := i
		for i < h.End && !blocked[i] {
			i++
		}
		out.Slots = append(out.Slots, ClockSlot{Start: a, End: i})
		out.Minutes += i - a
	}
	return out, nil
}
