#import <CoreML/CoreML.h>
#include "coreml_darwin.h"

void *shalom_ml_load(const char *path, char **why) {
  @autoreleasepool {
    MLModelConfiguration *c = [MLModelConfiguration new];
    c.computeUnits = MLComputeUnitsCPUOnly; // its author measured the CPU as fastest for these
    NSError *e = nil;
    MLModel *m = [MLModel modelWithContentsOfURL:[NSURL fileURLWithPath:@(path)] configuration:c error:&e];
    if (!m) {
      *why = strdup(e.localizedDescription.UTF8String ?: "it would not load");
      return NULL;
    }
    return (void *)CFBridgingRetain(m);
  }
}

void shalom_ml_free(void *model) { if (model) CFBridgingRelease(model); }

static MLMultiArray *array(const float *v, const int *dims, int n) {
  NSMutableArray *shape = [NSMutableArray new];
  NSInteger len = 1;
  for (int i = 0; i < n; i++) { [shape addObject:@(dims[i])]; len *= dims[i]; }
  MLMultiArray *a = [[MLMultiArray alloc] initWithShape:shape dataType:MLMultiArrayDataTypeFloat32 error:nil];
  if (a) memcpy(a.dataPointer, v, len * sizeof(float)); // a new array is packed
  return a;
}

int shalom_ml_run(void *model, const float *a, const int *aDims, int aN, const float *b, const int *bDims, int bN, float *out, int outLen) {
  @autoreleasepool {
    MLModel *m = (__bridge MLModel *)model;
    NSMutableDictionary *in = [NSMutableDictionary new];
    for (NSString *name in m.modelDescription.inputDescriptionsByName) {
      NSUInteger n = m.modelDescription.inputDescriptionsByName[name].multiArrayConstraint.shape.count;
      MLMultiArray *v = n == (NSUInteger)aN ? array(a, aDims, aN) : b && n == (NSUInteger)bN ? array(b, bDims, bN) : nil;
      if (!v) return 1;
      in[name] = v;
    }
    NSError *e = nil;
    MLDictionaryFeatureProvider *p = [[MLDictionaryFeatureProvider alloc] initWithDictionary:in error:&e];
    id<MLFeatureProvider> r = p ? [m predictionFromFeatures:p error:&e] : nil;
    MLMultiArray *o = [r featureValueForName:m.modelDescription.outputDescriptionsByName.allKeys.firstObject].multiArrayValue;
    if (!o || o.count != outLen) return 1;
    // Its rows can have padding between them, so walk it by its strides.
    NSUInteger n = o.shape.count;
    NSInteger dims[8], step[8], at[8] = {0}, off = 0;
    if (n > 8) return 1;
    for (NSUInteger i = 0; i < n; i++) { dims[i] = o.shape[i].integerValue; step[i] = o.strides[i].integerValue; }
    BOOL half = o.dataType == MLMultiArrayDataTypeFloat16;
    if (!half && o.dataType != MLMultiArrayDataTypeFloat32) return 1;
    for (int k = 0; k < outLen; k++) {
      out[k] = half ? (float)((__fp16 *)o.dataPointer)[off] : ((float *)o.dataPointer)[off];
      for (NSInteger d = (NSInteger)n - 1; d >= 0; d--) {
        off += step[d];
        if (++at[d] < dims[d]) break;
        off -= step[d] * dims[d];
        at[d] = 0;
      }
    }
    return 0;
  }
}
