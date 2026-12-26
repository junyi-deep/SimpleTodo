package main

import "changeme/internal/todo"

func registerCalendar(methods map[string]any, e *todo.Engine) {
	methods["PlanHistory"] = e.PlanHistory
	methods["SkipDay"] = e.SkipDay
	methods["DailyPlan"] = e.DailyPlan
	methods["DayPriority"] = e.DayPriority
	methods["WorkdayOverride"] = e.WorkdayOverride
	methods["CalendarEdit"] = e.CalendarEdit
	methods["CalendarCreateDays"] = e.CalendarCreateDays
	methods["CalendarExtras"] = e.CalendarExtras
	methods["GanttTasks"] = e.GanttTasks
	methods["CalendarHours"] = e.CalendarHours
	methods["SaveCalendarHours"] = e.SaveCalendarHours
	methods["CalendarPrivacy"] = e.CalendarPrivacy
	methods["CalendarAvailability"] = e.CalendarAvailability
	methods["RetryCalendar"] = func(id, from, to string) (todo.LocalCalendarState, error) { return e.LocalCalendarState(0, 1<<62) }
}
