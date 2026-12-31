//go:build !server && cgo

#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#include "browser_darwin.h"
#include "_cgo_export.h"

// A page's view. Files can't be dropped in it: the page would get to read them, and the app takes dropped pictures from every
// web view in its window. What is dragged within the page works.
@interface ShalomPage : WKWebView
@end

@implementation ShalomPage
static BOOL hasFiles(id<NSDraggingInfo> info) {
  return [info.draggingPasteboard canReadObjectForClasses:@[NSURL.class] options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}] ||
         [info.draggingPasteboard canReadObjectForClasses:@[NSFilePromiseReceiver.class] options:nil];
}
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)info { return hasFiles(info) ? NSDragOperationNone : [super draggingEntered:info]; }
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)info { return hasFiles(info) ? NSDragOperationNone : [super draggingUpdated:info]; }
- (BOOL)performDragOperation:(id<NSDraggingInfo>)info { return hasFiles(info) ? NO : [super performDragOperation:info]; }
@end

@interface ShalomPageKeeper : NSObject <WKNavigationDelegate, WKUIDelegate>
@property int n;
@property(strong) ShalomPage *view;
@property int asked; // how many questions the page put up since it was loaded
@end

static NSMutableDictionary<NSNumber *, ShalomPageKeeper *> *pages;
static NSMutableDictionary<NSNumber *, WKWebsiteDataStore *> *stores;
static NSArray<NSString *> *watched;

@implementation ShalomPageKeeper
- (void)stands {
  WKWebView *v = self.view;
  pageStands(self.n, (char *)(v.URL.absoluteString ?: @"").UTF8String, (char *)(v.title ?: @"").UTF8String, v.loading, v.canGoBack, v.canGoForward);
}
- (void)observeValueForKeyPath:(NSString *)key ofObject:(id)o change:(NSDictionary *)c context:(void *)x { [self stands]; }

- (void)failed:(NSError *)e {
  // Stopped by us, or by the next address.
  if (e.code == NSURLErrorCancelled || ([e.domain isEqual:@"WebKitErrorDomain"] && e.code == 102)) return;
  pageFailed(self.n, (char *)(e.localizedDescription ?: @"The page didn't open.").UTF8String);
}
- (void)webView:(WKWebView *)v didStartProvisionalNavigation:(WKNavigation *)nav { self.asked = 0; pageFailed(self.n, ""); }
- (void)webView:(WKWebView *)v didFailProvisionalNavigation:(WKNavigation *)nav withError:(NSError *)e { [self failed:e]; }
- (void)webView:(WKWebView *)v didFailNavigation:(WKNavigation *)nav withError:(NSError *)e { [self failed:e]; }
- (void)webViewWebContentProcessDidTerminate:(WKWebView *)v { pageFailed(self.n, "The page stopped working. Reload it."); }

- (void)webView:(WKWebView *)v decidePolicyForNavigationAction:(WKNavigationAction *)a decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
  BOOL part = a.targetFrame && !a.targetFrame.mainFrame;
  if (a.shouldPerformDownload || !pageMay((char *)a.request.URL.absoluteString.UTF8String, part)) {
    if (!part) pageFailed(self.n, a.shouldPerformDownload ? "That is a download, which isn't done here. Open the page in your browser." : "The page wanted to open something that isn't a web page. That isn't done here.");
    return decide(WKNavigationActionPolicyCancel);
  }
  decide(WKNavigationActionPolicyAllow);
}
- (void)webView:(WKWebView *)v decidePolicyForNavigationResponse:(WKNavigationResponse *)r decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
  if (r.canShowMIMEType) return decide(WKNavigationResponsePolicyAllow);
  if (r.forMainFrame) pageFailed(self.n, "That is a download, which isn't done here. Open the page in your browser.");
  decide(WKNavigationResponsePolicyCancel);
}

// A link that wants a window of its own opens in this one.
- (WKWebView *)webView:(WKWebView *)v createWebViewWithConfiguration:(WKWebViewConfiguration *)c forNavigationAction:(WKNavigationAction *)a windowFeatures:(WKWindowFeatures *)f {
  NSString *to = a.request.URL.absoluteString;
  if (to.length && pageMay((char *)to.UTF8String, 0)) [v loadRequest:a.request];
  return nil;
}

// What a page asks is shown with its address, so that it can't pass for the app, and only while it is in sight. One that
// doesn't stop asking isn't heard.
- (void)ask:(NSString *)text from:(WKFrameInfo *)frame cancel:(BOOL)cancel done:(void (^)(BOOL))done {
  if (self.view.hidden || !self.view.window || self.view.window.attachedSheet || ++self.asked > 5) return done(NO);
  NSAlert *a = [NSAlert new];
  a.messageText = [NSString stringWithFormat:@"The page at %@ says:", frame.securityOrigin.host.length ? frame.securityOrigin.host : @"an unknown address"];
  a.informativeText = text.length > 1500 ? [[text substringToIndex:1500] stringByAppendingString:@"…"] : text;
  [a addButtonWithTitle:@"OK"];
  if (cancel) [a addButtonWithTitle:@"Cancel"];
  [a beginSheetModalForWindow:self.view.window completionHandler:^(NSModalResponse r) { done(r == NSAlertFirstButtonReturn); }];
}
- (void)webView:(WKWebView *)v runJavaScriptAlertPanelWithMessage:(NSString *)text initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(void))done {
  [self ask:text from:frame cancel:NO done:^(BOOL yes) { done(); }];
}
- (void)webView:(WKWebView *)v runJavaScriptConfirmPanelWithMessage:(NSString *)text initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(BOOL))done {
  [self ask:text from:frame cancel:YES done:done];
}
- (void)webView:(WKWebView *)v runJavaScriptTextInputPanelWithPrompt:(NSString *)text defaultText:(NSString *)d initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSString *))done { done(nil); }
// No files of this Mac, no camera, no microphone.
- (void)webView:(WKWebView *)v runOpenPanelWithParameters:(WKOpenPanelParameters *)p initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))done { done(nil); }
- (void)webView:(WKWebView *)v requestMediaCapturePermissionForOrigin:(WKSecurityOrigin *)o initiatedByFrame:(WKFrameInfo *)f type:(WKMediaCaptureType)t decisionHandler:(void (^)(WKPermissionDecision))decide API_AVAILABLE(macos(12.0)) { decide(WKPermissionDecisionDeny); }
@end

static ShalomPageKeeper *keeper(int n) { return pages[@(n)]; }

void pageOpen(void *window, int n, int store) {
  if (!pages) {
    pages = [NSMutableDictionary new];
    stores = [NSMutableDictionary new];
    watched = @[@"URL", @"title", @"loading", @"canGoBack", @"canGoForward"];
  }
  if (!stores[@(store)]) stores[@(store)] = [WKWebsiteDataStore nonPersistentDataStore];
  // A new configuration: the app's own has the way to Go and the app's addresses in it.
  WKWebViewConfiguration *c = [WKWebViewConfiguration new];
  c.websiteDataStore = stores[@(store)];
  c.preferences.javaScriptCanOpenWindowsAutomatically = NO;
  c.applicationNameForUserAgent = @"Version/26.0 Safari/605.1.15"; // some sites turn others away
  ShalomPage *v = [[ShalomPage alloc] initWithFrame:NSMakeRect(0, 0, 800, 600) configuration:c];
  v.hidden = YES;
  v.allowsBackForwardNavigationGestures = YES;
  v.allowsMagnification = YES;
  if (@available(macOS 13.3, *)) v.inspectable = YES; // Safari's Develop menu
  v.wantsLayer = YES;
  v.layer.cornerRadius = 10;
  v.layer.masksToBounds = YES;
  ShalomPageKeeper *k = [ShalomPageKeeper new];
  k.n = n;
  k.view = v;
  v.navigationDelegate = k;
  v.UIDelegate = k;
  pages[@(n)] = k;
  for (NSString *key in watched) [v addObserver:k forKeyPath:key options:0 context:NULL];
  [((__bridge NSWindow *)window).contentView addSubview:v positioned:NSWindowAbove relativeTo:nil];
}

void pageLoad(int n, const char *url) {
  NSURL *u = [NSURL URLWithString:@(url)];
  if (u) [keeper(n).view loadRequest:[NSURLRequest requestWithURL:u]];
}

void pageDo(int n, char what) {
  WKWebView *v = keeper(n).view;
  if (what == 'b') [v goBack];
  else if (what == 'f') [v goForward];
  else if (what == 's') [v stopLoading];
  else if (v.URL) [v reload];
}

void pagePlace(int n, double x, double y, double width, double height, double across, double down) {
  ShalomPage *v = keeper(n).view;
  NSView *in = v.superview;
  if (!in) return;
  double sx = in.bounds.size.width / across, sy = in.bounds.size.height / down;
  NSRect r = NSMakeRect(x * sx, in.flipped ? y * sy : in.bounds.size.height - (y + height) * sy, width * sx, height * sy);
  r = NSIntersectionRect(NSIntegralRect(r), in.bounds);
  if (!NSEqualRects(r, v.frame)) v.frame = r;
  v.hidden = NSIsEmptyRect(r);
}

void pageHide(int n) {
  ShalomPage *v = keeper(n).view;
  if (v.hidden) return;
  NSResponder *first = v.window.firstResponder; // else what you type goes on to a page you don't see
  if ([first isKindOfClass:NSView.class] && [(NSView *)first isDescendantOf:v]) [v.window makeFirstResponder:nil];
  v.hidden = YES;
}

void pageClose(int n) {
  ShalomPageKeeper *k = keeper(n);
  if (!k) return;
  pageHide(n);
  for (NSString *key in watched) [k.view removeObserver:k forKeyPath:key];
  k.view.navigationDelegate = nil;
  k.view.UIDelegate = nil;
  [k.view stopLoading];
  [k.view removeFromSuperview];
  [pages removeObjectForKey:@(n)];
}
