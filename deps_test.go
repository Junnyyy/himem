package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// Every module in the graph runs with himem's privileges on the user's machine.
// Adding one here is the review step.
var allowedModules = []string{
	"golang.org/x/sys",
}

func TestModuleGraphIsAllowlisted(t *testing.T) {
	// go test caches a pass unless the test itself opens the file; go list does not count.
	if _, err := os.ReadFile("go.mod"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "list", "-m", "-f", "{{if not .Main}}{{.Path}}{{with .Replace}} => {{.Path}}{{end}}{{end}}", "all").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	got := strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' })
	if !slices.Equal(got, allowedModules) {
		t.Errorf("module graph = %q, want %q", got, allowedModules)
	}
}
