package main

import "golang.org/x/sys/windows"

var desktopAPI = windows.NewLazySystemDLL("user32.dll")
var openInput = desktopAPI.NewProc("OpenInputDesktop")
var closeInput = desktopAPI.NewProc("CloseDesktop")

func screenLocked() bool {
	h, _, _ := openInput.Call(0, 0, 0x0100)
	if h == 0 {
		return true
	}
	closeInput.Call(h)
	return false
}
