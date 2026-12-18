package securestream

import (
	"fmt"
	"sync"
	"time"
)

var ErrReplay = fmt.Errorf("%w: repeated handshake", ErrAuth)
var ErrBadProof = fmt.Errorf("%w: invalid client proof", ErrAuth)

// replayTTL is how long an accepted salt is remembered, measured on the egress's
// OWN monotonic clock. It intentionally does not depend on the client's clock or
// any external time source, so the two nodes need no clock synchronization.
const replayTTL = 24 * time.Hour

// ReplayFilter remembers recently-accepted client salts so a captured handshake
// cannot be replayed. Entries expire after replayTTL (server-local), and the
// total size is bounded to stay memory-safe under flooding.
type ReplayFilter struct {
	mu      sync.Mutex
	seen    map[string]int // salt -> latest ring slot
	maxSize int
	order   []replayEntry
	oldest  int
}
type replayEntry struct {
	key   string
	until time.Time
}

// NewReplayFilter returns a filter bounded to roughly maxSize live entries.
func NewReplayFilter(maxSize int) *ReplayFilter {
	if maxSize <= 0 {
		maxSize = 50000
	}
	return &ReplayFilter{
		seen:    make(map[string]int),
		maxSize: maxSize,
	}
}

// Accept records salt as used and reports whether it was previously unseen. A
// replayed salt returns false.
func (f *ReplayFilter) Accept(salt []byte) bool {
	key := saltKey(salt)

	f.mu.Lock()
	defer f.mu.Unlock()

	now := time.Now()
	if slot, exists := f.seen[key]; exists && now.Before(f.order[slot].until) {
		return false
	}

	// Evict just the oldest entry. An expired key may have been accepted
	// again before its old slot was recycled.
	entry := replayEntry{key, now.Add(replayTTL)}
	if len(f.order) == f.maxSize {
		old := f.order[f.oldest]
		if f.seen[old.key] == f.oldest {
			delete(f.seen, old.key)
		}
		f.seen[key] = f.oldest
		f.order[f.oldest] = entry
		f.oldest = (f.oldest + 1) % f.maxSize
	} else {
		f.seen[key] = len(f.order)
		f.order = append(f.order, entry)
	}
	return true
}

// saltKey turns the raw salt bytes into a map key. Salts are already
// high-entropy, so the raw bytes serve directly as the key.
func saltKey(salt []byte) string {
	return string(salt)
}
