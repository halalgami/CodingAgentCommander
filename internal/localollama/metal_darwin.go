//go:build darwin && cgo

package localollama

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Metal -framework Foundation
#import <Metal/Metal.h>

static unsigned long long cmdr_working_set(void) {
	id<MTLDevice> d = MTLCreateSystemDefaultDevice();
	if (d == nil) return 0;
	return (unsigned long long)d.recommendedMaxWorkingSetSize;
}
*/
import "C"

// Budget is Metal's recommended working set: how much memory models may use
// on this Mac (D-E12). 0 when Metal is unavailable.
func Budget() int64 { return int64(C.cmdr_working_set()) }
