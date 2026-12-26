package main

import (
	"changeme/internal/desktop"
	"changeme/internal/todo"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"net/url"
	"strings"
)

type quickReturn struct {
	app       uintptr
	hidden    bool
	minimized bool
	previous  string
	payload   *capturePayload
}
type capturePayload struct {
	Text      string `json:"text"`
	SourceURL string `json:"sourceUrl"`
}

func selectionPayload(text, link string) (capturePayload, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return capturePayload{}, fmt.Errorf("请先选中一段普通文字")
	}
	if len([]rune(text)) > 20000 {
		return capturePayload{}, fmt.Errorf("选中文字超过 20,000 字，请缩短后重试")
	}
	payload := capturePayload{Text: text}
	for _, s := range []string{strings.TrimSpace(link), text} {
		u, err := url.Parse(s)
		if err == nil && u.Host != "" && u.User == nil && len(s) <= 4096 && !strings.ContainsAny(s, " \r\n\t") && (u.Scheme == "https" || u.Scheme == "http") {
			payload.SourceURL = s
			break
		}
	}
	return payload, nil
}
func (s *TodoService) startQuick(selection bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	s.quickMu.Lock()
	defer s.quickMu.Unlock()
	w := s.windows["main"]
	if w == nil {
		return fmt.Errorf("窗口尚未就绪")
	}
	if s.quickReturn != nil {
		w.Show()
		w.Focus()
		return nil
	}
	state := &quickReturn{}
	application.InvokeSync(func() {
		state.app = desktop.FrontApp()
		state.hidden = !w.IsVisible()
		state.minimized = w.IsMinimised()
		if state.app == 0 {
			for key, window := range s.windows {
				if window.IsFocused() {
					state.previous = key
					break
				}
			}
		}
	})
	payload := capturePayload{}
	if selection {
		text, link, err := desktop.SelectedText(state.app)
		if err != nil {
			return err
		}
		payload, err = selectionPayload(text, link)
		if err != nil {
			return err
		}
	}
	state.payload = &payload
	s.quickReturn = state
	if state.minimized {
		w.UnMinimise()
	}
	w.Show()
	w.Focus()
	s.app.Event.Emit("todo:quick-entry")
	return nil
}
func (s *TodoService) TakeQuick() *capturePayload {
	s.quickMu.Lock()
	defer s.quickMu.Unlock()
	if s.quickReturn == nil {
		return nil
	}
	payload := s.quickReturn.payload
	s.quickReturn.payload = nil
	return payload
}
func (s *TodoService) FinishQuick() error {
	s.quickMu.Lock()
	defer s.quickMu.Unlock()
	state := s.quickReturn
	s.quickReturn = nil
	if state == nil {
		return nil
	}
	application.InvokeSync(func() {
		w := s.windows["main"]
		focused := w.IsFocused()
		if state.minimized {
			w.Minimise()
		} else if state.hidden {
			w.Hide()
		}
		if !focused {
			return
		}
		if state.app != 0 {
			desktop.ReturnApp(state.app)
		} else if prior := s.windows[state.previous]; prior != nil && state.previous != "main" {
			prior.Focus()
		}
	})
	return nil
}
func (s *TodoService) captureWithShortcut(selection bool) {
	if err := s.startQuick(selection); err != nil {
		_ = s.ShowWindow("main")
		s.app.Event.Emit("todo:error", err.Error())
	}
}

func (s *TodoService) CaptureTitles(day string) ([]todo.CaptureTitle, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().CaptureTitles(day)
}

// The user chose to open a matching task, so keep its window visible.
func (s *TodoService) KeepQuickOpen() {
	s.quickMu.Lock()
	s.quickReturn = nil
	s.quickMu.Unlock()
}
