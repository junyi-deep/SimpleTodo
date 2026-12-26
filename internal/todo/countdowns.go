package todo

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const countdownColumns = "id,name,all_day,anchor_local_date,anchor_local_time,target_at,timezone,repeat_frequency,enabled,reminder_offset_seconds,generation,alarm_time,short_month,archived,on_calendar"

type CountdownDate struct {
	Target int64 `json:"target"`
	Fire   int64 `json:"fire"`
}

func scanCountdown(row scanner) (c Countdown, err error) {
	err = row.Scan(&c.ID, &c.Name, &c.AllDay, &c.AnchorDate, &c.AnchorTime, &c.Target, &c.Zone, &c.Frequency, &c.Enabled, &c.Offset, &c.Generation, &c.Alarm, &c.ShortMonth, &c.Archived, &c.OnCalendar)
	return
}
func countdowns(db interface {
	Query(string, ...any) (*sql.Rows, error)
}) ([]Countdown, error) {
	rows, err := db.Query("SELECT " + countdownColumns + " FROM countdowns ORDER BY target_at,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Countdown{}
	for rows.Next() {
		c, er := scanCountdown(rows)
		if er != nil {
			return nil, er
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (e *Engine) Countdowns() ([]Countdown, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return countdowns(e.db)
}
func validCountdownOptions(c Countdown) bool {
	if !contains([]string{"none", "daily", "weekly", "monthly", "yearly"}, c.Frequency) || c.Offset < 0 || c.Offset > 366*86400 || !contains([]string{"", "last", "skip"}, c.ShortMonth) {
		return false
	}
	if c.Alarm != "" {
		if _, err := time.Parse("15:04", c.Alarm); err != nil {
			return false
		}
	}
	return !c.Archived || (!c.Enabled && c.Frequency == "none")
}
func (c Countdown) location() *time.Location {
	if z, err := time.LoadLocation(c.Zone); err == nil && c.Zone != "" {
		return z
	}
	return time.Local
}
func (c Countdown) ended(now time.Time) bool {
	if c.AllDay {
		z := c.location()
		return today(time.UnixMilli(c.Target).In(z)) < today(now.In(z))
	}
	return c.Target <= now.UnixMilli()
}

// Anchor every occurrence to the original date. Jan 31 -> Feb 28 -> Mar 31,
// and leap years are never permanently clipped by a shorter year.
func (c Countdown) occurrences(after int64, limit int) ([]CountdownDate, error) {
	if !validCountdownOptions(c) {
		return nil, fail("VALIDATION_ERROR", "倒计时配置不正确")
	}
	zone := c.location()
	anchor, err := wallTime(c.AnchorDate, c.AnchorTime, zone)
	if err != nil {
		return nil, err
	}
	threshold := time.UnixMilli(after).In(zone)
	months := (threshold.Year()-anchor.Year())*12 + int(threshold.Month()-anchor.Month())
	deltaDays := int(threshold.Sub(anchor).Hours() / 24)
	n := 0
	switch c.Frequency {
	case "yearly":
		n = max(0, months/12-1)
	case "monthly":
		n = max(0, months-1)
	case "daily":
		n = max(0, deltaDays-1)
	case "weekly":
		n = max(0, deltaDays/7-1)
	}
	out := []CountdownDate{}
	for attempts := 0; len(out) < limit && attempts < limit*10+20; attempts++ {
		t := anchor
		switch c.Frequency {
		case "none":
			t = time.UnixMilli(c.Target).In(zone)
		case "daily":
			t = anchor.AddDate(0, 0, n)
		case "weekly":
			t = anchor.AddDate(0, 0, 7*n)
		case "monthly", "yearly":
			m := n
			if c.Frequency == "yearly" {
				m *= 12
			}
			base := time.Date(anchor.Year(), anchor.Month()+time.Month(m), 1, 12, 0, 0, 0, zone)
			last := base.AddDate(0, 1, -1).Day()
			if anchor.Day() > last && c.ShortMonth == "skip" {
				n++
				continue
			}
			t = base.AddDate(0, 0, min(anchor.Day(), last)-1)
		}
		if c.Frequency != "none" {
			t, err = wallTime(today(t), c.AnchorTime, zone)
			if err != nil {
				return nil, err
			}
			if n == 0 && c.Target >= t.UnixMilli() && c.Target < t.Add(time.Minute).UnixMilli() {
				t = time.UnixMilli(c.Target).In(zone)
			}
		}
		if t.UnixMilli() >= after {
			alarm := t
			if c.AllDay {
				clock := c.Alarm
				if clock == "" {
					clock = "00:00"
				}
				alarm, err = wallTime(today(t), clock, zone)
				if err != nil {
					return nil, err
				}
			}
			// Calendar days preserve local clock time through daylight saving changes.
			alarm = alarm.AddDate(0, 0, -c.Offset/86400).Add(-time.Duration(c.Offset%86400) * time.Second)
			out = append(out, CountdownDate{t.UnixMilli(), alarm.UnixMilli()})
		}
		if c.Frequency == "none" {
			break
		}
		n++
	}
	return out, nil
}
func (e *Engine) prepareCountdown(c Countdown) (Countdown, error) {
	if !validCountdownOptions(c) || c.Target <= 0 || c.Target > 253402214400000 {
		return c, fail("VALIDATION_ERROR", "倒计时配置不正确")
	}
	if c.ShortMonth == "" {
		c.ShortMonth = "last"
	}
	if c.Alarm == "" {
		c.Alarm = "09:00"
	}
	t := time.UnixMilli(c.Target).In(e.location())
	if c.AllDay {
		t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, e.location())
		c.Target = t.UnixMilli()
	}
	c.AnchorDate = t.Format(time.DateOnly)
	c.AnchorTime = t.Format("15:04")
	c.Zone = e.Timezone()
	if c.ID != "" {
		old, err := scanCountdown(e.db.QueryRow("SELECT "+countdownColumns+" FROM countdowns WHERE id=?", c.ID))
		if err != nil {
			return c, fail("NOT_FOUND", "倒计时不存在，请刷新后重试")
		}
		if c.Generation != 0 && old.Generation != c.Generation {
			return c, fail("CONFLICT", "倒计时已改变，请刷新后重试")
		}
		if c.Frequency == old.Frequency && c.Target == old.Target && c.AllDay == old.AllDay {
			c.AnchorDate = old.AnchorDate
			c.AnchorTime = old.AnchorTime
			c.Zone = old.Zone
		}
		c.Generation = old.Generation
	}
	return c, nil
}
func (e *Engine) CountdownPreview(c Countdown) ([]CountdownDate, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.prepareCountdown(c)
	if err != nil {
		return nil, err
	}
	return c.occurrences(c.Target, 3)
}
func enqueueCountdown(tx *sql.Tx, c Countdown, now int64) error {
	if !c.Enabled || c.Archived {
		return nil
	}
	// A long advance can outlive one cycle. Queue neighbouring cycles before
	// the current target rolls over, including the next non-past reminder.
	dates, err := c.occurrences(c.Target, 2+c.Offset/86400)
	if err != nil {
		return err
	}
	for _, d := range dates {
		if d.Fire < now && d.Target != c.Target {
			continue
		}
		_, err = tx.Exec(`INSERT INTO notification_jobs(id,source_type,source_id,generation,cycle_key,fire_at,state,title)
   VALUES(?,'countdown',?,?,?,?,'pending',?) ON CONFLICT(source_type,source_id,generation,cycle_key)
   DO UPDATE SET state=CASE WHEN notification_jobs.state='cancelled' AND excluded.fire_at>? THEN 'pending' ELSE notification_jobs.state END,
   title=excluded.title`, ID(), c.ID, c.Generation, fmt.Sprint(d.Target), d.Fire, "事项提醒 · "+c.Name, now)
		if err != nil {
			return err
		}
		if d.Fire > now+7*86400000 {
			break
		}
	}
	return nil
}
func saveCountdown(tx *sql.Tx, c Countdown, now int64) error {
	if c.ShortMonth == "" {
		c.ShortMonth = "last"
	}
	if c.Alarm == "" {
		c.Alarm = "00:00"
	}
	_, err := tx.Exec(`INSERT INTO countdowns(`+countdownColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET name=excluded.name,all_day=excluded.all_day,anchor_local_date=excluded.anchor_local_date,anchor_local_time=excluded.anchor_local_time,target_at=excluded.target_at,timezone=excluded.timezone,repeat_frequency=excluded.repeat_frequency,enabled=excluded.enabled,reminder_offset_seconds=excluded.reminder_offset_seconds,generation=excluded.generation,alarm_time=excluded.alarm_time,short_month=excluded.short_month,archived=excluded.archived,on_calendar=excluded.on_calendar`, c.ID, c.Name, c.AllDay, c.AnchorDate, c.AnchorTime, c.Target, c.Zone, c.Frequency, c.Enabled, c.Offset, c.Generation, c.Alarm, c.ShortMonth, c.Archived, c.OnCalendar)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='countdown' AND source_id=? AND state IN ('pending','quiet') AND (generation<>? OR ?=0)", c.ID, c.Generation, c.Enabled); err != nil {
		return err
	}
	return enqueueCountdown(tx, c, now)
}
func (e *Engine) SaveCountdown(c Countdown) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len([]rune(c.Name)) > 500 {
		return fail("VALIDATION_ERROR", "请填写事项名称")
	}
	c, err := e.prepareCountdown(c)
	if err != nil {
		return err
	}
	if c.Archived {
		if c.ID == "" || !c.ended(e.localNow()) {
			return fail("VALIDATION_ERROR", "仅可归档已结束的单次事项")
		}
	} else if c.ended(e.localNow()) {
		return fail("VALIDATION_ERROR", "请选择今天或未来的目标")
	}
	if c.ID == "" {
		c.ID = ID()
	}
	c.Generation++
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = saveCountdown(tx, c, e.now().UnixMilli()); err != nil {
		return err
	}
	return e.timeCommit(tx)
}
func (e *Engine) DeleteCountdown(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE notification_jobs SET state='cancelled' WHERE source_type='countdown' AND source_id=? AND state IN ('pending','quiet')", id); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM countdowns WHERE id=?", id); err != nil {
		return err
	}
	return e.timeCommit(tx)
}
func (e *Engine) advanceCountdowns(now time.Time) error {
	rows, err := e.db.Query("SELECT "+countdownColumns+" FROM countdowns WHERE repeat_frequency<>'none' AND target_at<=? AND archived=0", now.UnixMilli())
	if err != nil {
		return err
	}
	var advancing []Countdown
	for rows.Next() {
		c, er := scanCountdown(rows)
		if er != nil {
			rows.Close()
			return er
		}
		if !c.ended(now) {
			continue
		}
		after := now.UnixMilli() + 1
		if c.AllDay {
			d := now.In(c.location())
			after = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, d.Location()).UnixMilli()
		}
		dates, er := c.occurrences(after, 1)
		if er != nil {
			rows.Close()
			return er
		}
		if len(dates) == 1 {
			c.Target = dates[0].Target
			advancing = append(advancing, c)
		}
	}
	if err = rows.Close(); err != nil || len(advancing) == 0 {
		return err
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range advancing {
		if err = saveCountdown(tx, c, now.UnixMilli()); err != nil {
			return err
		}
	}
	return e.timeCommit(tx)
}
