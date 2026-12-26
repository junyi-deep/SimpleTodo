package main

import (
	"changeme/internal/todo"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var displayWindowOrder = []string{"main", "calendar", "focus", "review", "settings"}

func gatherRect(bounds, area application.Rect, index int) application.Rect {
	offset := (index - 2) * 22
	bounds.X = area.X + (area.Width-bounds.Width)/2 + offset
	bounds.Y = area.Y + (area.Height-bounds.Height)/2 + offset
	return fitWindowBounds(bounds, area)
}
func displayReachable(b application.Rect, screens []*application.Screen) bool {
	for _, screen := range screens {
		a := screen.WorkArea
		if b.X+b.Width > a.X+12 && b.X < a.X+a.Width-12 && b.Y+b.Height > a.Y+12 && b.Y < a.Y+a.Height-12 {
			return true
		}
	}
	return false
}
func (s *TodoService) captureDisplayLayout() map[string]todo.ViewWindowState {
	before := map[string]todo.ViewWindowState{}
	for _, key := range displayWindowOrder {
		w := s.windows[key]
		if w == nil || !w.IsVisible() || w.IsFullscreen() || w.IsMinimised() {
			continue
		}
		view := key
		if view == "main" {
			view = "day"
		}
		before[key] = capturedViewWindow(view, s.viewWindows, w.Bounds(), w.IsMaximised())
	}
	return before
}
func (s *TodoService) HasDisplayLayout() (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	layout, err := s.core().DisplayLayout()
	return len(layout) > 0, err
}
func (s *TodoService) GatherWindows(restore bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	return application.InvokeSyncWithError(func() error {
		settings := s.windows["settings"]
		if settings == nil {
			return fmt.Errorf("设置窗口尚未就绪")
		}
		screen, err := settings.GetScreen()
		if err != nil || screen == nil {
			return fmt.Errorf("暂时无法读取当前显示器")
		}
		states := s.captureDisplayLayout()
		if restore {
			states, err = s.core().DisplayLayout()
			if err != nil {
				return err
			}
			if len(states) == 0 {
				return fmt.Errorf("暂无待恢复的布局")
			}
			screens := s.app.Screen.GetAll()
			for _, st := range states {
				if !displayReachable(viewBounds(st), screens) {
					return fmt.Errorf("请先重新连接原显示器，多屏布局仍保留")
				}
			}
		} else if err = s.core().PreserveDisplayLayout(states); err != nil {
			return err
		}
		for i, key := range displayWindowOrder {
			state, ok := states[key]
			if !ok {
				continue
			}
			w := s.windows[key]
			if w == nil || w.IsFullscreen() {
				continue
			}
			b := viewBounds(state)
			if !restore {
				b = gatherRect(b, screen.WorkArea, i)
			} else if target := s.app.Screen.ScreenNearestDipRect(b); target != nil {
				b = fitWindowBounds(b, target.WorkArea)
			}
			if w.IsMaximised() {
				w.UnMaximise()
			}
			if w.IsMinimised() {
				w.UnMinimise()
			}
			w.SetBounds(b)
			if restore && state.Maximised {
				w.Maximise()
			}
		}
		settings.Focus()
		if restore {
			return s.core().ClearDisplayLayout()
		}
		return nil
	})
}
