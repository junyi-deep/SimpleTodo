//go:build (!darwin && !windows) || (darwin && !cgo)

package main

func screenLocked() bool { return false }
