package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var notShellCode = regexp.MustCompile(`^[\w~./&'-]*[A-Za-z&][\w~./&'-]*$`)

func TestDoctorWordsAreComplete(t *testing.T) {
	files, err := filepath.Glob("../../internal/setup/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no source of setup:", err)
	}
	missing := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ImportSpec:
				return false
			case *ast.Field:
				n.Tag = nil
			case *ast.BasicLit:
				if text, _ := strconv.Unquote(n.Value); n.Kind == token.STRING && !strings.Contains(text, "\n") {
					for _, word := range strings.Fields(text) {
						if word = strings.Trim(word, punctuation); notShellCode.MatchString(word) && !doctorWords[word] {
							missing[word] = true
						}
					}
				}
			}
			return true
		})
	}
	var list []string
	for word := range missing {
		list = append(list, word)
	}
	slices.Sort(list)
	if len(list) > 0 {
		t.Errorf("add these to setupWords in words.go: %q", strings.Join(list, " "))
	}
}
