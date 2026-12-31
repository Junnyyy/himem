# Report

`himem report` prints one text that a tester can send. It holds a summary, the result of doctor, the state, and the recent commands. himem sends nothing by itself.

## Sub-features

- `report-summary`: it counts commands, waits, reasons, failures, and commands that used far less memory than himem expected.
- `report-private`: it leaves out flags, web addresses, output, and folders.
- `report-broken`: a himem that is damaged still gives a report.

## How to get to it (user POV)

- A person runs `~/.himem/bin/himem report > FILE`, or asks an agent to run `himem report`.

## Driving it with the lab

Preconditions: a new lab.

- **Activity.** Run `$LAB start codex 'make hold'`, then `$LAB start codex 'make fail-told TOKEN=hunter2 --silent'`. After its notice, run `$LAB run person 'rm holding'` and wait for both.
- **Report.** Run `$LAB run person '~/.himem/bin/himem report > ~/report.txt; sed "/^STATE/,\$d" ~/report.txt'`. `SUMMARY` counts one command that waited for 1 s or more, and one that ended with an error. `COMMANDS` has `make hold` and `make fail-told`. Every line of `INSTALLATION` starts with `ok`.
- **Private.** Run `$LAB run person 'grep -c -e hunter2 -e silent -e "went wrong" -e "$HOME" ~/report.txt'`. It prints `0`, and `grep` then exits with 1.
- **Broken.** Run `$LAB run person 'rm ~/.himem/bin/make ~/.himem/runs.jsonl; ~/.himem/bin/himem report | sed "/^STATE/,\$d"'`. It still prints a report, and `INSTALLATION` has ``FAIL  no shim for make. Run `~/.himem/bin/himem install`.`` The command has its full path, because the shell of a person does not find `himem`. In a report from `$LAB run codex`, the command is `himem install`.
- **Proof.** Quote the two counts of **Report** and the `0` of **Private**.

## Gotchas

- The version in a report from a lab is `(devel)`, because the lab builds himem without the commit. With the commit in it, `check` would fail after each commit.
- This is about reports from a lab. Never open the report of a tester. The root `AGENTS.md` says how to read one.
- A report shows the model of this Mac and when commands ran. Do not commit or quote it, apart from the line that proves your point.
- A password that was typed as a plain word stays in a report. That is known, and `himem report` says so in its first lines.
- After **Broken**, run `$LAB run person '~/.himem/bin/himem install'` before the next journey.
