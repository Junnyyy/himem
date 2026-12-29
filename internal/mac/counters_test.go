package mac

import (
	"math"
	"testing"
)

func TestCounterArithmetic(t *testing.T) {
	if freePages(2, 13, 4) != 4 || freePages(13, 2, 4) != 9 || freePages(1, 2, 4) != 0 {
		t.Error("each page count must saturate separately")
	}
	before := Reading{ticks: [4]uint32{math.MaxUint32, 10, 5, 2}}
	after := Reading{ticks: [4]uint32{1, 11, 6, 2}}
	if after.BusySince(before) != 0.75 || after.BusySince(after) != 0 {
		t.Error("CPU share across counter wrap or repeated reading")
	}
}
