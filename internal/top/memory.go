package top

import (
	"math"
	"strings"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func memoryBar(s state.State, w int, k pen) []string {
	ram := s.Machine.RAM
	unused := min(max(0, s.Machine.Free), ram)
	free := min(max(0, s.ForAgents), unused)
	agents := sched.Bytes(0)
	for _, j := range s.Jobs {
		if !j.Waiting() {
			agents += j.Footprint
		}
	}
	apps := ram - unused - agents

	n := max(0, w-timeWidth-2)
	strip, drawn := "", 0
	for _, part := range []struct {
		glyph string
		style func(string) string
		end   sched.Bytes
	}{{"▓", k.dim, apps}, {"█", k.agents, ram - unused}, {"▒", k.agents, ram - free}, {"·", k.dim, ram}} {
		if more := scale(part.end, ram, n) - drawn; more > 0 {
			strip += part.style(strings.Repeat(part.glyph, more))
			drawn += more
		}
	}

	amount := func(b sched.Bytes) string { return " " + right(gb(b), width(gb(ram))) }
	appsAmount := amount(apps)
	// macOS counts compressed memory in a footprint at full size, so footprints can exceed the memory in use.
	if apps < 0 {
		appsAmount = right("?", width(appsAmount))
	}
	apart := func(parts ...string) string { return strings.Join(parts, "   ") }
	appsKey, agentsKey := k.dim("▓")+" apps", k.agents("█")+" agents"
	reservedKey, freeKey := k.agents("▒")+" reserved", k.dim("·")+" free"+k.bold(amount(free)+" GB")
	labels := freeKey
	for _, form := range []string{
		apart(appsKey+" and macOS"+appsAmount, agentsKey+amount(agents), reservedKey+amount(unused-free), freeKey),
		apart(appsKey+appsAmount, agentsKey+amount(agents), reservedKey+amount(unused-free), freeKey),
		apart(appsKey+appsAmount, agentsKey+amount(agents), freeKey),
		appsKey + " " + agentsKey + " " + k.dim("·") + " free " + k.bold(gb(free)+" GB"),
		appsKey + " " + agentsKey + " " + k.dim("·") + " free " + k.bold(gb(free)),
	} {
		if width(form) <= n {
			labels = form
			break
		}
	}
	return []string{right(k.bold("Memory"), timeWidth) + "  " + strip, left("", timeWidth+2) + labels}
}

func scale(part, whole sched.Bytes, n int) int {
	return int(math.Round(min(1, max(0, float64(part)/float64(whole))) * float64(n)))
}
