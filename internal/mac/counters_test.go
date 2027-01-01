package mac

import (
	"math"
	"testing"

	"github.com/Junnyyy/himem/internal/sched"
)

func TestCompressorShare(t *testing.T) {
	for _, c := range []struct {
		name  string
		level uint32
		wired uint32
		want  int
	}{
		{"half of what isn't wired", 40, 200, 50},
		{"nothing wired", 30, 0, 70},
		{"almost nothing compressed", 80, 200, 1},
		{"a level from before the wired count rose", 90, 200, 1},
		{"everything wired", 0, 1000, 0},
		{"a level that isn't a percent", 101, 0, 0},
	} {
		if got := compressorShare(c.level, c.wired, 1000); got != c.want {
			t.Errorf("%s: %d%%, want %d%%", c.name, got, c.want)
		}
	}
}

func TestCounterArithmetic(t *testing.T) {
	for _, c := range []struct {
		pressure uint32
		external uint32
		want     sched.Bytes
	}{
		{PressureNormal, 110, 10 + 20 + 5 + (110-20)/2},
		{PressureNormal, 15, 10 + 20 + 5},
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
