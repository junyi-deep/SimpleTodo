package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

func FrontApp() uintptr {
	h, _, _ := user32.NewProc("GetForegroundWindow").Call()
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return 0
	}
	return h
}
func ReturnApp(h uintptr) bool {
	if h == 0 {
		return false
	}
	ok, _, _ := user32.NewProc("SetForegroundWindow").Call(h)
	return ok != 0
}
func SelectedText(h uintptr) (string, string, error) {
	if h == 0 || FrontApp() != h {
		return "", "", fmt.Errorf("请切换到选中文字的应用后重试")
	}
	// UI Automation queries only selected ranges. The script is static. No
	// application text, path, or user input is interpolated into the command.
	const script = `$ErrorActionPreference='Stop'
 [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
 Add-Type -AssemblyName UIAutomationClient
 $element=[Windows.Automation.AutomationElement]::FocusedElement
 if($null -eq $element -or $element.Current.IsPassword){exit 1}
 $pattern=$null
 if(-not $element.TryGetCurrentPattern([Windows.Automation.TextPattern]::Pattern,[ref]$pattern)){exit 1}
 $value=($pattern.GetSelection()|ForEach-Object {$_.GetText(40002)}) -join [Environment]::NewLine
 $link=''
 for($i=0; $i -lt 12 -and $element; $i++){
  if($element.Current.ControlType -eq [Windows.Automation.ControlType]::Document){
   $url=$null
   if($element.TryGetCurrentPattern([Windows.Automation.ValuePattern]::Pattern,[ref]$url) -and $url.Current.Value -match '^https?://[^\s]+$'){$link=$url.Current.Value;break}
  }
  $element=[Windows.Automation.TreeWalker]::ControlViewWalker.GetParent($element)
 }
 @{Text=$value;Link=$link}|ConvertTo-Json -Compress`
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	var item struct{ Text, Link string }
	if err != nil || FrontApp() != h || json.Unmarshal(out, &item) != nil || item.Text == "" {
		return "", "", fmt.Errorf("当前应用未提供选中的文本，请选择普通文字后重试")
	}
	return item.Text, item.Link, nil
}
