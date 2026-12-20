// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package rmlines

/*
#include "rmlines/rmlines.h"
*/
import "C"

import (
	"strconv"
	"strings"
)

// ItemID is what a page calls one item of its scene, a stroke or a highlight:
// the author of the edit and its counter. It is the handle an edit finds the
// item by, and by nothing about its looks.
type ItemID struct {
	// Author is the index of the edit's author in the page's author table.
	Author uint8
	// Counter is the author's counter for the item.
	Counter uint64
}

// MaxItemIDLength is how many bytes the spelling of the widest identifier
// takes.
const MaxItemIDLength = 24

// toC converts the identifier to its C layout.
func (id ItemID) toC() C.rm_item_id {
	return C.rm_item_id{author: C.uint8_t(id.Author), counter: C.uint64_t(id.Counter)}
}

// itemIDsToC converts a slice of identifiers to their C layout.
func itemIDsToC(ids []ItemID) []C.rm_item_id {
	out := make([]C.rm_item_id, len(ids))
	for i, id := range ids {
		out[i] = id.toC()
	}
	return out
}

// String spells the identifier as author:counter.
func (id ItemID) String() string {
	var buf [MaxItemIDLength + 1]C.char
	n := C.rm_item_id_format(id.toC(), &buf[0], C.size_t(len(buf)))
	return C.GoStringN(&buf[0], n)
}

// Equal reports whether two identifiers name the same item.
func (id ItemID) Equal(other ItemID) bool {
	return bool(C.rm_item_id_equal(id.toC(), other.toC()))
}

// ParseItemID reads an identifier out of its author:counter spelling. Each
// number takes one leading sign, a plus on anything and a minus only on a
// nought; anything else — an author past 255, a counter past 64 bits, a space,
// a third part — is refused with an error matching [ErrInvalidArgument].
func ParseItemID(s string) (ItemID, error) {
	// A NUL would end the C string early and leave its tail unread.
	if strings.IndexByte(s, 0) < 0 {
		var mem cMemory
		defer mem.free()
		text, err := mem.cString(s)
		if err != nil {
			return ItemID{}, err
		}
		var out C.rm_item_id
		if C.rm_item_id_parse(text, &out) {
			return itemIDFromC(out), nil
		}
	}
	return ItemID{}, &Error{
		Status:  StatusInvalidArgument,
		Message: "not an item identifier: " + strconv.Quote(s),
	}
}
