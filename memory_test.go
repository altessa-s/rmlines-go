// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package rmlines

import (
	"errors"
	"math"
	"testing"
)

// TestCAllocationFailure pins that an allocation no host can satisfy returns nil, and that
// allocSlice reports ErrOutOfMemory for it.
func TestCAllocationFailure(t *testing.T) {
	var mem cMemory
	defer mem.free()

	if mem.alloc(1, 1) == nil {
		t.Fatal("small allocation failed")
	}

	// No address space can hold this product on either a 32- or a 64-bit host.
	if mem.alloc(math.MaxInt, 16) != nil {
		t.Fatal("oversized allocation succeeded")
	}

	if buf, err := allocSlice[[16]byte](&mem, math.MaxInt); buf != nil || !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("allocation returned %v, %v", buf, err)
	}
}
