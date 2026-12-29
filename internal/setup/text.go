package setup

// sessionText is written for an agent that has never heard of himem. It states facts, because
// Claude Code may treat orders in a hook as an attack. It must not hold a phrase that Codex
// reads as a denial. See TestTextNeverLooksLikeADenial.
const sessionText = `Several coding agents share this Mac. A tool called himem starts their heavy commands, such as builds, tests and installs, when there is room for them. Type commands as usual; himem is already in the path.
- A command may wait before it starts. Lines beginning "himem:" on stderr say why. A pipe or redirect hides them.
- If a command is silent or slow, run ` + "`himem status`" + `. It lists what is running and what is waiting.
- Waiting counts toward your tool's timeout, so a long timeout or a background run suits builds and tests.
- A command stopped while it was queued did nothing, and can be run again.`

var codexMark = block{
	text: "<!-- himem:begin -->\n" + sessionText + "\n<!-- himem:end -->",
	sign: "<!-- himem:begin -->",
}
