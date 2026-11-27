// DO NOT MODIFY — end-to-end tests: builds the binary and runs it like a user.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binPath string

// TestMain builds the CLI once into a temp dir before running the tests.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tempconv-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "mkdir temp:", err)
		os.Exit(1)
	}
	binPath = filepath.Join(dir, "tempconv")
	build := exec.Command("go", "build", "-o", binPath, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "go build failed:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	stdout, stderr string
	code           int
}

func runCLI(t *testing.T, args ...string) result {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("could not run binary: %v", err)
		}
		code = ee.ExitCode()
	}
	return result{out.String(), errb.String(), code}
}

func TestCLISuccess(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"100"}, "100.00 °C = 212.00 °F"}, // defaults: -from C -to F
		{[]string{"-from", "C", "-to", "F", "0"}, "0.00 °C = 32.00 °F"},
		{[]string{"-from", "F", "-to", "C", "212"}, "212.00 °F = 100.00 °C"},
		{[]string{"-from", "F", "-to", "K", "32"}, "32.00 °F = 273.15 °K"},
		{[]string{"-from", "k", "-to", "c", "0"}, "0.00 °K = -273.15 °C"}, // case-insensitive
		{[]string{"-from", "C", "-to", "F", "--", "-40"}, "-40.00 °C = -40.00 °F"},
		{[]string{"-to", "C", "98.6"}, "98.60 °C = 98.60 °C"}, // -from default C
	}
	for _, tc := range tests {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			r := runCLI(t, tc.args...)
			if r.code != 0 {
				t.Fatalf("exit code = %d, want 0\nstderr: %s", r.code, r.stderr)
			}
			if got := strings.TrimRight(r.stdout, "\n"); got != tc.want {
				t.Errorf("stdout = %q, want %q", got, tc.want)
			}
			if strings.Contains(r.stdout, "level=") {
				t.Errorf("logs must go to stderr, not stdout; stdout = %q", r.stdout)
			}
			if strings.Contains(r.stderr, "level=DEBUG") {
				t.Errorf("DEBUG logs must be hidden without -v; stderr = %q", r.stderr)
			}
		})
	}
}

func TestCLIVerboseEnablesDebugLogs(t *testing.T) {
	r := runCLI(t, "-v", "0")
	if r.code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stderr, "level=DEBUG") {
		t.Errorf("with -v, stderr must contain slog DEBUG lines (level=DEBUG); stderr = %q", r.stderr)
	}
	if strings.TrimRight(r.stdout, "\n") != "0.00 °C = 32.00 °F" {
		t.Errorf("with -v, stdout must still be only the result; stdout = %q", r.stdout)
	}
}

func TestCLIConversionErrorExitsWith1(t *testing.T) {
	r := runCLI(t, "-from", "C", "-to", "K", "--", "-300")
	if r.code != 1 {
		t.Errorf("below absolute zero: exit code = %d, want 1", r.code)
	}
	if r.stdout != "" {
		t.Errorf("on error stdout must be empty; got %q", r.stdout)
	}
	if !strings.Contains(r.stderr, "level=ERROR") {
		t.Errorf("error must be logged with slog at ERROR level; stderr = %q", r.stderr)
	}
	if !strings.Contains(r.stderr, "error=") || !strings.Contains(r.stderr, "absolute zero") {
		t.Errorf(`error log must have an "error" attribute with the cause; stderr = %q`, r.stderr)
	}
}

func TestCLIUsageErrorsExitWith2(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no value", nil},
		{"two values", []string{"1", "2"}},
		{"not a number", []string{"abc"}},
		{"unknown from unit", []string{"-from", "X", "10"}},
		{"unknown to unit", []string{"-to", "rankine", "10"}},
		{"undefined flag", []string{"-nope", "10"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := runCLI(t, tc.args...)
			if r.code != 2 {
				t.Errorf("exit code = %d, want 2\nstderr: %s", r.code, r.stderr)
			}
			if r.stdout != "" {
				t.Errorf("on error stdout must be empty; got %q", r.stdout)
			}
			if !strings.Contains(strings.ToLower(r.stderr), "usage") {
				t.Errorf("usage errors must print a usage message to stderr; stderr = %q", r.stderr)
			}
		})
	}
}

func TestCLIInvalidInputIsLogged(t *testing.T) {
	for _, args := range [][]string{{"abc"}, {"-from", "X", "10"}} {
		r := runCLI(t, args...)
		if !strings.Contains(r.stderr, "level=ERROR") {
			t.Errorf("args %v: invalid input must be logged at ERROR level; stderr = %q", args, r.stderr)
		}
	}
}
