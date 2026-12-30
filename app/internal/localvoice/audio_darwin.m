#import <AVFoundation/AVFoundation.h>
#include "audio_darwin.h"
#include "_cgo_export.h"

static AVAudioEngine *engine;
static AVAudioPlayerNode *player;
static id changed;

int shalom_mic_status(void) { return (int)[AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio]; }

int shalom_mic_allow(void) {
  if (shalom_mic_status() == AVAuthorizationStatusAuthorized) return 1;
  dispatch_semaphore_t s = dispatch_semaphore_create(0);
  __block BOOL ok = NO;
  [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) {
    ok = granted;
    dispatch_semaphore_signal(s);
  }];
  dispatch_semaphore_wait(s, DISPATCH_TIME_FOREVER);
  return ok;
}

// tapMic taps the microphone, keeps its first channel (the processed one) and turns it into 16 kHz.
static BOOL tapMic(NSError **err) {
  AVAudioInputNode *in = engine.inputNode;
  AVAudioFormat *f = [in outputFormatForBus:0];
  if (f.sampleRate == 0 || f.channelCount == 0) {
    *err = [NSError errorWithDomain:@"shalom" code:1 userInfo:@{NSLocalizedDescriptionKey : @"no microphone is connected"}];
    return NO;
  }
  AVAudioFormat *out = [engine.outputNode outputFormatForBus:0];
  if (out.sampleRate == 0 || out.channelCount == 0) out = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:f.sampleRate channels:2];
  AVAudioFormat *mono = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:f.sampleRate channels:1];
  AVAudioFormat *want = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:16000 channels:1];
  AVAudioConverter *conv = [[AVAudioConverter alloc] initFromFormat:mono toFormat:want];
  [in removeTapOnBus:0];
  [in installTapOnBus:0 bufferSize:1024 format:f block:^(AVAudioPCMBuffer *b, AVAudioTime *t) {
    if (!b.floatChannelData || b.frameLength == 0) return;
    AVAudioPCMBuffer *m = [[AVAudioPCMBuffer alloc] initWithPCMFormat:mono frameCapacity:b.frameLength];
    m.frameLength = b.frameLength;
    AVAudioFrameCount step = (AVAudioFrameCount)b.stride;
    for (AVAudioFrameCount i = 0; i < b.frameLength; i++) m.floatChannelData[0][i] = b.floatChannelData[0][i * step];
    AVAudioPCMBuffer *o = [[AVAudioPCMBuffer alloc] initWithPCMFormat:want frameCapacity:(AVAudioFrameCount)(b.frameLength * 16000 / f.sampleRate) + 64];
    __block BOOL given = NO;
    [conv convertToBuffer:o error:nil withInputFromBlock:^AVAudioBuffer *(AVAudioPacketCount n, AVAudioConverterInputStatus *st) {
      *st = given ? AVAudioConverterInputStatus_NoDataNow : AVAudioConverterInputStatus_HaveData;
      if (given) return nil;
      given = YES;
      return m;
    }];
    if (o.frameLength > 0) shalomHeard(o.floatChannelData[0], (int)o.frameLength);
  }];
  // Echo cancelling changes the speakers' format too. Left to itself the engine keeps the old one and
  // won't start (-10875), so connect them in the format they have now. Asked for any later than this,
  // that format is empty.
  [engine connect:engine.mainMixerNode to:engine.outputNode format:out];
  [engine prepare];
  return [engine startAndReturnError:err];
}

// startEngine opens the microphone and the speakers as one engine.
static BOOL startEngine(BOOL cancelEcho, NSError **err) {
  @try {
    engine = [AVAudioEngine new];
    if (cancelEcho) {
      if (![engine.inputNode setVoiceProcessingEnabled:YES error:err]) return NO;
      if (@available(macOS 14.0, *)) {
        AVAudioVoiceProcessingOtherAudioDuckingConfiguration d = {.enableAdvancedDucking = NO, .duckingLevel = AVAudioVoiceProcessingOtherAudioDuckingLevelMin};
        engine.inputNode.voiceProcessingOtherAudioDuckingConfiguration = d;
      }
    }
    player = [AVAudioPlayerNode new];
    [engine attachNode:player];
    [engine connect:player to:engine.mainMixerNode format:[[AVAudioFormat alloc] initStandardFormatWithSampleRate:22050 channels:1]];
    return tapMic(err);
  } @catch (NSException *x) {
    *err = [NSError errorWithDomain:@"shalom" code:2 userInfo:@{NSLocalizedDescriptionKey : x.reason ?: @"it would not start"}];
    return NO;
  }
}

char *shalom_engine_start(int raw) {
  @try {
    NSError *err = nil;
    // With echo cancelling a call works without headphones. Some devices refuse it: then without.
    if (raw || !startEngine(YES, &err)) {
      if (!raw) NSLog(@"voice: no echo cancelling: %@", err);
      shalom_engine_stop();
      err = nil;
      if (!startEngine(NO, &err)) {
        char *why = strdup(err.localizedDescription.UTF8String ?: "it would not start");
        shalom_engine_stop();
        return why;
      }
    }
    // Headphones plugged in or out: the engine stops itself, so tap the new microphone.
    changed = [NSNotificationCenter.defaultCenter addObserverForName:AVAudioEngineConfigurationChangeNotification object:engine queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *n) {
      NSError *e = nil;
      if (engine && !engine.isRunning) tapMic(&e);
    }];
    return NULL;
  } @catch (NSException *x) {
    shalom_engine_stop();
    return strdup(x.reason.UTF8String ?: "it would not start");
  }
}

void shalom_engine_stop(void) {
  if (changed) [NSNotificationCenter.defaultCenter removeObserver:changed];
  changed = nil;
  @try {
    [player stop];
    [engine.inputNode removeTapOnBus:0];
    [engine stop];
  } @catch (NSException *x) {
  }
  player = nil;
  engine = nil;
}

int shalom_play(const char *path, int clip) {
  @try {
    AVAudioFile *f = [[AVAudioFile alloc] initForReading:[NSURL fileURLWithPath:@(path)] error:nil];
    if (!f || !engine.isRunning) return 0;
    AVAudioFormat *now = [player outputFormatForBus:0];
    if (![now isEqual:f.processingFormat]) [engine connect:player to:engine.mainMixerNode format:f.processingFormat];
    [player scheduleFile:f atTime:nil completionCallbackType:AVAudioPlayerNodeCompletionDataPlayedBack completionHandler:^(AVAudioPlayerNodeCompletionCallbackType t) {
      shalomPlayed(clip);
    }];
    [player play];
    return 1;
  } @catch (NSException *x) {
    return 0;
  }
}

void shalom_play_stop(void) {
  @try { [player stop]; } @catch (NSException *x) {}
}

// The best voice installed for the user's language; nil is the system's default.
static AVSpeechSynthesisVoice *bestVoice(void) {
  NSString *lang = [AVSpeechSynthesisVoice currentLanguageCode];
  AVSpeechSynthesisVoice *best = nil;
  for (AVSpeechSynthesisVoice *v in AVSpeechSynthesisVoice.speechVoices)
    if ([v.language isEqualToString:lang] && v.quality > AVSpeechSynthesisVoiceQualityDefault && v.quality > best.quality) best = v;
  return best;
}

// shalom_say hands the sound of text to shalomSaid in pieces; the empty piece is the end. It needs the
// app's main run loop.
void shalom_say(const char *text, int id, float speed) {
  NSString *t = @(text);
  dispatch_async(dispatch_get_main_queue(), ^{
    static AVSpeechSynthesizer *synth; // the first use takes a second, later ones 30 ms
    static AVSpeechSynthesisVoice *voice;
    if (!synth) {
      synth = [AVSpeechSynthesizer new];
      voice = bestVoice();
    }
    AVSpeechUtterance *u = [AVSpeechUtterance speechUtteranceWithString:t];
    if (voice) u.voice = voice;
    // The scale isn't even: 0.5 is normal, and near 0.6 it is twice as fast.
    u.rate = AVSpeechUtteranceDefaultSpeechRate + (speed > 1 ? (speed - 1) * 0.16f : (speed - 1) * 0.9f);
    [synth writeUtterance:u toBufferCallback:^(AVAudioBuffer *b) {
      AVAudioPCMBuffer *p = (AVAudioPCMBuffer *)b;
      if (![p isKindOfClass:AVAudioPCMBuffer.class]) return;
      if (p.frameLength == 0) {
        shalomSaid(id, NULL, 0, 0);
      } else if (p.floatChannelData) {
        shalomSaid(id, p.floatChannelData[0], (int)p.frameLength, (int)p.format.sampleRate);
      } else if (p.int16ChannelData) {
        float *f = malloc(p.frameLength * sizeof(float));
        for (AVAudioFrameCount i = 0; i < p.frameLength; i++) f[i] = p.int16ChannelData[0][i] / 32768.0f;
        shalomSaid(id, f, (int)p.frameLength, (int)p.format.sampleRate);
        free(f);
      }
    }];
  });
}

void shalom_main_loop(void) { CFRunLoopRun(); }
