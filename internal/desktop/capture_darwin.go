//go:build darwin && !ios

package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices
#include <Cocoa/Cocoa.h>
#include <ApplicationServices/ApplicationServices.h>
#include <stdlib.h>

static int todoFrontApp(void) {
 @autoreleasepool {
  NSRunningApplication *app=NSWorkspace.sharedWorkspace.frontmostApplication;
  return app.processIdentifier==getpid()?0:app.processIdentifier;
 }
}
static int todoReturnApp(int pid) {
 @autoreleasepool {
  NSRunningApplication *app=[NSRunningApplication runningApplicationWithProcessIdentifier:pid];
  if(!app || app.terminated) return 0;
  return [app activateWithOptions:0];
 }
}
// Query only the selected range in the focused control. Never synthesize Copy,
// touch the general pasteboard, or read the entire document.
static int todoSelection(int pid, char** text, char** link){
 @autoreleasepool{
  if(!AXIsProcessTrusted()) return 1;
  if(pid<=0 || todoFrontApp()!=pid)return 2;
  AXUIElementRef app=AXUIElementCreateApplication(pid);
  AXUIElementSetMessagingTimeout(app,0.5);
  AXUIElementRef element=NULL;
  AXUIElementCopyAttributeValue(app,kAXFocusedUIElementAttribute,(CFTypeRef*)&element);
  CFRelease(app);
  if(!element)return 2;
  CFTypeRef selected=NULL;
  AXUIElementCopyAttributeValue(element,kAXSelectedTextAttribute,&selected);
  if(selected&&CFGetTypeID(selected)==CFStringGetTypeID()){
   NSString *s=(NSString*)selected;
   if(s.length>40000){CFRelease(selected);CFRelease(element);return 3;}
   if(s.length>0&&s.UTF8String)*text=strdup(s.UTF8String);
  }
  if(selected)CFRelease(selected);
  for(int depth=0;depth<12 && element && *text;depth++){
   for(NSString *key in @[@"AXURL",@"AXDocument"]){
    CFTypeRef attr=NULL;
    AXUIElementCopyAttributeValue(element,(CFStringRef)key,&attr);
    if(attr){
     NSString *value=nil;
     if(CFGetTypeID(attr)==CFURLGetTypeID())value=[(NSURL*)attr absoluteString];
     if(CFGetTypeID(attr)==CFStringGetTypeID())value=(NSString*)attr;
     if([value hasPrefix:@"https://"]||[value hasPrefix:@"http://"])*link=strdup(value.UTF8String);
     CFRelease(attr);
    }
    if(*link)break;
   }
   if(*link)break;
   AXUIElementRef parent=NULL;
   AXUIElementCopyAttributeValue(element,kAXParentAttribute,(CFTypeRef*)&parent);
   CFRelease(element);
   element=parent;
  }
  if(element)CFRelease(element);
  return *text?0:2;
 }
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

func FrontApp() uintptr          { return uintptr(C.todoFrontApp()) }
func ReturnApp(pid uintptr) bool { return pid != 0 && C.todoReturnApp(C.int(pid)) != 0 }
func SelectedText(pid uintptr) (string, string, error) {
	var text, link *C.char
	switch C.todoSelection(C.int(pid), &text, &link) {
	case 1:
		return "", "", fmt.Errorf("尚未授权。请在系统设置的隐私与安全性中允许 SimpleTodo 使用辅助功能，再次选择文字")
	case 2:
		return "", "", fmt.Errorf("当前应用未提供选中文字，请选中普通文本后重试")
	case 3:
		return "", "", fmt.Errorf("选中文字超过 20,000 字，请缩短后重试")
	}
	defer C.free(unsafe.Pointer(text))
	defer C.free(unsafe.Pointer(link))
	return C.GoString(text), C.GoString(link), nil
}
