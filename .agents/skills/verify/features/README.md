# Verify a himem feature

[Start a fresh lab](../SKILL.md#start-a-lab) for each guide. Follow the steps in order. Replace `NAME` with the lab name and `RUN` with the printed run number. If you repeat a step, choose a new target name. A known small command can skip the queue.

| Guide | What to check |
|---|---|
| [Queue](queue.md) | Waits, turns, cancellation, stalled launches, and daemon recovery |
| [Agent path](agent-path.md) | Shell paths, session instructions, and commands that bypass the queue |
| [Install](install.md) | Installation, diagnosis, repair, and removal |
| [Status](status.md) | Text and JSON snapshots |
| [Top](top.md) | Live updates, help, and terminal restoration |
| [Report](report.md) | Diagnostics, wait and start reasons, lost commands, and private data |

Record the feature, sub-feature IDs, and run numbers. If an entry point is unavailable, report the command and what was missing. Check each entry point separately.

## Maintain the guides

Update the guide in the same commit as a behavior change. Keep the introduction and four sections in order. Use `Sub-features`, `How to get to it (user POV)`, `Driving it with the lab`, and `Gotchas`. Describe observable results here and explain decisions in the [design](../../../../docs/design.md).
