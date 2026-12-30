# Working on himem

`docs/design.md` says what himem does and why. Change it in the same commit as the behavior. Folders with their own `AGENTS.md` hold what their tests cannot tell you.

- Run `go test -race -short ./... && go test ./...`, `go vet ./...`, and `gofmt -l .` before you commit. `gofmt -l` exits with 0 even when it lists files.
- Never test against the real `~/.himem`, `~/.claude`, `~/.codex`, or zsh files. Every command takes its folders from `setup.Config`, and tests give it temporary ones. A test that needs launchd uses a label that starts with `dev.himem.lab.` and removes it.
- Text that an agent can read must not match `words.Denial`. Codex takes those phrases for a sandbox denial and runs the command again.
- Do not add a module. `deps_test.go` lists the one that is allowed.
- Values marked *uncalibrated* in the design come from a simulation. Do not describe them as measured.
- Do not open a tester's report. It can hold a password. Run `go run ./tools/reports add FILE`, and read what `go run ./tools/reports show NAME` prints.
- Never commit a tester's report, also not a saved or renamed one, or a test that needs it. Put only totals in a pull request. Run `go run ./tools/reports hooks` once in a new clone, and do not use `--no-verify`.
