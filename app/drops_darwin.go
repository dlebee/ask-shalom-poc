package main

/*
#cgo CFLAGS: -fobjc-arc -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#include <stdlib.h>

extern void droppedFile(void *data, int len, int x, int y, char *problem);

typedef BOOL (*Drop)(id, SEL, id<NSDraggingInfo>);
static Drop plainDrop;

static void give(NSData *d, NSError *err, int x, int y) {
  droppedFile((void *)d.bytes, (int)d.length, x, y, (char *)(d ? "" : (err.localizedDescription ?: @"it is empty").UTF8String));
}

static void tell(NSURL *at, NSError *err, int x, int y) {
  NSData *d = err ? nil : [NSData dataWithContentsOfURL:at options:0 error:&err];
  give(d, err, x, y);
}

// A screenshot that is dragged from the corner of the screen isn't a file yet, but the promise of one: it is written
// once it is dropped. The web view doesn't pass those on, so they are taken here. All else goes its usual way.
static BOOL drop(NSView *self, SEL cmd, id<NSDraggingInfo> info) {
  NSPasteboard *pb = info.draggingPasteboard;
  NSArray<NSFilePromiseReceiver *> *promised = [pb readObjectsForClasses:@[NSFilePromiseReceiver.class] options:nil];
  if (!promised.count) return plainDrop(self, cmd, info);
  NSPoint p = [self convertPoint:info.draggingLocation fromView:nil];
  int x = (int)p.x, y = (int)(self.isFlipped ? p.y : self.bounds.size.height - p.y);
  [(id<NSDraggingDestination>)self draggingExited:info]; // the page is done with it
  NSArray<NSURL *> *there = [pb readObjectsForClasses:@[NSURL.class] options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
  static NSOperationQueue *queue;
  if (!queue) queue = [NSOperationQueue new];
  if (there.count) {
    // Now, not later: a new screenshot takes its file away after this. It also comes as a picture.
    NSData *png = there.count == 1 ? [pb dataForType:NSPasteboardTypePNG] : nil;
    for (NSURL *u in there) {
      NSError *err;
      NSData *d = [NSData dataWithContentsOfURL:u options:0 error:&err] ?: png;
      [queue addOperationWithBlock:^{ give(d, err, x, y); }];
    }
    return YES;
  }
  for (NSFilePromiseReceiver *r in promised) {
    NSURL *dir = [[NSURL fileURLWithPath:NSTemporaryDirectory()] URLByAppendingPathComponent:[@"ask-shalom-drop-" stringByAppendingString:NSUUID.UUID.UUIDString]];
    NSError *err;
    if (![NSFileManager.defaultManager createDirectoryAtURL:dir withIntermediateDirectories:YES attributes:nil error:&err]) { tell(nil, err, x, y); continue; }
    [r receivePromisedFilesAtDestination:dir options:@{} operationQueue:queue reader:^(NSURL *at, NSError *err) {
      tell(at, err, x, y);
      if (at) [NSFileManager.defaultManager removeItemAtURL:at error:nil];
      rmdir(dir.fileSystemRepresentation); // when it was the last one
    }];
  }
  return YES;
}

static int takeDrops(void) {
  Class c = NSClassFromString(@"WKWebView");
  Method m = c ? class_getInstanceMethod(c, @selector(performDragOperation:)) : NULL;
  if (!m) return 0;
  plainDrop = (Drop)method_getImplementation(m);
  class_replaceMethod(c, @selector(performDragOperation:), (IMP)drop, method_getTypeEncoding(m));
  return 1;
}
*/
import "C"

import (
	"log"
	"unsafe"
)

var onDrop func(data []byte, x, y int, problem string)

// takeDrops gives the files that other programs write only when they are dropped, such as a new screenshot.
func takeDrops(got func(data []byte, x, y int, problem string)) {
	onDrop = got
	if C.takeDrops() == 0 {
		log.Print("dropped screenshots can't be taken")
	}
}

//export droppedFile
func droppedFile(data unsafe.Pointer, n, x, y C.int, problem *C.char) {
	onDrop(C.GoBytes(data, n), int(x), int(y), C.GoString(problem))
}
