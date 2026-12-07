# Go tutorial — exercises

| # | Exercise | Topics |
|---|----------|--------|
| 01 | [tempconv](exercise-01-tempconv/README.md) | modules, `go` version, mise, custom & third-party packages, errors, `log/slog`, exit codes |
| 02 | [riskscore](exercise-02-riskscore/README.md) | `net/http`, goroutines, `sync.WaitGroup`, channels, `context`, MongoDB driver v2, replica set, Docker Compose, `-race`, writing your own tests (mutation-checked) |

Each exercise has a `README.md` with the instructions and a way to check your
work:

- **01**: a `tests/` folder and a `grade.sh` script:
  `./exercise-01-tempconv/grade.sh /path/to/your/project`
- **02**: you write your own tests, and the `riskcheck` binary checks both your
  program and your tests (see [§9](exercise-02-riskscore/README.md#9-check-your-work-with-riskcheck)).
