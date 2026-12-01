# Exercise 01 — `tempconv`: a temperature converter CLI

## Goal

Build a small command-line program in Go that converts temperatures between
**Celsius (C)**, **Fahrenheit (F)** and **Kelvin (K)**.

The app itself is easy on purpose. What you are really practicing is how a
real Go project is put together:

| Skill | Where you practice it |
|-------|-----------------------|
| Go modules & a minimum Go version | `go.mod` |
| Standard library imports (`fmt`, `flag`, `os`, `errors`, `log/slog`, `strconv`, `strings`) | `main.go`, `converter/` |
| Writing your **own** package (exported API, docs) | `converter/` |
| Using a **third-party** package from GitHub | `github.com/fatih/color` |
| Error handling (sentinel errors, wrapping, custom error types) | `converter/` + `main.go` |
| Logging (structured logs, levels, stdout vs stderr) | `main.go` |
| Exit codes | `main.go` |

---

## 0. Toolchain: Go via `mise`

We install and select Go with **[mise](https://mise.jdx.dev)**, not with a
system package or a manual download. mise pins the Go version **per project**
in a `mise.toml` file. Anyone who clones the repo and runs `mise install` gets
the exact same Go.

```bash
# one-time: install mise (see https://mise.jdx.dev/getting-started.html), then:
mise --version
```

> Two different "Go versions". Don't mix them up:
>
> | File | Says | Used by |
> |------|------|---------|
> | `mise.toml` → `go = "1.27.4"` | which Go **binary you develop with** | mise (puts that `go` in your `PATH`) |
> | `go.mod` → `go 1.26.0` | the **minimum** Go needed to build the module | the Go toolchain itself |
>
> The mise version must be **≥** the `go.mod` version. If it isn't, Go may
> try to download a newer toolchain by itself (`GOTOOLCHAIN=auto`). The grader
> disables that with `GOTOOLCHAIN=local` and fails instead.

---

## 1. Project setup

```bash
mkdir tempconv && cd tempconv
mise use go@1.27.4      # creates mise.toml, installs Go if needed
go version              # → go version go1.27.4 ... (from mise)
which go                # → ~/.local/share/mise/installs/go/1.27.4/bin/go
go mod init github.com/<your-github-user>/tempconv
```

> `go` works without a prefix because mise's shell activation
> (`eval "$(mise activate bash)"` in your `~/.bashrc`) switches tools when you
> `cd` into the folder. Without activation, run commands as
> `mise exec -- go test ./...`. If mise says the config is untrusted, run
> `mise trust`.

Your final layout must be:

```
tempconv/
├── mise.toml               # pins the Go toolchain (commit it!)
├── go.mod
├── go.sum
├── main.go                 # package main — the CLI
└── converter/
    └── converter.go        # package converter — your custom library
```

### Requirement 1.1 — Go version

`go.mod` must declare, with the `go` directive, a version **strictly greater
than `1.25.0`**. `go 1.25.0` (or `go 1.25`) **fails**. `go 1.25.1`, `go 1.26.0`
or newer pass. This is the minimum Go version for your module, and older
toolchains refuse to build it.

```bash
go mod edit -go=1.26.0     # set the directive without hand-editing go.mod
```

It must also be **≤ the Go that mise gives you** (see section 0). Otherwise
your own toolchain can't build the project.

> Read about the `go` and `toolchain` directives:
> https://go.dev/ref/mod#go-mod-file-go

### Requirement 1.2 — Third-party dependency

Add the GitHub package **`github.com/fatih/color`** and use it in `main.go` to
print the result in color:

```bash
go get github.com/fatih/color@latest
```

After you run it, look at `go.mod` and `go.sum`. Be ready to explain what each
file is for.

> ⚠️ Heads-up: `go get` may **raise** your `go` directive by itself, for
> example `go 1.22` → `go 1.25.0`. That happens when a dependency, even an
> indirect one like `golang.org/x/sys`, needs a newer Go. Find out which
> module caused the bump (`go mod graph`, `go mod why -m <module>`). This is
> how Go tells you the *real* minimum version your project needs.
> Note: the automatic bump gives `go 1.25.0`, which is **not enough** for
> Requirement 1.1. You must raise it on purpose.

---

## 2. The custom package: `converter`

Create `converter/converter.go` with `package converter`. It must export
**exactly** this API. The tests depend on these names.

```go
// Unit is a temperature unit.
type Unit string

const (
    Celsius    Unit = "C"
    Fahrenheit Unit = "F"
    Kelvin     Unit = "K"
)

// Sentinel errors — compare them with errors.Is.
var (
    ErrUnknownUnit       = errors.New("unknown unit")
    ErrBelowAbsoluteZero = errors.New("temperature below absolute zero")
)

// ConversionError gives context about a failed conversion.
type ConversionError struct {
    Value float64 // the input value
    Unit  Unit    // the input unit
    Err   error   // the underlying cause (e.g. ErrBelowAbsoluteZero)
}

func (e *ConversionError) Error() string
func (e *ConversionError) Unwrap() error

func ParseUnit(s string) (Unit, error)
func Convert(value float64, from, to Unit) (float64, error)
```

### Behaviour

**`ParseUnit(s)`**
- Accepts `"C"`, `"F"`, `"K"` in any case, and ignores surrounding spaces
  (`" c "` → `Celsius`).
- Anything else returns an error that **wraps** `ErrUnknownUnit` and
  **includes the bad input** in the message. Example:
  `fmt.Errorf("%w: %q", ErrUnknownUnit, s)` → `unknown unit: "X"`.

**`Convert(value, from, to)`**
- Converts between any pair of units. Same unit → same value.
- If `from` or `to` is not a valid unit → error wrapping `ErrUnknownUnit`.
- If the input is below absolute zero (`< -273.15 °C`, `< -459.67 °F`,
  `< 0 K`) → return a `*ConversionError` whose `Err` is
  `ErrBelowAbsoluteZero`. That means **both** of these must work:
  ```go
  errors.Is(err, converter.ErrBelowAbsoluteZero)  // true
  var ce *converter.ConversionError
  errors.As(err, &ce)                            // true
  ```
- `ConversionError.Error()` must mention the value and the unit, e.g.
  `cannot convert -300 C: temperature below absolute zero`.
- The package must **never** call `panic`, `os.Exit`, `log.Fatal` or print
  anything. A library returns errors, and the caller decides what to do.

Formulas:

```
F = C × 9/5 + 32        C = (F − 32) × 5/9
K = C + 273.15          C = K − 273.15
```

> Tip: convert everything to Celsius first, then from Celsius to the target.
> You only need 4 formulas instead of 6.

---

## 3. The CLI: `main.go`

### Usage

```
tempconv [-from UNIT] [-to UNIT] [-v] VALUE
```

| Flag | Default | Meaning |
|------|---------|---------|
| `-from` | `C` | input unit |
| `-to` | `F` | output unit |
| `-v` | `false` | verbose: enable DEBUG logs |

Use the standard `flag` package. Flags go **before** the value. For example,
`tempconv -from K -to C 0`.

### Output (stdout)

On success, print **exactly one line** to **stdout**:

```
<value with 2 decimals> °<from> = <result with 2 decimals> °<to>
```

```bash
$ tempconv -from C -to F 100
100.00 °C = 212.00 °F
```

Print it with `github.com/fatih/color` (any color you like). The library turns
color off by itself when stdout is not a terminal or when `NO_COLOR` is set.
That's why the tests still see plain text.

### Logging (stderr)

- Use **`log/slog`** with a **`slog.NewTextHandler(os.Stderr, ...)`**.
- Default level: **INFO**. With `-v`: **DEBUG**.
- At DEBUG level, log at least one message with the parsed input. For example,
  `slog.Debug("converting", "value", v, "from", from, "to", to)`.
- Every error must be logged at **ERROR** level with an `"error"` attribute,
  for example `slog.Error("conversion failed", "error", err)`.
- **Logs never go to stdout.** stdout is for the result only, so other programs
  can pipe it (`tempconv 100 | cut -d' ' -f4`).

### Exit codes

| Code | When |
|------|------|
| `0` | success |
| `1` | conversion error (below absolute zero) |
| `2` | usage error: missing/extra args, value not a number, unknown unit, bad flag |

On a usage error, also print a short usage message to **stderr**.

Use `errors.Is` to pick the exit code. Don't compare error strings.

> Recommended pattern: keep `main()` tiny and put the logic in
> `func run(args []string, stdout, stderr io.Writer) int`, then do
> `os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))`. Code that calls
> `os.Exit` deep inside is hard to test, and it skips `defer`s.
>
> Inside `run`, don't use the global `flag.Parse()` / `flag.Args()`. Those
> read `os.Args` behind your back (`flag.Parse()` is just
> `flag.CommandLine.Parse(os.Args[1:])`). Create your own `FlagSet` and parse
> the `args` you were given:
>
> ```go
> func run(args []string, stdout, stderr io.Writer) int {
>     fs := flag.NewFlagSet("tempconv", flag.ContinueOnError)
>     fs.SetOutput(stderr)
>     from := fs.String("from", "C", "input unit")
>     // ... define -to and -v the same way
>
>     if err := fs.Parse(args); err != nil { // args = os.Args[1:] in production
>         return 2
>     }
>     rest := fs.Args() // what's left after the flags: the VALUE
>     // ... validate rest, convert, print to stdout, return the exit code
> }
>
> func main() {
>     os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
> }
> ```
>
> Why a fresh `FlagSet` instead of the global one?
>
> - **Testable:** a test can call `run([]string{"-from", "K", "0"}, &out, &errOut)`
>   and check the output and exit code. No need to build the binary or touch `os.Args`.
> - **Safe to call more than once:** defining `-from` twice on the global
>   `FlagSet` panics (`flag redefined: from`). A new `FlagSet` per call doesn't.
> - **You handle the errors:** the global `FlagSet` uses `flag.ExitOnError`, so
>   a bad flag calls `os.Exit(2)` from inside `flag`. With `ContinueOnError` you
>   get an `error` back and choose the exit code yourself.
> - **Output goes where you say:** `fs.SetOutput(stderr)` sends `flag`'s usage
>   and error messages to the writer you were given, not always to `os.Stderr`.

### Examples

```bash
$ tempconv 100                        # C → F by default
100.00 °C = 212.00 °F
$ tempconv -from F -to K 32
32.00 °F = 273.15 °K
$ tempconv -from C -to K -- -300 ; echo "exit=$?"
time=... level=ERROR msg="conversion failed" error="cannot convert -300 C: temperature below absolute zero"
exit=1
$ tempconv -from X 10 ; echo "exit=$?"
time=... level=ERROR msg="invalid unit" error="unknown unit: \"X\""
usage: tempconv [-from UNIT] [-to UNIT] [-v] VALUE
exit=2
$ tempconv -v 0
time=... level=DEBUG msg=converting value=0 from=C to=F
0.00 °C = 32.00 °F
```

> Note: in `tempconv -300`, the `flag` package reads `-300` as an (undefined)
> flag. `--` means "end of flags", so `tempconv -- -300` works. The tests
> always pass `--` before negative values. Try both forms and compare the
> results.

---

## 4. Validating your work

You get a `tests/` folder. **Don't modify the test files.** Copy them into your
project:

```bash
cp  tests/main_test.go tests/structure_test.go  /path/to/tempconv/
cp  tests/converter/converter_test.go           /path/to/tempconv/converter/
```

Then run the grader from the `tempconv` directory:

```bash
/path/to/grade.sh            # or: bash grade.sh /path/to/tempconv
```

The grader first loads Go from your project's `mise.toml`
(`mise install` + `eval "$(mise env -s bash)"`, with `GOTOOLCHAIN=local`).
**No `mise.toml` means the grade fails.** Then it runs these checks:

1. `gofmt -l .` — the code must be formatted (`gofmt -w .` fixes it).
2. `go mod tidy -diff` — `go.mod`/`go.sum` must be tidy (`go mod tidy` fixes it).
3. `go vet ./...` — no suspicious constructs.
4. `go test ./... -v` — all tests must pass:
   - `converter/converter_test.go` — unit tests for your library.
   - `structure_test.go` — checks `go.mod` (Go version, dependency) and the
     imports in `main.go`.
   - `main_test.go` — builds your binary and runs it like a user would. It
     checks stdout, stderr, logs and exit codes.

You can also run a single test while you work:

```bash
go test ./converter -run TestParseUnit -v
```

---

## 5. Bonus (optional, not graded)

- Add your own table-driven tests for any extra cases you think of.
- Run `go test ./converter -cover` and get to 100% coverage.
- Add a `-json` flag that switches to `slog.NewJSONHandler`.
- Accept several values: `tempconv -to K 0 100 -40`.

## Deliverable

A Git repo with the layout above, **including `mise.toml`**. `grade.sh`
must pass with **0 failures**.
