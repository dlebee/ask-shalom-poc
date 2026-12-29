package main

/*
#cgo CFLAGS: -fobjc-arc -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
static id held;
// macOS slows an app down when its window is covered: its timers, and with them what an agent answered,
// would come late. The Mac may still go to sleep.
static void stayAwake(void) {
  held = [[NSProcessInfo processInfo] beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep reason:@"Agents are working"];
}
*/
import "C"

func stayAwake() { C.stayAwake() }
