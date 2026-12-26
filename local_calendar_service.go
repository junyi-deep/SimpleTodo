package main

import (
	"changeme/internal/localcalendar"
	"changeme/internal/todo"
	"fmt"
	"time"
)

func calendarInterval(from, to string, loc *time.Location) (int64, int64, error) {
	a, err := time.ParseInLocation("2006-01-02", from, loc)
	if err != nil {
		return 0, 0, fmt.Errorf("开始日期无效")
	}
	b, err := time.ParseInLocation("2006-01-02", to, loc)
	if err != nil || b.Before(a) || b.Sub(a) > 370*24*time.Hour {
		return 0, 0, fmt.Errorf("读取日程的范围应在一年内")
	}
	return a.UnixMilli(), b.AddDate(0, 0, 1).UnixMilli(), nil
}
func (s *TodoService) LocalCalendarSources() ([]localcalendar.Calendar, error) {
	if s.core() == nil {
		return nil, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	s.calendarMu.Lock()
	defer s.calendarMu.Unlock()
	r, err := localcalendar.Read(nil, 0, 0, true)
	return r.Calendars, err
}
func (s *TodoService) LocalCalendarState(from, to string) (todo.LocalCalendarState, error) {
	if s.core() == nil {
		return todo.LocalCalendarState{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	a, b, err := calendarInterval(from, to, mustLocation(s.core().Timezone()))
	if err != nil {
		return todo.LocalCalendarState{}, err
	}
	return s.core().LocalCalendarState(a, b)
}
func (s *TodoService) SyncLocalCalendar(from, to string) (todo.LocalCalendarState, error) {
	if s.core() == nil {
		return todo.LocalCalendarState{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	s.calendarMu.Lock()
	defer s.calendarMu.Unlock()
	a, b, err := calendarInterval(from, to, mustLocation(s.core().Timezone()))
	if err != nil {
		return todo.LocalCalendarState{}, err
	}
	state, err := s.core().LocalCalendarState(a, b)
	if err != nil || len(state.Sources) == 0 {
		return state, err
	}
	return s.readLocalCalendar(state.Sources, a, b, "")
}
func (s *TodoService) ConfigureLocalCalendar(ids []string, from, to string) (todo.LocalCalendarState, error) {
	if s.core() == nil {
		return todo.LocalCalendarState{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	s.calendarMu.Lock()
	defer s.calendarMu.Unlock()
	a, b, err := calendarInterval(from, to, mustLocation(s.core().Timezone()))
	if err != nil {
		return todo.LocalCalendarState{}, err
	}
	if len(ids) == 0 {
		err = s.core().SaveLocalCalendar(nil, nil)
		if err != nil {
			return todo.LocalCalendarState{}, err
		}
		return s.core().LocalCalendarState(a, b)
	}
	return s.readLocalCalendar(ids, a, b, "")
}
func (s *TodoService) RetryCalendar(id, from, to string) (todo.LocalCalendarState, error) {
	if s.core() == nil {
		return todo.LocalCalendarState{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	s.calendarMu.Lock()
	defer s.calendarMu.Unlock()
	a, b, err := calendarInterval(from, to, mustLocation(s.core().Timezone()))
	if err != nil {
		return todo.LocalCalendarState{}, err
	}
	state, err := s.core().LocalCalendarState(a, b)
	if err != nil {
		return state, err
	}
	for _, src := range state.Sources {
		if src == id {
			return s.readLocalCalendar(state.Sources, a, b, id)
		}
	}
	return state, fmt.Errorf("该来源已经停用")
}

func (s *TodoService) readLocalCalendar(ids []string, a, b int64, only string) (todo.LocalCalendarState, error) {
	if len(ids) > 50 {
		return todo.LocalCalendarState{}, fmt.Errorf("一次最多选择 50 个日历")
	}
	read := ids
	if only != "" {
		read = []string{only}
	}
	// Include a day either side, for all-day events, cross-midnight journeys and buffers.
	from, until := a-86400000, b+86400000
	r, err := localcalendar.Read(read, from, until, false)
	failures := map[string]string{}
	if err != nil {
		r = localcalendar.Result{}
		if len(read) == 1 {
			failures[read[0]] = err.Error()
		} else {
			// A broken Outlook folder must not prevent other sources refreshing.
			// Check permission once first, before falling back to individual reads.
			if _, probe := localcalendar.Read(nil, 0, 0, false); probe != nil {
				for _, id := range read {
					failures[id] = probe.Error()
				}
			} else {
				for _, id := range read {
					partial, er := localcalendar.Read([]string{id}, from, until, false)
					if er != nil {
						failures[id] = er.Error()
						continue
					}
					r.Calendars = append(r.Calendars, partial.Calendars...)
					r.Events = append(r.Events, partial.Events...)
				}
			}
		}
	}
	known := map[string]bool{}
	for _, c := range r.Calendars {
		known[c.ID] = true
	}
	for _, id := range read {
		if !known[id] && failures[id] == "" {
			failures[id] = "原日历已不可用，请检查账户或权限后重试"
		}
	}
	if err = s.core().CacheCalendars(ids, r, failures, from, until, only); err != nil {
		return todo.LocalCalendarState{}, err
	}
	return s.core().LocalCalendarState(a, b)
}
