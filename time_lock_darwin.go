//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
static int simpleTodoScreenLocked(void) {
 CFDictionaryRef session = CGSessionCopyCurrentDictionary();
 if (!session) return 0;
 CFTypeRef value = CFDictionaryGetValue(session, CFSTR("CGSSessionScreenIsLocked"));
 int locked = value && CFEqual(value,kCFBooleanTrue);
 CFRelease(session);
 return locked;
}
*/
import "C"

func screenLocked() bool { return C.simpleTodoScreenLocked() != 0 }
