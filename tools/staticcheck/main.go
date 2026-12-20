package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Finding struct {
	Rule, File string
	Line       int
	Message    string
}
type Report struct {
	Tool     string
	Files    []string
	Findings []Finding
	Errors   []string
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: staticcheck ROOT")
		os.Exit(2)
	}
	root := os.Args[1]
	rep := Report{Tool: "local Go AST security rules v1", Files: []string{}, Findings: []Finding{}, Errors: []string{}}
	fs := token.NewFileSet()
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rep.Files = append(rep.Files, rel)
			f, e := parser.ParseFile(fs, path, nil, 0)
			if e != nil {
				rep.Errors = append(rep.Errors, e.Error())
				return nil
			}
			aliases := map[string]string{}
			for _, imp := range f.Imports {
				pkg, _ := strconv.Unquote(imp.Path.Value)
				name := filepath.Base(pkg)
				if imp.Name != nil {
					name = imp.Name.Name
				}
				aliases[name] = pkg
				if pkg == "math/rand" || pkg == "math/rand/v2" {
					rep.Findings = append(rep.Findings, Finding{"AST01", rel, fs.Position(imp.Pos()).Line, "non-cryptographic randomness imported; review use"})
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.KeyValueExpr:
					if k, ok := v.Key.(*ast.Ident); ok && k.Name == "InsecureSkipVerify" {
						if x, ok := v.Value.(*ast.Ident); ok && x.Name == "true" {
							rep.Findings = append(rep.Findings, Finding{"AST02", rel, fs.Position(v.Pos()).Line, "TLS verification disabled"})
						}
					}
				case *ast.CallExpr:
					if sel, ok := v.Fun.(*ast.SelectorExpr); ok {
						if x, ok := sel.X.(*ast.Ident); ok && aliases[x.Name] == "os" && sel.Sel.Name == "ReadFile" {
							rep.Findings = append(rep.Findings, Finding{"AST03", rel, fs.Position(v.Pos()).Line, "whole-file read without pre-read size limit; review trust and resource bounds"})
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			rep.Errors = append(rep.Errors, err.Error())
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
	if len(rep.Errors) > 0 {
		os.Exit(2)
	}
	if len(rep.Findings) > 0 {
		os.Exit(1)
	}
}
