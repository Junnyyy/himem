package main

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const longestRedraw = 700 * time.Millisecond

var oneKey = regexp.MustCompile(`(?s)\x1b\[[0-?]*[ -/]*[@-~]|\x1bO.|.`)

// top shows himem top on a terminal that script(1) makes, because a command of an agent has none.
func (l lab) top(size, keys string) error {
	var columns, rows int
	if _, err := fmt.Sscanf(size, "%dx%d", &columns, &rows); err != nil || columns < 1 || rows < 1 {
		return errors.New("give the size of the terminal as columns and rows, such as 100x24")
	}
	keys, err := strconv.Unquote(`"` + keys + `"`)
	if err != nil {
		return errors.New(`the keys are characters such as ?q, or codes such as \x1b for Escape and \x03 for Ctrl-C`)
	}
	downWaits, err := l.makeDownWait()
	if err != nil {
		return err
	}
	defer downWaits.Close()
	r, err := l.record("top")
	if err != nil {
		return err
	}
	if err := r.recordProcess(); err != nil {
		return err
	}
	if err := r.write("command", fmt.Sprintf("himem top on %s, keys %q\n", size, keys)); err != nil {
		return err
	}
	const line = `stty columns "$1" rows "$2"; before=$(stty -g); ~/.himem/bin/himem top; status=$?
[ "$(stty -g)" = "$before" ] && echo "The terminal is as it was." || echo "THE TERMINAL HAS CHANGED."
exit $status`
	cmd := exec.Command("/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", line, "sh", strconv.Itoa(columns), strconv.Itoa(rows))
	cmd.Dir, cmd.Env = l.at("home", "project"), l.environment()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var output recording
	cmd.Stdout, cmd.Stderr = &output, &output
	keyboard, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()

	var shown strings.Builder
	show := func(when string) error {
		select {
		case <-ended:
		case <-time.After(longestRedraw):
		}
		text, err := screen(output.bytes(), columns, rows)
		fmt.Fprintf(&shown, "--- %s\n%s\n", when, text)
		return err
	}
	problem := show("at the start")
	for _, key := range oneKey.FindAllString(keys, -1) {
		_, _ = keyboard.Write([]byte(key))
		problem = errors.Join(problem, show(fmt.Sprintf("after %q", key)))
	}
	end := "closed by the lab"
	select {
	case <-ended:
		end = strconv.Itoa(cmd.ProcessState.ExitCode())
		fmt.Fprintf(&shown, "--- himem top ended, exit %s\n", end)
	default:
		_ = unix.Kill(-cmd.Process.Pid, unix.SIGTERM)
		<-ended
		fmt.Fprintln(&shown, "--- himem top was still open after the last key, so the lab closed it")
	}
	fmt.Printf("run %s: %s\n%s", r.number(), r.read("command"), shown.String())
	return errors.Join(problem, r.write("screens", shown.String()), r.write("screens.ansi", string(output.bytes())), r.write("exit", end))
}

type recording struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (r *recording) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.data.Write(b)
}

func (r *recording) bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return bytes.Clone(r.data.Bytes())
}

func screen(output []byte, columns, rows int) (string, error) {
	blank := func() [][]rune {
		grid := make([][]rune, rows)
		for i := range grid {
			grid[i] = []rune(strings.Repeat(" ", columns))
		}
		return grid
	}
	grid := blank()
	row, column := 0, 0
	ordinary, ordinaryRow, ordinaryColumn := grid, row, column
	var unknown error
	text := []rune(string(output))
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\r':
			column = 0
		case c == '\n':
			row = min(row+1, rows-1)
		case c == '\x1b':
			end := i + 2
			for end < len(text) && (text[end] < '@' || text[end] > '~') {
				end++
			}
			if end >= len(text) {
				return draw(grid), unknown
			}
			code := string(text[i+1 : end+1])
			i = end
			var toRow, toColumn int
			switch _, notAMove := fmt.Sscanf(code, "[%d;%dH", &toRow, &toColumn); {
			case notAMove == nil:
				row, column = min(toRow, rows)-1, min(toColumn, columns)-1
			case code == "[K":
				for ; column < columns; column++ {
					grid[row][column] = ' '
				}
			case code == "[?1049h":
				ordinary, ordinaryRow, ordinaryColumn = grid, row, column
				grid = blank()
			case code == "[?1049l":
				grid, row, column = ordinary, ordinaryRow, ordinaryColumn
			case strings.HasSuffix(code, "m"), strings.HasPrefix(code, "[?7"), strings.HasPrefix(code, "[?25"):
			default:
				unknown = fmt.Errorf("himem top used the code %q, which the lab cannot show", code)
			}
		case column < columns:
			grid[row][column] = c
			column++
		}
	}
	return draw(grid), unknown
}

func draw(grid [][]rune) string {
	var lines []string
	for _, row := range grid {
		lines = append(lines, strings.TrimRight(string(row), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}
