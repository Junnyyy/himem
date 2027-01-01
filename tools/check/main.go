// Command check runs what a commit of himem has to pass. The ci workflow runs the same.
// With no arguments it runs both suites and prints details only on failure.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

type step struct {
	name       string
	command    string
	mustBeMute bool // it exits with 0 even when it finds something, and prints what it found
}

var raceSteps = []step{
	{name: "modules are tidy", command: "go mod tidy -diff"},
	{name: "modules are unchanged", command: "go mod verify"},
	{name: "format", command: "gofmt -l .", mustBeMute: true},
	{name: "vet", command: "go vet ./..."},
	{name: "build as released", command: "env CGO_ENABLED=0 go build -trimpath -o /dev/null ./..."},
	{name: "tests with the race detector", command: "go test -race -short -count=1 ./..."},
}

var fullSteps = []step{
	// The simulation is slow under the race detector, and has no shared state.
	{name: "all tests", command: "go test -count=1 ./..."},
}

func checks(args []string) ([]step, error) {
	switch {
	case len(args) == 0:
		return slices.Concat(raceSteps, fullSteps), nil
	case slices.Equal(args, []string{"race"}):
		return raceSteps, nil
	case slices.Equal(args, []string{"full"}):
		return fullSteps, nil
	}
	return nil, errors.New("usage: check [race|full]")
}

func main() {
	steps, err := checks(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	failed := false
	for _, s := range steps {
		began := time.Now()
		out, err := s.run()
		if err != nil {
			failed = true
			fmt.Printf("FAIL  %s: %s\n%s%v\n", s.name, s.command, out, err)
			continue
		}
		if len(os.Args) > 1 {
			fmt.Print(out)
		}
		fmt.Printf("ok    %s, %s\n", s.name, time.Since(began).Round(time.Second))
	}
	if failed {
		os.Exit(1)
	}
}

func (s step) run() (string, error) {
	words := strings.Fields(s.command)
	out, err := exec.Command(words[0], words[1:]...).CombinedOutput()
	if err == nil && s.mustBeMute && len(out) > 0 {
		err = errors.New("the files above need it")
	}
	return string(out), err
}
