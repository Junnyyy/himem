# Report

Check a report made with synthetic lab commands. Never open a tester's report. Follow the [report rules](../../../../AGENTS.md#tester-reports) for real submissions.

## Sub-features

- `report-summary` checks counts, wait reasons, start reasons, missed samples, failures, and memory estimates.
- `report-private` checks for flags, assignments, command output, and paths. `TestMessages` in `internal/daemon` covers URLs.
- `report-broken` checks diagnostics after damage to the installation.

## How to get to it (user POV)

Run `~/.himem/bin/himem report > FILE` in Terminal or `himem report` in an agent session. The command prints the report without sending it.

## Driving it with the lab

1. Run `$LAB start codex 'make hold'` and `$LAB start codex 'make fail-told TOKEN=hunter2 --silent'`. After the wait notice, run `$LAB run person 'rm holding'` and `$LAB wait RUN` for both runs.
2. Run `$LAB run person '~/.himem/bin/himem report > ~/report.txt; sed "/^STATE/,\$d" ~/report.txt'`. Check `SUMMARY` for one wait of at least a second, one error, and a start reason for every command under `himem started`. Check `COMMANDS` for `make hold` and `make fail-told`. Every installation check should start with `ok`.
3. Run `$LAB run person 'grep -c -e hunter2 -e silent -e "went wrong" -e "$HOME" ~/report.txt'`. Expect `0` matches and exit 1. Record that count and the two summary counts.
4. Run `$LAB run person 'rm ~/.himem/bin/make ~/.himem/runs.jsonl; ~/.himem/bin/himem report | sed "/^STATE/,\$d"'`. Expect a report with `FAIL  no shim for make` and the repair command `~/.himem/bin/himem install`. An agent with himem on its path sees `himem install`.
5. Restore the lab with `$LAB run person '~/.himem/bin/himem install'`.

## Gotchas

- Lab builds use `(devel)` as the version.
- A password passed as a plain argument can appear in a report. The test covers an assignment, which the command display omits.
- Keep the report out of Git. Even a lab report identifies the Mac model and run times.
