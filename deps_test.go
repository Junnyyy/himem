package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

var allowedModules = []string{
	"golang.org/x/sys",
}

func TestModuleGraphIsAllowlisted(t *testing.T) {
	// Go's test cache tracks files opened by the test itself, not by go list.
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
