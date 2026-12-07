package transport

const ReplayWindowSize uint64 = 128

// ReplayWindow tracks accepted UDP packet counters in a 128-packet sliding window.
// Call Check before AEAD verification (read-only) and Accept only after AEAD succeeds.
type ReplayWindow struct {
	initialized bool
	max         uint64
	bitmap      [2]uint64 // bit d (0..127) marks counter (max - d) as seen
}

// Check reports whether counter would be accepted without mutating window state.
func (w *ReplayWindow) Check(counter uint64) bool {
	if !w.initialized || counter > w.max {
		return true
	}
	diff := w.max - counter
	if diff >= ReplayWindowSize {
		return false
	}
	return w.bitmap[diff/64]&(uint64(1)<<(diff%64)) == 0
}

// Accept records counter in the window if it is unseen and within bounds.
func (w *ReplayWindow) Accept(counter uint64) bool {
	if !w.initialized {
		w.initialized = true
		w.max = counter
		w.bitmap = [2]uint64{1, 0}
		return true
	}
	if counter > w.max {
		shift := counter - w.max
		switch {
		case shift >= ReplayWindowSize:
			w.bitmap = [2]uint64{1, 0}
		case shift >= 64:
			w.bitmap[1] = w.bitmap[0] << (shift - 64)
			w.bitmap[0] = 1
		default:
			w.bitmap[1] = (w.bitmap[1] << shift) | (w.bitmap[0] >> (64 - shift))
			w.bitmap[0] = (w.bitmap[0] << shift) | 1
		}
		w.max = counter
		return true
	}
	diff := w.max - counter
	if diff >= ReplayWindowSize {
		return false
	}
	word, mask := diff/64, uint64(1)<<(diff%64)
	if w.bitmap[word]&mask != 0 {
		return false
	}
	w.bitmap[word] |= mask
	return true
}
