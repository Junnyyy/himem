# Feature map of himem

Each file here says how to reach one feature, how to drive it in a lab, and what proves that it works. Change the file in the same commit as the behavior.

## Before each journey

- Make a new lab for each feature file, as in [the skill](../SKILL.md). himem remembers earlier commands, so a used lab gives different results.
- Do the steps of a file in their order. Each one is a literal command after `LAB=~/Library/Caches/himem-lab/NAME/lab`. Replace `NAME`, and replace `RUN` with the number that `$LAB start` printed.
- If you repeat a step, use a new name for `make quick-ANY` or `make fail-ANY`. A command that the lab has run before can skip the queue.

## Proof

- Name the feature, the sub-feature, and the run numbers in your report.
- If you cannot reach an entry point, report the command that you tried and what was missing. Do not count it as covered by another entry point.

## The form of a feature file

A title and one paragraph, then four sections in this order: `Sub-features`, `How to get to it (user POV)`, `Driving it with the lab`, and `Gotchas`. Describe what a user sees. The reasons are in [the design](../../../../docs/design.md).

## Features

- [Queue](queue.md): a heavy command waits, says why, and starts by itself.
- [Agent path](agent-path.md): which commands of which agent go through himem.
- [Install](install.md): install, doctor, repair, and uninstall.
- [Status](status.md): `himem status` and its JSON.
- [Top](top.md): the live screen for a person.
- [Report](report.md): what a tester sends.
