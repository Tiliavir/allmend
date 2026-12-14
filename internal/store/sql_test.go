package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// TestSQLIsConstant keeps constSQL meaningful: no code converts a string
// to it, so only compile-time SQL text reaches query, queryRow and exec.
func TestSQLIsConstant(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "constSQL" {
					t.Errorf("%s: conversion to constSQL; SQL text must be a constant", fset.Position(c.Pos()))
				}
			}
			return true
		})
	}
}
