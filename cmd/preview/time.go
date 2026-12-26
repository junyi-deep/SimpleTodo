package main

import "changeme/internal/todo"

func registerTime(methods map[string]any, e *todo.Engine) {
	methods["CaptureTitles"] = e.CaptureTitles
	methods["FocusChoices"] = e.FocusChoices
	methods["FocusHistory"] = e.FocusHistory
	methods["SaveFocusQueue"] = e.SaveFocusQueue
	methods["ResolveAway"] = e.ResolveAway
	methods["CorrectFocus"] = e.CorrectFocus
	methods["CountdownPreview"] = e.CountdownPreview
	methods["ReminderSettings"] = e.ReminderSettings
	methods["SaveReminderSettings"] = e.SaveReminderSettings
	methods["TestNotice"] = e.TestNotice
	methods["NoticeTimeline"] = e.NoticeTimeline
	methods["NoticeInfo"] = e.NoticeInfo
	methods["NoticeAction"] = e.NoticeAction
	methods["CompleteTimeTask"] = e.CompleteTimeTask
}
