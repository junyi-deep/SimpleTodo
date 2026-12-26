package main

import (
	"changeme/internal/todo"
	"context"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
	"runtime"
	"time"
)

func (s *TodoService) OpenTimeItem(kind, id string) error {
	if !containsTimeAction(kind) {
		return fmt.Errorf("未知时间操作")
	}
	if err := s.ShowWindow("focus"); err != nil {
		return err
	}
	s.mu.Lock()
	s.timeItem = map[string]string{"kind": kind, "id": id}
	s.mu.Unlock()
	s.app.Event.Emit("todo:time-item")
	return nil
}
func containsTimeAction(kind string) bool { return kind == "countdown" || kind == "focus" }
func (s *TodoService) TakeTimeItem() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.timeItem
	s.timeItem = nil
	return item
}
func (s *TodoService) sendTimeNotification(n todo.Notice) error {
	opts := notifications.NotificationOptions{ID: n.ID, Title: "SimpleTodo", Body: n.Title, Sound: &notifications.NotificationSound{Silent: n.Silent}, Data: map[string]interface{}{"noticeId": n.ID, "sourceId": n.SourceID, "sourceType": n.SourceType}}
	if n.SourceType == "task" {
		opts.CategoryID = "task-actions"
		if err := s.ns.SendNotificationWithActions(opts); err == nil {
			return nil
		}
		opts.CategoryID = ""
	}
	return s.ns.SendNotification(opts)
}
func (s *TodoService) notificationResponse(result notifications.NotificationResult) {
	response := result.Response
	data := response.UserInfo
	if data == nil {
		data = map[string]any{}
	}
	id, _ := data["noticeId"].(string)
	if id == "" {
		id = response.ID
		data["noticeId"] = id
	}
	if id != "" && s.ready() == nil {
		var err error
		switch response.ActionIdentifier {
		case "task-done":
			err = s.core().NoticeAction(id, "complete", 0)
		case "task-later":
			err = s.core().NoticeAction(id, "snooze", time.Now().Add(10*time.Minute).UnixMilli())
		default:
			err = fmt.Errorf("open")
		}
		if err == nil {
			return
		}
	}
	_ = s.ShowWindow("main")
	s.app.Event.Emit("todo:notification", data)
}

func (s *TodoService) timeTray(ctx context.Context, tray *application.SystemTray, menu *application.Menu, toggle *application.MenuItem) {
	_ = s.ns.RegisterNotificationCategory(notifications.NotificationCategory{ID: "task-actions", Actions: []notifications.NotificationAction{{ID: "task-done", Title: "完成任务"}, {ID: "task-later", Title: "10 分钟后"}}})
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	last, awaySince := time.Now().UnixMilli(), int64(0)
	lastLabel, previousID := "", ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if s.ready() != nil {
			continue
		}
		now := time.Now().UnixMilli()
		f, err := s.core().ActiveFocus()
		if err != nil {
			continue
		}
		active := f != nil && (f.State == "running" || f.State == "paused")
		if previousID != "" && f != nil && !f.Break && f.ID == previousID {
			if now-last > 20000 && awaySince == 0 {
				awaySince = last
			}
			if screenLocked() {
				if awaySince == 0 {
					awaySince = now
				}
			} else if awaySince != 0 {
				if s.core().MarkFocusAway(f.ID, awaySince, now) == nil && now-awaySince >= 15000 {
					_ = s.ShowWindow("focus")
				}
				awaySince = 0
			}
		} else {
			awaySince = 0
		}
		last = now
		if awaySince == 0 {
			previousID = ""
		}
		label, title, action := "", "SimpleTodo · 安排好每一天", "暂停专注"
		if active {
			seconds := f.Remaining
			if f.State == "running" {
				previousID = f.ID
				seconds = max(0, int((f.Deadline-now+999)/1000))
			} else {
				action = "继续专注"
			}
			label = fmt.Sprintf("%d 分", (seconds+59)/60)
			if f.State == "paused" {
				label = "Ⅱ " + label
			}
			title = "SimpleTodo · " + label
			action += " · " + label
		}
		if title == lastLabel {
			continue
		}
		lastLabel = title
		toggle.SetEnabled(active)
		toggle.SetLabel(action)
		menu.Update()
		tray.SetTooltip(title)
		if runtime.GOOS == "darwin" {
			tray.SetLabel(label)
		}
	}
}
func (s *TodoService) FocusChoices(search string) ([]todo.FocusChoice, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().FocusChoices(search)
}
func (s *TodoService) FocusHistory(day string) ([]todo.Focus, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().FocusHistory(day)
}
func (s *TodoService) SaveFocusQueue(ids []string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().SaveFocusQueue(ids)
}
func (s *TodoService) ResolveAway(id string, deduct bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().ResolveAway(id, deduct)
}
func (s *TodoService) CorrectFocus(c todo.FocusCorrection) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().CorrectFocus(c)
}
func (s *TodoService) CountdownPreview(c todo.Countdown) ([]todo.CountdownDate, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().CountdownPreview(c)
}
func (s *TodoService) ReminderSettings() (todo.ReminderOptions, error) {
	if err := s.ready(); err != nil {
		return todo.ReminderOptions{}, err
	}
	return s.core().ReminderSettings()
}
func (s *TodoService) SaveReminderSettings(o todo.ReminderOptions) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().SaveReminderSettings(o)
}
func (s *TodoService) TestNotice() error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().TestNotice()
}
func (s *TodoService) NoticeTimeline() ([]todo.Notice, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().NoticeTimeline()
}
func (s *TodoService) NoticeAction(id, action string, at int64) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().NoticeAction(id, action, at)
}
func (s *TodoService) CompleteTimeTask(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().CompleteTimeTask(id)
}

func (s *TodoService) NoticeInfo(id string) (*todo.Notice, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().NoticeInfo(id)
}
