package main

import (
	"changeme/internal/todo"
	"fmt"
)

func (s *TodoService) CalendarEdit(c todo.Command) ([]todo.Task, error) {
	e := s.core()
	if e == nil {
		return nil, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.CalendarEdit(c)
}
func (s *TodoService) CalendarCreateDays(command, title string, days []string) ([]todo.Task, error) {
	e := s.core()
	if e == nil {
		return nil, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.CalendarCreateDays(command, title, days)
}
func (s *TodoService) CalendarExtras(from, to string) (todo.CalendarExtras, error) {
	e := s.core()
	if e == nil {
		return todo.CalendarExtras{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.CalendarExtras(from, to)
}
func (s *TodoService) CalendarHours() (todo.CalendarHours, error) {
	e := s.core()
	if e == nil {
		return todo.CalendarHours{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.CalendarHours()
}
func (s *TodoService) SaveCalendarHours(h todo.CalendarHours) error {
	e := s.core()
	if e == nil {
		return fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.SaveCalendarHours(h)
}
func (s *TodoService) CalendarPrivacy(id string, busy bool) error {
	s.calendarMu.Lock()
	defer s.calendarMu.Unlock()
	e := s.core()
	if e == nil {
		return fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.CalendarPrivacy(id, busy)
}
func (s *TodoService) CalendarAvailability(day string) (todo.Availability, error) {
	e := s.core()
	if e == nil {
		return todo.Availability{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.CalendarAvailability(day)
}

func (s *TodoService) GanttTasks() ([]todo.Task, error) {
	e := s.core()
	if e == nil {
		return nil, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.GanttTasks()
}

func (s *TodoService) PlanHistory(id string) ([]todo.PlanChange, error) {
	e := s.core()
	if e == nil {
		return nil, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.PlanHistory(id)
}
func (s *TodoService) DailyPlan(day string) (todo.DailyPlan, error) {
	e := s.core()
	if e == nil {
		return todo.DailyPlan{}, fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.DailyPlan(day)
}
func (s *TodoService) SkipDay(c todo.Command) error {
	e := s.core()
	if e == nil {
		return fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.SkipDay(c)
}
func (s *TodoService) DayPriority(day string, ids []string) error {
	e := s.core()
	if e == nil {
		return fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.DayPriority(day, ids)
}
func (s *TodoService) WorkdayOverride(day, kind string) error {
	e := s.core()
	if e == nil {
		return fmt.Errorf("RECOVERY_REQUIRED: 请先恢复数据库")
	}
	return e.WorkdayOverride(day, kind)
}
