#!/usr/bin/env bash
# grade.sh — validate a student's tempconv project.
#
# Usage: ./grade.sh [PROJECT_DIR]      (default: current directory)
#
# It copies the *official* test files over the student's copies (so edited tests
# don't count), then runs gofmt, go vet and go test.
set -uo pipefail   # no -e: we want to run every check and report all failures

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT="$(cd "${1:-.}" && pwd)"
TESTS="$HERE/tests"

red()   { printf '\e[31m%s\e[0m\n' "$*"; }
green() { printf '\e[32m%s\e[0m\n' "$*"; }
bold()  { printf '\e[1m%s\e[0m\n' "$*"; }

fail=0
check() {   # check "description" command...
  local desc="$1"; shift
  bold "==> $desc"
  if "$@"; then green "PASS: $desc"; else red "FAIL: $desc"; fail=$((fail + 1)); fi
  echo
}

command -v mise >/dev/null         || { red "mise not found in PATH (https://mise.jdx.dev)"; exit 1; }
[[ -f "$PROJECT/mise.toml" ]]     || { red "no mise.toml in $PROJECT (run: mise use go@<version>)"; exit 1; }
[[ -f "$PROJECT/go.mod" ]]        || { red "no go.mod in $PROJECT"; exit 1; }
[[ -d "$PROJECT/converter" ]]     || { red "no converter/ package in $PROJECT"; exit 1; }

cd "$PROJECT" || exit 1

# Load the Go toolchain pinned in the project's mise.toml into this shell.
# `mise env -s bash` prints `export PATH=...` lines; eval applies them, so every
# `go` below (and the `go` that the tests spawn) is the mise-pinned one.
mise trust --quiet mise.toml 2>/dev/null
mise install --quiet || { red "mise install failed"; exit 1; }
eval "$(mise env -s bash)"
# GOTOOLCHAIN=local: never auto-download another Go. If mise.toml pins a Go older
# than go.mod's `go` directive, the build fails loudly instead of silently switching.
export GOTOOLCHAIN=local

[[ "$(command -v go)" == "$(mise where go)"/* ]] || { red "go is not provided by mise: $(command -v go)"; exit 1; }

bold "Grading $PROJECT with $(go version) (mise: go@$(mise current go))"
cp "$TESTS/main_test.go" "$TESTS/structure_test.go" "$PROJECT/"
cp "$TESTS/converter/converter_test.go"             "$PROJECT/converter/"

gofmt_clean() {
  local files; files="$(gofmt -l .)"
  [[ -z "$files" ]] || { echo "Not gofmt-formatted (fix: gofmt -w .):"; echo "$files"; return 1; }
}

check "gofmt"        gofmt_clean
# `go mod tidy -diff` (Go 1.23+) prints what tidy WOULD change and exits 1, without touching files.
check "go mod tidy" go mod tidy -diff
check "go vet"       go vet ./...
check "go test"      go test -count=1 -v ./...

if (( fail == 0 )); then
  green "ALL CHECKS PASSED"
else
  red "$fail check(s) failed"
fi
exit "$fail"
