//go:build darwin && cgo

// The names of Apple's parts were learned from two open projects that use them too, idb (Meta) and serve-sim. This is our own code.
#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreImage/CoreImage.h>
#import <IOSurface/IOSurface.h>
#import <ImageIO/ImageIO.h>
#import <dlfcn.h>
#import <objc/message.h>
#import <stdatomic.h>
#import <unistd.h>

@interface NSObject (AskShalomSimulator)
+ (id)sharedServiceContextForDeveloperDir:(NSString *)dir error:(NSError **)error;
- (id)defaultDeviceSetWithError:(NSError **)error;
- (NSArray *)devices;
- (NSUUID *)UDID;
- (id)io;
- (void)updateIOPorts;
- (NSArray *)deviceIOPorts;
- (NSString *)portIdentifier;
- (id)descriptor;
- (IOSurfaceRef)framebufferSurface;
- (void)registerScreenCallbacksWithUUID:(NSUUID *)uuid callbackQueue:(dispatch_queue_t)queue frameCallback:(void (^)(void))frame surfacesChangedCallback:(void (^)(void))surfaces propertiesChangedCallback:(void (^)(void))properties;
- (void)unregisterScreenCallbacksWithUUID:(NSUUID *)uuid;
- (id)initWithDevice:(id)device error:(NSError **)error;
- (void)sendWithMessage:(void *)message freeWhenDone:(BOOL)free completionQueue:(dispatch_queue_t)queue completion:(void (^)(NSError *))done;
@end

typedef void *(*FingerMessage)(CGPoint *, CGPoint *, uint32_t, int32_t, CGFloat, CGFloat, uint32_t);
typedef void *(*KeyMessage)(uint32_t, uint32_t);
typedef void *(*ButtonMessage)(int32_t, int32_t, int32_t);

static const uint32_t kScreen = 0x32, kButtons = 0x33;
enum { Down = 1, Up = 2 };
enum { NoEdge = 0, BottomEdge = 3 };

static FingerMessage fingerMessage;
static KeyMessage keyMessage;
static ButtonMessage buttonMessage;
static id client;
static dispatch_queue_t sent;
static NSMutableArray *screens;         // what has a picture
static dispatch_semaphore_t changed;    // something was drawn
static CIContext *painter;

static void say(NSString *line, NSData *more) {
  NSMutableData *d = [[line stringByAppendingString:@"\n"] dataUsingEncoding:NSUTF8StringEncoding].mutableCopy;
  if (more) [d appendData:more];
  const char *p = d.bytes;
  for (size_t left = d.length; left > 0;) {
    ssize_t n = write(STDOUT_FILENO, p, left);
    if (n <= 0) _exit(0);  // nobody listens any more
    p += n;
    left -= n;
  }
}

static NSString *watch(id device) {
  id io = [device io];
  if (![io respondsToSelector:@selector(deviceIOPorts)]) return @"this Xcode shows its screens another way";
  if ([io respondsToSelector:@selector(updateIOPorts)]) [io updateIOPorts];
  screens = [NSMutableArray new];
  dispatch_queue_t q = dispatch_queue_create("ai.askshalom.screen", DISPATCH_QUEUE_SERIAL);
  void (^drawn)(void) = ^{ dispatch_semaphore_signal(changed); };
  for (id port in [io deviceIOPorts]) {
    if (![port respondsToSelector:@selector(portIdentifier)] || ![[port portIdentifier] isEqual:@"com.apple.framebuffer.display"]) continue;
    id screen = [port descriptor];
    if (![screen respondsToSelector:@selector(framebufferSurface)]) continue;
    if ([screen respondsToSelector:@selector(registerScreenCallbacksWithUUID:callbackQueue:frameCallback:surfacesChangedCallback:propertiesChangedCallback:)])
      [screen registerScreenCallbacksWithUUID:[NSUUID UUID] callbackQueue:q frameCallback:drawn surfacesChangedCallback:drawn propertiesChangedCallback:drawn];
    [screens addObject:screen];
  }
  return screens.count ? nil : @"it has no screen";
}

// The largest is the device's own; others are for a TV or a car.
static IOSurfaceRef surface(void) CF_RETURNS_NOT_RETAINED {
  IOSurfaceRef best = NULL;
  for (id s in screens) {
    IOSurfaceRef f = [s framebufferSurface];
    if (f && (!best || IOSurfaceGetWidth(f) * IOSurfaceGetHeight(f) > IOSurfaceGetWidth(best) * IOSurfaceGetHeight(best))) best = f;
  }
  return best;
}

static NSString *version(IOSurfaceRef s) { return s ? [NSString stringWithFormat:@"%x-%x", IOSurfaceGetID(s), IOSurfaceGetSeed(s)] : @""; }

static void look(NSString *have) {
  dispatch_time_t end = dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC);
  while (!dispatch_semaphore_wait(changed, DISPATCH_TIME_NOW)) {}  // drawn while nobody looked
  for (;;) {
    @autoreleasepool {
      IOSurfaceRef s = surface();
      NSString *v = version(s);
      if (s && ![v isEqual:have]) {
        CIImage *i = [CIImage imageWithIOSurface:s];
        CGFloat part = MIN(1, 900 / MIN(i.extent.size.width, i.extent.size.height));
        if (part < 1) i = [i imageByApplyingTransform:CGAffineTransformMakeScale(part, part) highQualityDownsample:YES];
        CGColorSpaceRef c = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        NSData *d = [painter JPEGRepresentationOfImage:i colorSpace:c options:@{(__bridge id)kCGImageDestinationLossyCompressionQuality : @0.8}];
        CGColorSpaceRelease(c);
        if (d) say([NSString stringWithFormat:@"picture %@ %lu", v, (unsigned long)d.length], d);
        else say(@"error its picture can't be read", nil);
        return;
      }
      if (dispatch_semaphore_wait(changed, end)) {
        say(s ? @"same" : @"error there is no picture yet", nil);
        return;
      }
    }
  }
}

static void sendMessage(void *m) {
  if (m) [client sendWithMessage:m freeWhenDone:YES completionQueue:sent completion:^(NSError *e) { if (e) NSLog(@"not taken: %@", e); }];
}

static void finger(CGFloat x, CGFloat y, int how, uint32_t edge) {
  CGPoint p = CGPointMake(MIN(MAX(x, 0), 1), MIN(MAX(y, 0), 1));
  sendMessage(fingerMessage(&p, NULL, kScreen, how, 1, 1, edge));
}

static void key(int with, uint32_t code) {
  uint32_t hold = with == 1 ? 0xE1 : with == 2 ? 0xE3 : 0;
  if (hold) sendMessage(keyMessage(hold, Down));
  sendMessage(keyMessage(code, Down));
  sendMessage(keyMessage(code, Up));
  if (hold) sendMessage(keyMessage(hold, Up));
  usleep(6000);
}

static void button(int32_t which) {
  sendMessage(buttonMessage(which, Down, kButtons));
  usleep(60000);
  sendMessage(buttonMessage(which, Up, kButtons));
}

// As a thumb does it, up from the lower edge: Apple's newer simulators don't listen to a Home button.
static void home(void) {
  for (int i = 0; i <= 10; i++) {
    finger(0.5, 0.995 - i * 0.035, Down, BottomEdge);
    usleep(12000);
  }
  finger(0.5, 0.645, Up, BottomEdge);
}

static NSString *begin(NSString *udid, NSString *xcode) {
  for (NSString *at in @[ @"/Library/Developer/PrivateFrameworks/CoreSimulator.framework/CoreSimulator",
                          [xcode stringByAppendingString:@"/Library/PrivateFrameworks/SimulatorKit.framework/SimulatorKit"],
                          [xcode stringByAppendingString:@"/../SharedFrameworks/SimulatorKit.framework/SimulatorKit"] ])
    dlopen(at.UTF8String, RTLD_NOW);
  fingerMessage = (FingerMessage)dlsym(RTLD_DEFAULT, "IndigoHIDMessageForMouseNSEvent");
  keyMessage = (KeyMessage)dlsym(RTLD_DEFAULT, "IndigoHIDMessageForKeyboardArbitrary");
  buttonMessage = (ButtonMessage)dlsym(RTLD_DEFAULT, "IndigoHIDMessageForButton");
  Class all = NSClassFromString(@"SimServiceContext"), hid = NSClassFromString(@"_TtC12SimulatorKit24SimDeviceLegacyHIDClient");
  if (!fingerMessage || !keyMessage || !buttonMessage || !hid || ![all respondsToSelector:@selector(sharedServiceContextForDeveloperDir:error:)] ||
      ![hid instancesRespondToSelector:@selector(sendWithMessage:freeWhenDone:completionQueue:completion:)])
    return @"this Xcode has none of the parts for it";
  NSError *e = nil;
  id device = nil;
  for (id d in [[[all sharedServiceContextForDeveloperDir:xcode error:&e] defaultDeviceSetWithError:&e] devices])
    if ([[d UDID].UUIDString isEqual:udid.uppercaseString]) device = d;
  if (!device) return e.localizedDescription ?: @"that device isn't there";
  sent = dispatch_queue_create("ai.askshalom.hand", DISPATCH_QUEUE_SERIAL);
  changed = dispatch_semaphore_create(0);
  painter = [CIContext contextWithOptions:@{kCIContextCacheIntermediates : @NO}];
  client = [[hid alloc] initWithDevice:device error:&e];
  if (!client) return e.localizedDescription ?: @"it can't be touched";
  return watch(device);
}

int handRun(const char *udid, const char *xcode) {
  @autoreleasepool {
    signal(SIGPIPE, SIG_IGN);
    NSString *why;
    @try {
      why = begin(@(udid), @(xcode));
    } @catch (NSException *x) {
      why = x.reason;
    }
    if (why) {
      say([@"error " stringByAppendingString:[why stringByReplacingOccurrencesOfString:@"\n" withString:@" "]], nil);
      return 1;
    }
    say(@"ready", nil);
  }
  dispatch_queue_t eyes = dispatch_queue_create("ai.askshalom.eyes", DISPATCH_QUEUE_SERIAL);
  uint32_t edge = NoEdge;
  char line[256], have[64];
  double x, y;
  int with;
  uint32_t code;
  while (fgets(line, sizeof line, stdin)) {
    @autoreleasepool {
      if (!strncmp(line, "look", 4)) {
        NSString *h = sscanf(line, "look %63s", have) == 1 ? @(have) : @"";
        dispatch_async(eyes, ^{ look(h); });
      } else if (sscanf(line, "down %lf %lf", &x, &y) == 2) {
        edge = y > 0.97 ? BottomEdge : NoEdge;  // iOS asks where a finger came from, for the way home
        finger(x, y, Down, edge);
      } else if (sscanf(line, "move %lf %lf", &x, &y) == 2) {
        finger(x, y, Down, edge);
      } else if (sscanf(line, "up %lf %lf", &x, &y) == 2) {
        finger(x, y, Up, edge);
      } else if (sscanf(line, "key %d %u", &with, &code) == 2) {
        key(with, code);
      } else if (!strncmp(line, "home", 4)) {
        home();
      } else if (!strncmp(line, "lock", 4)) {
        button(1);
      }
    }
  }
  return 0;
}
