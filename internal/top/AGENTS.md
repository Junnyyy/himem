# Changing the dashboard

Before you add something to the screen, name the question of the person that it answers. `docs/design.md` lists the questions. An earlier version copied system monitors, with a history, a bar for the cores, and eight columns for each command. The person who uses it found it too complicated.

Look at the screen before you commit a change. The golden files hold the text, but not the colours, the bold text, or the dim text.

- To see the live screen without a daemon, run `go run ./internal/top/testdata/look top typical`.
- To see the colours of every example, make a folder `DIR` and run `go test ./internal/top -run TestScreens -ansi DIR`. Look at the files on a dark and on a white background.
- The picture in the README is `assets/top.svg`. `go test ./internal/top -update` draws it again. Do not replace it with a PNG, because the guard takes no PNG: a screenshot can show a tester's data, and the guard cannot read it.
- `TestEveryWindowSize` draws help once per size and colour setting because `help` reads no machine state. If the page starts to use the state, exercise those cases too.
