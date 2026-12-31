// Command look shows what himem prints for an example state, without a daemon.
//
//	go run ./internal/top/testdata/look top crowded       the dashboard, q to leave
//	go run ./internal/top/testdata/look status typical    himem status
//	go run ./internal/top/testdata/look json typical      himem status --json
//	go run ./internal/top/testdata/look write DIR typical DIR/state.json, new every 2 s
//
// The examples keep their age: "stopped" and "asleep" stay old.
package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/top"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "look:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	began := time.Now()
	all := examples.All(began)
	if len(args) == 0 || all[args[len(args)-1]].Version == 0 {
		return fmt.Errorf("say top, status, json or write DIR, and then one of %s", strings.Join(slices.Sorted(maps.Keys(all)), ", "))
	}
	name := args[len(args)-1]
	if args[0] == "write" && len(args) == 3 {
		return play(args[1], name, began)
	}
	dir, err := os.MkdirTemp("", "himem-look-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := write(dir, name, began, began); err != nil {
		return err
	}
	switch args[0] {
	case "top":
		go play(dir, name, began)
		return top.Run(dir)
	case "status", "json":
		return top.Status(os.Stdout, dir, args[0] == "json")
	}
	return fmt.Errorf("unknown request %q", args[0])
}

func play(dir, name string, began time.Time) error {
	for {
		if err := write(dir, name, began, time.Now()); err != nil {
			return err
		}
		time.Sleep(2 * time.Second)
	}
}

// write moves the example's figures a little, as a daemon does with each sample.
func write(dir, name string, began, now time.Time) error {
	s := examples.All(began)[name]
	since := now.Sub(began)
	s.Updated = s.Updated.Add(since)
	for i := range s.Jobs {
		j := &s.Jobs[i]
		if !j.Waiting() && began.Sub(j.ProgressAt) < time.Second {
			j.ProgressAt = now
			wave := math.Sin(since.Seconds() / 25)
			grown := sched.Bytes(wave * float64(j.Footprint) / 2)
			j.Cores *= 1 + wave/2
			j.Footprint += grown
			s.Machine.Free -= grown
		}
		if j.Decision.Wait > 0 {
			j.Decision.Wait = max(1, j.Decision.Wait-since)
		}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	next := filepath.Join(dir, "state.json.next")
	if err := os.WriteFile(next, data, 0o600); err != nil {
		return err
	}
	return os.Rename(next, filepath.Join(dir, "state.json"))
}
