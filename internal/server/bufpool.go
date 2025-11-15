package server

import (
	"sync"
)

// BufferPool manages a pool of reusable byte buffers to reduce memory allocations
// and garbage collection pressure during request processing.
type BufferPool struct {
	pool sync.Pool
}

// NewBufferPool creates a new buffer pool with a specified initial buffer size
func NewBufferPool(initialSize int) *BufferPool {
	return &BufferPool{
		pool: sync.Pool{
			New: func() interface{} {
				// Create a new buffer with the specified initial capacity
				// This avoids immediate reallocation for typical request sizes
				buf := make([]byte, 0, initialSize)
				return &buf
			},
		},
	}
}

// Get retrieves a buffer from the pool, creating a new one if necessary
func (bp *BufferPool) Get() *[]byte {
	buf := bp.pool.Get().(*[]byte)
	// Reset the buffer to zero length while preserving capacity
	*buf = (*buf)[:0]
	return buf
}

// Put returns a buffer to the pool for reuse
// The buffer capacity is preserved for future use
func (bp *BufferPool) Put(buf *[]byte) {
	// Only return buffers that aren't excessively large to avoid memory bloat
	// Buffers larger than 10MB are discarded to prevent holding too much memory
	if cap(*buf) <= 10*1024*1024 {
		bp.pool.Put(buf)
	}
}

// Global buffer pools for different purposes with appropriate initial sizes
var (
	// SmallBufferPool for small requests (up to 64KB)
	SmallBufferPool = NewBufferPool(64 * 1024)

	// MediumBufferPool for medium requests (up to 1MB)
	MediumBufferPool = NewBufferPool(1024 * 1024)

	// LargeBufferPool for large requests (up to 10MB)
	LargeBufferPool = NewBufferPool(10 * 1024 * 1024)
)

// GetBufferForSize returns an appropriate buffer pool based on the expected size
func GetBufferForSize(expectedSize int) *BufferPool {
	switch {
	case expectedSize <= 64*1024:
		return SmallBufferPool
	case expectedSize <= 1024*1024:
		return MediumBufferPool
	default:
		return LargeBufferPool
	}
}