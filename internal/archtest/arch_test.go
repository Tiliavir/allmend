// Package archtest enforces the layer rules of Allmend.
package archtest

import (
	"go/build"
	"strings"
	"testing"
)

const mod = "github.com/tiliavir/allmend/"

// forbidden lists, per package, imports it must not have. Allmend packages
// are checked transitively, other packages (stdlib, modules) directly.
var forbidden = map[string][]string{
	"internal/account":    {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/links":      {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/pages":      {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/markdown":   {"internal/"},
	"internal/commute":    {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/velo":       {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/schiffe":    {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/ausgaben":   {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/places":     {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/offline":    {"internal/store", "internal/webui", "database/sql", "net/http"},
	"internal/finanzen":   {"internal/store", "internal/webui", "internal/quotes", "database/sql", "net/http"},
	"internal/quotes":     {"internal/store", "internal/webui", "database/sql"},
	"internal/session":    {"internal/store", "internal/webui", "database/sql"},
	"internal/webui":      {"internal/store", "internal/db", "internal/migrations", "database/sql", "modernc.org/sqlite"},
	"internal/store":      {"internal/webui", "net/http"},
	"internal/db":         {"modernc.org/sqlite", "internal/webui", "internal/store"},
	"internal/migrations": {"internal/store", "internal/webui"},
	"internal/env":        {"internal/"},
	"internal/demo":       {"internal/store", "internal/db", "internal/webui", "database/sql"},
}

func TestLayers(t *testing.T) {
	t.Parallel()
	for pkg, deny := range forbidden {
		deps := map[string]bool{}
		collect(t, mod+pkg, deps)
		p, err := build.Import(mod+pkg, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range deny {
			if strings.HasPrefix(f, "internal/") {
				checkNoDep(t, pkg, f, deps)
			} else {
				checkNoImport(t, pkg, f, p.Imports)
			}
		}
	}
}

// within reports whether package path d is p or below it.
func within(d, p string) bool {
	return d == p || strings.HasPrefix(d, strings.TrimSuffix(p, "/")+"/")
}

// checkNoImport: pkg imports nothing of the external package f directly.
func checkNoImport(t *testing.T, pkg, f string, imports []string) {
	t.Helper()
	for _, d := range imports {
		if within(d, f) {
			t.Errorf("%s must not import %s", pkg, f)
		}
	}
}

// checkNoDep: nothing of internal package f is among pkg's dependencies.
func checkNoDep(t *testing.T, pkg, f string, deps map[string]bool) {
	t.Helper()
	for d := range deps {
		if within(d, mod+f) {
			t.Errorf("%s must not import %s (via %s)", pkg, f, d)
		}
	}
}

func collect(t *testing.T, path string, seen map[string]bool) {
	t.Helper()
	p, err := build.Import(path, "", 0)
	if err != nil {
		t.Fatalf("import %s: %v", path, err)
	}
	for _, imp := range p.Imports {
		if seen[imp] {
			continue
		}
		seen[imp] = true
		if strings.HasPrefix(imp, mod) {
			collect(t, imp, seen)
		}
	}
}
