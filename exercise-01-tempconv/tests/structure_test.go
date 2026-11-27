// DO NOT MODIFY — grading tests for project structure (go.mod + imports).
package main

import (
	"encoding/json"
	"go/version"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const (
	minGoVersion  = "go1.25.0" // exclusive: go.mod must declare a version STRICTLY greater
	thirdPartyDep = "github.com/fatih/color"
)

// goJSON runs a `go` subcommand that prints JSON and decodes it into v.
func goJSON(t *testing.T, v any, args ...string) {
	t.Helper()
	out, err := exec.Command("go", args...).Output()
	if err != nil {
		t.Fatalf("go %s failed: %v", strings.Join(args, " "), err)
	}
	if err := json.Unmarshal(out, v); err != nil {
		t.Fatalf("cannot decode output of go %s: %v", strings.Join(args, " "), err)
	}
}

type modFile struct {
	Module  struct{ Path string }
	Go      string
	Require []struct {
		Path     string
		Indirect bool
	}
}

type pkgInfo struct {
	ImportPath string
	Imports    []string
}

func readGoMod(t *testing.T) modFile {
	var m modFile
	goJSON(t, &m, "mod", "edit", "-json") // parses ./go.mod
	return m
}

func TestGoModDeclaresMinimumGoVersion(t *testing.T) {
	m := readGoMod(t)
	if m.Go == "" {
		t.Fatal("go.mod has no `go` directive")
	}
	// version.Compare understands Go versions ("go1.25" == "go1.25.0" < "go1.25.1" < "go1.26").
	if version.Compare("go"+m.Go, minGoVersion) <= 0 {
		t.Errorf("go.mod declares go %s; must be greater than %s (e.g. `go mod edit -go=1.26.0`)",
			m.Go, strings.TrimPrefix(minGoVersion, "go"))
	}
}

func TestGoModRequiresThirdPartyDependency(t *testing.T) {
	m := readGoMod(t)
	for _, r := range m.Require {
		if r.Path == thirdPartyDep {
			if r.Indirect {
				t.Errorf("%s is marked // indirect: main.go must import it directly (run `go mod tidy`)", thirdPartyDep)
			}
			return
		}
	}
	t.Errorf("go.mod does not require %s (run `go get %s`)", thirdPartyDep, thirdPartyDep)
}

func TestMainPackageImports(t *testing.T) {
	m := readGoMod(t)
	var p pkgInfo
	goJSON(t, &p, "list", "-json", ".")

	want := []string{
		"fmt",
		"errors",
		"log/slog",
		thirdPartyDep,
		m.Module.Path + "/converter", // the student's own package
	}
	for _, imp := range want {
		if !slices.Contains(p.Imports, imp) {
			t.Errorf("main package must import %q; imports are %v", imp, p.Imports)
		}
	}
}

func TestConverterIsAPureLibrary(t *testing.T) {
	var p pkgInfo
	goJSON(t, &p, "list", "-json", "./converter")
	if p.ImportPath == "" {
		t.Fatal("package ./converter not found")
	}
	// A library must return errors, not print, log or exit.
	for _, banned := range []string{"os", "log", "log/slog", thirdPartyDep} {
		if slices.Contains(p.Imports, banned) {
			t.Errorf("converter must not import %q: a library returns errors and lets the caller print/log/exit", banned)
		}
	}
}
