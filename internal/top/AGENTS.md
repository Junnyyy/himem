# Check the dashboard

Before adding anything to the screen, identify the [question it answers](../../docs/design.md#status-and-the-dashboard). Keep detailed history and CPU figures in `himem status`.

`himem report` counts a job in `state.json` as lost if its process is gone and no daemon runs. Give the jobs of a test this process's ID and start time if they should still run. Read `state.json` before `runs.jsonl`. A daemon that starts in between moves lost jobs from the first file to the second.

Inspect the screen before committing. Golden files omit colour, bold, and dim text.

- Run `go run ./internal/top/testdata/look top typical` for a live example without a daemon.
- Create a directory `DIR` and run `go test ./internal/top -run TestScreens -ansi DIR`. View the examples on both dark and white backgrounds.
- Run `go test ./internal/top -update` to regenerate the [README image](../../assets/top.svg). Keep the generated SVG. The report guard rejects PNGs because a screenshot can expose tester data.
- `TestEveryWindowSize` draws help once per size and colour setting because `help` reads no machine state. If the page starts to use the state, exercise those cases too.
