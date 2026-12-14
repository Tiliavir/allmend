package archtest

import (
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tiliavir/allmend/internal/account"
)

// TestServicesOnly: the web layer uses a module through its service's
// methods only, never through the service's dependencies (Repo, Accounts,
// Market …; ADR services-only). Type-checked, so any field of any module's
// Service counts, whatever its name.
func TestServicesOnly(t *testing.T) {
	t.Parallel()
	const pkg = mod + "internal/webui"
	fset, files, info := typeCheck(t, pkg)
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			s := info.Selections[sel]
			if s == nil || s.Kind() != types.FieldVal {
				return true
			}
			if svc := moduleService(s.Recv()); svc != "" {
				t.Errorf("%s: webui reads %s.%s; call a method of the service instead",
					fset.Position(sel.Sel.Pos()), svc, sel.Sel.Name)
			}
			return true
		})
	}
}

// moduleService names the Service type of an Allmend package t is (or
// points to), e.g. "ausgaben.Service"; "" for anything else.
func moduleService(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Name() != "Service" || n.Obj().Pkg() == nil {
		return ""
	}
	p := n.Obj().Pkg()
	if !strings.HasPrefix(p.Path(), mod+"internal/") {
		return ""
	}
	return p.Name() + ".Service"
}

// typeCheck parses and type-checks the non-test files of package path,
// importing its dependencies from the export data of the build cache.
func typeCheck(t *testing.T, path string) (*token.FileSet, []*ast.File, *types.Info) {
	t.Helper()
	exports, dir := exportData(t, path)
	fset := token.NewFileSet()
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	lookup := func(p string) (io.ReadCloser, error) {
		file, ok := exports[p]
		if !ok {
			return nil, os.ErrNotExist
		}
		return os.Open(file)
	}
	info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}, Defs: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "gc", lookup)}
	if _, err := conf.Check(path, fset, files, info); err != nil {
		t.Fatalf("type-check %s: %v", path, err)
	}
	return fset, files, info
}

// exportData maps every dependency of path to its export data file and
// returns path's directory (go list -export compiles what is missing).
func exportData(t *testing.T, path string) (map[string]string, string) {
	t.Helper()
	out, err := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Export,Dir", path).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	exports := map[string]string{}
	dir := ""
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for dec.More() {
		var p struct{ ImportPath, Export, Dir string }
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		if p.ImportPath == path {
			dir = p.Dir
		}
	}
	return exports, dir
}

// ownedModules keep data that belongs to people. Every method of their
// Service that takes a context takes the acting account right after it, so
// the module decides what that account may see (ADR services-only).
var ownedModules = []string{"velo", "finanzen", "commute", "places", "ausgaben", "schiffe", "pages"}

// serviceType is the package-level type Service defined in info, or nil.
func serviceType(info *types.Info) *types.Named {
	for _, obj := range info.Defs {
		if tn, ok := obj.(*types.TypeName); ok && tn.Name() == "Service" && tn.Parent() == tn.Pkg().Scope() {
			svc, _ := tn.Type().(*types.Named)
			return svc
		}
	}
	return nil
}

// takesContext: fn is exported and its first parameter is a context.Context.
func takesContext(fn *types.Func) bool {
	sig := fn.Type().(*types.Signature)
	return fn.Exported() && sig.Params().Len() > 0 && types.TypeString(sig.Params().At(0).Type(), nil) == "context.Context"
}

// actsAs: fn's second parameter is the acting account.Account.
func actsAs(fn *types.Func) bool {
	sig := fn.Type().(*types.Signature)
	return sig.Params().Len() >= 2 && types.TypeString(sig.Params().At(1).Type(), nil) == mod+"internal/account.Account"
}

// TestServicesTakeTheActingAccount checks ownedModules.
func TestServicesTakeTheActingAccount(t *testing.T) {
	t.Parallel()
	if len(ownedModules) != len(account.Modules) {
		t.Errorf("ownedModules lists %d packages for %d modules: add the new module's package", len(ownedModules), len(account.Modules))
	}
	for _, m := range ownedModules {
		_, _, info := typeCheck(t, mod+"internal/"+m)
		svc := serviceType(info)
		if svc == nil {
			t.Errorf("%s: no Service", m)
			continue
		}
		for i := range svc.NumMethods() {
			if fn := svc.Method(i); takesContext(fn) && !actsAs(fn) {
				t.Errorf("%s.Service.%s: second parameter must be the acting account.Account", m, fn.Name())
			}
		}
	}
}
