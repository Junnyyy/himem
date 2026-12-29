package mac

import (
	"math"
	"testing"

	"github.com/Junnyyy/himem/internal/sched"
)

func TestCounterArithmetic(t *testing.T) {
	for _, c := range []struct {
		pressure uint32
		external uint32
		want     sched.Bytes
	}{
		{PressureNormal, 110, 10 + 20 + 5 + (110-20)/2},
		{PressureNormal, 15, 10 + 20 + 5}, // the counters were read at different moments
		{PressureWarning, 110, 10 + 20 + 5},
		{PressureCritical, 110, 10 + 20 + 5},
	} {
		if got := freePages(10, 20, 5, c.external, c.pressure); got != c.want {
			t.Errorf("pressure %d, external %d: %d pages, want %d", c.pressure, c.external, got, c.want)
		}
	}
	before := Reading{ticks: [4]uint32{math.MaxUint32, 10, 5, 2}}
	after := Reading{ticks: [4]uint32{1, 11, 6, 2}}
	if after.BusySince(before) != 0.75 || after.BusySince(after) != 0 {
		t.Error("CPU share across counter wrap or repeated reading")
	}
}
