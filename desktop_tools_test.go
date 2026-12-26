package main

import (
	"changeme/internal/todo"
	"github.com/wailsapp/wails/v3/pkg/application"
	"testing"
)

func TestCaptureSelectionAndSource(t *testing.T) {
	for _, tc := range []struct{ text, url, want string }{
		{"  报销明细\n", "https://example.org/report", "https://example.org/report"},
		{"https://example.org/test", "", "https://example.org/test"},
		{"文字", "javascript:doSomething()", ""},
		{"文字", "https://user:pass@example.org/test", ""},
		{"文字", "file:///Users/test", ""},
	} {
		v, err := selectionPayload(tc.text, tc.url)
		if err != nil || v.SourceURL != tc.want {
			t.Fatalf("%+v %v", v, err)
		}
	}
	if _, err := selectionPayload("  ", ""); err == nil {
		t.Error("empty selection accepted")
	}
}

func TestGatherAndRecoverDesktopLayout(t *testing.T) {
	a := application.Rect{X: -1280, Y: 20, Width: 1280, Height: 700}
	b := application.Rect{X: 2290, Y: 400, Width: 1380, Height: 810}
	screens := []*application.Screen{{WorkArea: a}}
	if displayReachable(b, screens) {
		t.Error("offscreen bounds considered visible")
	}
	fit := gatherRect(b, a, 2)
	if fit != a || !displayReachable(fit, screens) {
		t.Fatal(fit)
	}
	dir := t.TempDir()
	e, err := todo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]todo.ViewWindowState{"calendar": {View: "calendar", X: b.X, Y: b.Y, Width: b.Width, Height: b.Height, Maximised: true}}
	if err = e.PreserveDisplayLayout(before); err != nil {
		t.Fatal(err)
	}
	if err = e.PreserveDisplayLayout(map[string]todo.ViewWindowState{"settings": {View: "settings", Width: 620, Height: 500}}); err != nil {
		t.Fatal(err)
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	e, err = todo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	after, err := e.DisplayLayout()
	if err != nil || after["calendar"] != before["calendar"] {
		t.Fatal(after, err)
	}
	if err = e.ClearDisplayLayout(); err != nil {
		t.Fatal(err)
	}
	if result, err := e.DisplayLayout(); err != nil || len(result) > 0 {
		t.Fatal(result, err)
	}
}
