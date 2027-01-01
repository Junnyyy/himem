package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/Junnyyy/himem/internal/words"
)

func main() {
	if err := check(); err != nil {
		if _, exited := errors.AsType[*exec.ExitError](err); !exited {
			fmt.Fprintln(os.Stderr, "checksaves:", message(err.Error()))
		}
		os.Exit(1)
	}
}

func message(text string) string {
	return words.Denial.ReplaceAllString(text, "macOS refuses access")
}

func check() error {
	dir, err := os.MkdirTemp("", "himem-saves-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	replace := map[string]string{
		"internal/setup/checksaves_test.go": "tools/checksaves/testdata/saves_test.go",
	}
	for _, name := range []string{"file.go", "edit.go"} {
		source := "internal/setup/" + name
		replace[source] = filepath.Join(dir, name)
		if err := instrument(source, replace[source]); err != nil {
			return err
		}
	}
	data, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		return err
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, data, 0o600); err != nil {
		return err
	}
	out, err := exec.Command("go", "test", "-overlay", overlay, "-count=1", "-v", "-run", "^TestEditorSaves$", "./internal/setup").CombinedOutput()
	fmt.Print(message(string(out)))
	if err == nil && !bytes.Contains(out, []byte("save positions checked")) {
		return errors.New("the check did not finish")
	}
	return err
}

func instrument(source, dest string) error {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, source, nil, parser.ParseComments)
	if err != nil {
		return err
	}
	for _, decl := range file.Decls {
		instrumentCalls(decl)
	}
	var out bytes.Buffer
	if err := format.Node(&out, files, file); err != nil {
		return err
	}
	if filepath.Base(source) == "file.go" {
		out.WriteString("\nvar beforeFileOp = func(op, path string) string { return path }\n")
	}
	return os.WriteFile(dest, out.Bytes(), 0o600)
}

func instrumentCalls(decl ast.Decl) {
	fn, _ := decl.(*ast.FuncDecl)
	for node := range ast.Preorder(decl) {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			continue
		}
		name := types.ExprString(call.Fun)
		i := 0
		switch name {
		case "os.Stat", "os.Lstat", "os.ReadFile", "os.Remove", "filepath.EvalSymlinks", "unix.Stat", "unix.Access", "unix.Clonefile":
		case "os.Rename", "unix.RenamexNp":
			if fn != nil && fn.Name.Name == "finishSwap" {
				name += " recovery"
			}
			call.Args[0] = observe(name+" source", call.Args[0])
			i = 1
		default:
			continue
		}
		call.Args[i] = observe(name, call.Args[i])
	}
}

func observe(op string, path ast.Expr) ast.Expr {
	return &ast.CallExpr{
		Fun:  ast.NewIdent("beforeFileOp"),
		Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(op)}, path},
	}
}
