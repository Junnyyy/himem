package top

func help(w, h int, k pen) []string {
	const signs = 14
	lines := []string{header(k.bold("What this shows"), helpKeys, w, k)}
	blank := func() {
		if h >= 24 {
			lines = append(lines, "")
		}
	}
	paragraph := func(text string) {
		blank()
		lines = append(lines, wrap(text, min(w, 76))...)
	}
	paragraph("himem starts the heavy commands of your agents when this Mac has room for them. Waiting is normal.")
	for _, topic := range []struct {
		name  string
		signs [][2]string
	}{
		{"Memory", [][2]string{
			{k.dim("▓") + " apps", "macOS, and everything that your agents did not start"},
			{k.agents("█") + " agents", "what their commands use now"},
			{k.agents("▒") + " reserved", "what they will still need, and a little for macOS"},
			{k.dim("·") + " free", "room for the next command"},
		}},
		{"Running", [][2]string{
			{k.well("working"), "it makes progress. The time left is a guess from earlier runs."},
			{k.caution("slowed"), "other work keeps the processor busy"},
			{k.dim("idle"), "it does nothing now, like a server between requests"},
			{"another app", "such as Docker. Its memory counts under apps."},
		}},
		{"Waiting", [][2]string{
			{"starts in", "a guess from earlier runs. The top one is usually next."},
			{inLine, "a command above it goes first"},
			{k.caution("commands"), "running commands hold the memory that it needs"},
			{k.caution("apps"), "your apps hold that memory. Quitting one may help."},
			{k.caution("memory"), "the whole Mac is short of it. Quitting an app may help."},
		}},
	} {
		blank()
		name := k.bold(topic.name)
		for _, sign := range topic.signs {
			start := right(name, timeWidth) + "  " + left(sign[0], signs)
			for _, text := range wrap(sign[1], max(1, min(w-timeWidth-2-signs, 64))) {
				lines = append(lines, start+text)
				start = left("", timeWidth+2+signs)
			}
			name = ""
		}
	}
	paragraph("`himem status` prints more figures, and the commands that ended.")
	return lines
}
