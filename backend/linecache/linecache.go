// linecache/linecache.go
//
// Go wrapper around the cgo direct-mapped ring-buffer cache.
// Each connected client gets one GoLineCache instance.
//
// CONCURRENCY: an internal sync.Mutex serialises all C calls so that
// the caller (handlers) doesn't need to worry about concurrent access.

package linecache

/*
#cgo CFLAGS: -I${SRCDIR}
#include "linecache.h"
#include <stdlib.h>
*/
import "C"
import (
	"sync"
	"unsafe"
)

// CachedLine is the Go representation of a hit in the cache.
type CachedLine struct {
	LineID  int
	Version int
	Content string
}

// GoLineCache wraps a C LineCache with a Go mutex for safety.
type GoLineCache struct {
	mu  sync.Mutex
	ptr *C.LineCache
}

// New allocates a new GoLineCache. Call Destroy() when done.
func New() *GoLineCache {
	return &GoLineCache{
		ptr: C.lc_create(),
	}
}

// Destroy frees the underlying C struct. Safe to call on nil.
func (g *GoLineCache) Destroy() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ptr != nil {
		C.lc_destroy(g.ptr)
		g.ptr = nil
	}
}

// QueryRange checks which line IDs in [start, end) are missing from the cache.
// It evicts any stale occupants and returns a slice of IDs that need to be
// fetched from the file store and passed to Store().
func (g *GoLineCache) QueryRange(start, end int) []int {
	g.mu.Lock()
	defer g.mu.Unlock()

	count := end - start
	if count <= 0 {
		return nil
	}

	// Allocate a C int array large enough for all possible misses.
	missing := (*C.int)(C.malloc(C.size_t(count) * C.size_t(unsafe.Sizeof(C.int(0)))))
	defer C.free(unsafe.Pointer(missing))

	var missCount C.int
	C.lc_query_range(g.ptr, C.int(start), C.int(end), missing, &missCount)

	n := int(missCount)
	if n == 0 {
		return nil
	}

	// Copy results into a Go slice.
	result := make([]int, n)
	missSlice := (*[1 << 28]C.int)(unsafe.Pointer(missing))[:n:n]
	for i, v := range missSlice {
		result[i] = int(v)
	}
	return result
}

// Store writes a line into the cache.
func (g *GoLineCache) Store(lineID, version int, content string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cs := C.CString(content)
	defer C.free(unsafe.Pointer(cs))
	C.lc_store(g.ptr, C.int(lineID), C.int(version), cs)
}

// Get retrieves a cached line. Returns (CachedLine, true) on hit.
func (g *GoLineCache) Get(lineID int) (CachedLine, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	slot := C.lc_get(g.ptr, C.int(lineID))
	if slot == nil {
		return CachedLine{}, false
	}
	return CachedLine{
		LineID:  lineID,
		Version: int(slot.version),
		Content: C.GoString(&slot.content[0]),
	}, true
}

// UpdateContent updates content and version for a line already in the cache.
// No-op if the line is not currently cached.
func (g *GoLineCache) UpdateContent(lineID, version int, content string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cs := C.CString(content)
	defer C.free(unsafe.Pointer(cs))
	C.lc_update_content(g.ptr, C.int(lineID), C.int(version), cs)
}

// Evict removes a line from the cache if present.
func (g *GoLineCache) Evict(lineID int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	C.lc_evict(g.ptr, C.int(lineID))
}
