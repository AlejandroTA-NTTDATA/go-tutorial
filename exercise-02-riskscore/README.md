# Exercise 02 — `riskscore`: a concurrent request-risk API backed by MongoDB

## Goal

Build an HTTP API in Go that receives money operations (**withdrawals** and
**ingresses**) and returns a **security score** for each request: how normal
does this request look for this user? Requests that look too risky are
**refused** with `403 Forbidden`.

To decide, the service compares the request with the user's usual behaviour,
which is stored in **MongoDB**: the IPs they normally use and their average
amounts. Every request is also logged, so the profile keeps learning.

You also **write your own tests**. There's no test suite to copy this time. To
find out whether your program *and* your tests are right, you run the
**`riskcheck`** tool (section 9).

What you are really practicing:

| Skill | Where you practice it |
|-------|-----------------------|
| `net/http` server, method + path routing (Go 1.22+ `ServeMux`) | `main.go`, `internal/api/` |
| JSON encoding/decoding, input validation, HTTP status codes | `internal/api/` |
| **Goroutines**, `sync.WaitGroup`, channels, `context` timeouts | `internal/api/` |
| Waiting for one goroutine before another one starts | `internal/api/` |
| MongoDB Go driver v2: connect, read, write, upsert, indexes | `internal/store/` |
| A MongoDB **replica set** with Docker Compose | `docker-compose.yml` |
| `internal/` packages and pure, unit-testable business logic | `internal/scoring/` |
| **Writing your own tests**: table-driven, black-box, fakes, `httptest` | `*_test.go` |
| Data races, and how `-race` finds them | everywhere |
| Graceful shutdown with signals | `main.go` |

Prerequisite: exercise 01 (mise, modules, `log/slog`, errors).

---

## 0. Toolchain

You work in **WSL2 (Ubuntu)**. Everything below runs in the Ubuntu shell, not
in PowerShell.

Same as exercise 01: Go comes from **mise** (`mise.toml` is committed), and
`go.mod` must declare a version **> 1.25.0**. On top of that you need:

**A C compiler.** The race detector (`-race`) is written in C
(ThreadSanitizer), so it needs cgo, so it needs `gcc`. Fresh Ubuntu images
don't include it:

```bash
sudo apt update && sudo apt install -y build-essential   # gcc, make, libc headers
gcc --version
```

**Docker with Compose v2.** Pick one:

| Option | Setup |
|--------|-------|
| Docker Desktop (Windows) | Settings → Resources → **WSL integration** → enable your Ubuntu distro |
| Docker Engine inside WSL | [install docker-ce for Ubuntu](https://docs.docker.com/engine/install/ubuntu/), then `sudo usermod -aG docker $USER` and open a new shell |

```bash
docker compose version     # → Docker Compose version v2.x or newer
docker run --rm hello-world
```

**Your project lives in the WSL filesystem.** Create it under `~`, not under
`/mnt/c/...`. `/mnt/c` is the Windows drive seen through a bridge: every file
access is slow (builds can be 10× slower), and Linux file permissions are only
emulated. Also clone with the Linux `git`, so you don't get Windows line endings
(`\r\n`) in your shell and JS scripts.

---

## 1. Project layout

```bash
mkdir riskscore && cd riskscore
mise use go@1.27.4
go mod init github.com/<your-github-user>/riskscore
go get go.mongodb.org/mongo-driver/v2/mongo

# the scoring contract (§3) and the seed data (§2.4), from your clone of this repo
cp -r /path/to/go-tutorial/exercise-02-riskscore/starter/. .
mkdir -p mongo/seed && cp /path/to/go-tutorial/exercise-02-riskscore/data/*.json mongo/seed/
```

> `cp -r starter/. .` copies the *contents* of `starter/` (the trailing `/.`
> means "what's inside") into the current folder, so you get
> `internal/scoring/scoring.go` rather than `starter/internal/...`.

> ⚠️ Use the driver's **v2** module (`go.mongodb.org/mongo-driver/v2/...`).
> Most blog posts still show v1 (`go.mongodb.org/mongo-driver/mongo`), and the
> APIs differ. For example, in v2 `mongo.Connect(opts)` takes **no** context.

Your final layout must be:

```
riskscore/
├── mise.toml
├── go.mod
├── go.sum
├── docker-compose.yml          # 3-node MongoDB replica set
├── mongo/                      # init scripts + the seed files copied from data/ (§2.4)
├── main.go                     # package main: config, wiring, server, shutdown
└── internal/
    ├── scoring/
    │   ├── scoring.go          # package scoring: PURE logic, no I/O (from the starter)
    │   └── scoring_test.go     # package scoring_test: YOUR tests (§7.1)
    ├── store/
    │   └── store.go            # package store: everything that talks to MongoDB
    └── api/
        ├── api.go              # package api: HTTP handlers + goroutine orchestration
        └── api_test.go         # YOUR tests, with a fake store (§7.2)
```

> **Why `internal/`?** Go forbids importing a package under `internal/` from
> outside the module root that contains it. It's how you say "this is not a
> public library". Other modules cannot depend on it, so you can change it
> freely.
>
> **Why split `scoring` from `store`?** The scoring rules are the most
> important logic, and they don't need a database to run. If `scoring` only
> takes plain values and returns plain values, you can unit-test every rule in
> microseconds with no Docker at all.

---

## 2. MongoDB: a 3-node replica set with Docker Compose

### Requirement 2.1 — Replica set

`docker-compose.yml` must start a MongoDB **replica set** named **`rs0`** with
**3 members** (`mongo1`, `mongo2`, `mongo3`), using the official `mongo:8.0`
image. After `docker compose up -d --wait`, the replica set must have one
`PRIMARY` and two `SECONDARY` members.

> **Why 3 and not 2?** A replica set elects a primary by **majority vote**.
> With 2 members, if one dies, the survivor has 1 vote out of 2, which is not a
> majority. So it steps down and you can't write at all. That makes 2 nodes
> *less* available than 1. With 3, you survive the loss of any one node.

**It must work from nothing.** On a fresh clone, with no volumes yet, a single
`docker compose up -d --wait` must give you a ready replica set with the seed
data loaded (§2.4). No manual `mongosh` step. If you ran `rs.initiate()` by
hand once, your machine works, but nobody else's will. `riskcheck` tests this
by starting a copy of your stack with empty volumes.

**Data must persist.** Each node stores `/data/db` in its **own named
volume**:

| Mount on `/data/db` | After `docker compose down` + `up` |
|---|---|
| nothing | data lost: it lived in the container's writable layer, and `down` removes containers |
| anonymous volume (`- /data/db`) | data "lost": the new container gets a *new* anonymous volume |
| **named volume** (`- mongo1-data:/data/db` + top-level `volumes:`) | ✅ data kept; only `docker compose down -v` deletes it |

```bash
docker volume ls                      # → riskscore_mongo1-data, ...
docker volume inspect riskscore_mongo1-data --format '{{.Mountpoint}}'
```

> Don't set `container_name:` or a fixed volume `name:`. Compose already
> names everything `<project>_<name>`, and fixed names prevent two copies of the
> stack from coexisting (which is exactly what `riskcheck` does).

Things you'll have to figure out (hints, not the solution):

- Each `mongod` must start with `--replSet rs0 --bind_ip_all`.
- The replica set must be **initiated once** with `rs.initiate({...})`, listing
  the 3 members. It must be **idempotent**: a second `docker compose up` on
  existing volumes (already initiated) must not fail.
- `docker compose up --wait` only waits for services that have a
  `healthcheck`. Give `mongo1` a healthcheck that passes **only when a primary
  is elected** (look at `db.hello().primary`). Careful: after a failover the
  primary may be `mongo2` or `mongo3`, and the healthcheck should still pass.
- ⚠️ `--wait` **fails if any container exits, even with exit code 0.** A
  one-shot "init" service (run a script, then exit) therefore always breaks
  `docker compose up --wait`. A common way out: do the one-time work *inside*
  `mongo1`'s healthcheck script, which runs every few seconds anyway, so it
  has to be idempotent.

> ⚠️ **The classic replica-set-in-Docker trap.** When the driver connects, the
> replica set tells it the members' addresses *as written in `rs.initiate`*,
> for example `mongo1:27017`. Your Go program on the host can't resolve
> `mongo1`, so it hangs and then fails with a server selection timeout. Even if
> your URI says `localhost`, the driver switches to these addresses.
>
> The fix we use: make each node listen on a **different port** (`mongod
> --port 27017/27018/27019`), publish the same port on the host, use
> `mongo1:27017`, `mongo2:27018`, `mongo3:27019` in `rs.initiate`, and add one
> line to the host's `/etc/hosts`:
>
> ```bash
> echo '127.0.0.1  mongo1 mongo2 mongo3' | sudo tee -a /etc/hosts
> ```
>
> Now `mongo2:27018` means the same thing inside the Docker network and on the
> host. Explain in your own README why this works.

**Make it survive WSL restarts.** By default, WSL **rewrites `/etc/hosts`**
every time it starts (it copies entries from the Windows hosts file), so your
line disappears after a reboot or `wsl --shutdown`. Turn that off in
`/etc/wsl.conf`:

```bash
sudo nano /etc/wsl.conf        # add these two lines (keep any existing sections)
```

```ini
[network]
generateHosts = false
```

> If `/etc/wsl.conf` already has a `[network]` section, add the line under it.
> Don't create a second `[network]` header.

Then restart WSL **from PowerShell** (it stops every WSL distro), reopen Ubuntu
and check:

```powershell
wsl --shutdown
```

```bash
getent hosts mongo1     # → 127.0.0.1  mongo1 mongo2 mongo3
```

> `getent hosts` asks the system resolver exactly like Go does, through
> `/etc/nsswitch.conf` → `/etc/hosts` → DNS. `ping` would work too, but
> `getent` doesn't send any packets.

### Requirement 2.2 — Databases and collections

Database **`riskdb`** (configurable, see §6) with **two collections**.

> MongoDB creates databases and collections **lazily**, on the first insert or
> index. There's no `CREATE TABLE`. On a fresh replica set, `show dbs` doesn't
> list `riskdb` until something writes to it. Your app must work on an empty
> database: a missing collection behaves like an empty one (`FindOne` →
> `ErrNoDocuments`, `CountDocuments` → 0).

**`user_profiles`**: one document per user, the user's "normal" behaviour.

```json
{
  "user_id": "u-alice",
  "common_ips": ["10.0.0.1", "10.0.0.2"],
  "average_money_withdrawal_amount": 100.0,
  "average_money_ingress_amount": 1000.0,
  "withdrawal_count": 10,
  "ingress_count": 5
}
```

> `*_count` fields are needed to update an average without keeping every past
> amount: `new_avg = (avg × count + amount) / (count + 1)`.

**`requests`**: an append-only audit log, one document per scored request
(**including refused ones**).

```json
{
  "user_id": "u-alice",
  "operation": "withdraw",
  "amount": 500.0,
  "ip": "203.0.113.9",
  "score": 30,
  "risk": "high",
  "reasons": ["unknown_ip", "amount_far_above_average"],
  "created_at": ISODate("2026-12-07T10:00:00Z")
}
```

### Requirement 2.3 — Indexes (created by the Go app at startup)

| Collection | Index | Why |
|------------|-------|-----|
| `user_profiles` | `{user_id: 1}` **unique** | fast lookups; and two concurrent upserts for a new user can't create two profiles |
| `requests` | `{user_id: 1, created_at: -1}` | the velocity query ("requests in the last 60 s") must not scan the whole log |

Creating an index that already exists is a no-op, so doing it on every start is
safe.

### Requirement 2.4 — Seed data

The data is provided in [`data/`](data/). Loading it is your job:

| File | Contents | Required? |
|------|----------|-----------|
| `data/user_profiles.json` | the 2 seed profiles below | **yes**, into `riskdb.user_profiles` |
| `data/requests.json` | 2017 historical requests (Jan–Nov 2026) from 62 users | optional, into `riskdb.requests` (used in §8) |

| user_id | common_ips | avg withdrawal | avg ingress | withdrawal_count | ingress_count |
|---------|------------|---------------:|------------:|-----------------:|--------------:|
| `u-alice` | `10.0.0.1`, `10.0.0.2` | 100 | 1000 | 10 | 5 |
| `u-bob` | `192.168.1.10` | 50 | 2000 | 3 | 0 |

You copied them into `mongo/seed/` in §1. Import them
**automatically** when the stack starts (§2.1). The `mongo:8.0` image ships
`mongoimport`.

**The file format.** Each file has one JSON document per line (that's
`mongoimport`'s default input, so no `--jsonArray`), written in MongoDB
**Extended JSON**:

```json
{"_id": {"$oid": "675400000000000000000001"}, "user_id": "u-alice", ..., "withdrawal_count": {"$numberLong": "10"}}
```

Plain JSON has a single number type, but BSON has several: `int32`, `int64`
(`long`), `double`, `decimal128`. A plain `10` would be imported as an
`int32`, while `{"$numberLong": "10"}` says exactly what you mean. Same for
`{"$oid": ...}` (an ObjectId, not a string) and `{"$date": ...}` (a BSON date,
not a string). `riskcheck` checks the **types** too, so import the files
as-is:

```js
// in mongosh: what did you actually store?
db.user_profiles.aggregate([{$project: {user_id: 1, t: {$type: "$withdrawal_count"}}}])   // → "long"
```

**Choosing the import mode** is a real design decision. The import runs again
on every start of a fresh container, so it meets data that's already there:

| `mongoimport` mode | On the 2nd `docker compose up` |
|---|---|
| `--mode=insert` | existing `_id`s → duplicate-key errors, which `mongoimport` skips (exit 0); learned data kept |
| `--mode=upsert` | existing documents are **replaced** by the seed: everything the service learned is reset |
| `--mode=merge` | seed fields overwrite learned ones, other fields kept |

Pick one, make sure a second `up` on existing volumes neither fails nor
duplicates documents, and **justify your choice in your README**. (Why do the
files contain fixed `_id` values? What would `--mode=insert` do without them?)

---

## 3. The scoring package: `internal/scoring`

Pure Go: **no** MongoDB, **no** HTTP, **no** logging, **no** goroutines.

You get this package's API as a **starter file**:
[`starter/internal/scoring/scoring.go`](starter/internal/scoring/scoring.go)
(copied in §1). It declares the types and a `Score` that panics with `TODO`.
**Implement `Score`, and don't rename or remove anything.** `riskcheck`, your
API and MongoDB all depend on these exact names and `bson` tags. You may add
unexported helpers and more files to the package.

> Go has no separate "interface files" like C headers or Java interfaces: a
> package's contract is simply its exported (capitalised) declarations. So the
> contract comes as a normal `.go` file with the bodies left to write.
>
> Why give you the types instead of asking you to type them? They're the
> agreement between the parts, not the lesson. And a typo in a `bson` tag
> **compiles fine**: the field then silently decodes as zero, and your
> program behaves as if every user had no history.
>
> In contrast, you'll design the `Store` interface in `internal/api`
> yourself (§7.2).

For reference, the API is:

```go
package scoring

type Operation string

const (
    Withdraw Operation = "withdraw"
    Ingress  Operation = "ingress"
)

type Risk string

const (
    Low    Risk = "low"
    Medium Risk = "medium"
    High   Risk = "high"
)

// Profile is a user's usual behaviour (mirrors a user_profiles document).
type Profile struct {
    UserID                  string   `bson:"user_id"`
    CommonIPs               []string `bson:"common_ips"`
    AverageWithdrawalAmount float64  `bson:"average_money_withdrawal_amount"`
    AverageIngressAmount    float64  `bson:"average_money_ingress_amount"`
    WithdrawalCount         int64    `bson:"withdrawal_count"`
    IngressCount            int64    `bson:"ingress_count"`
}

// Input is everything the scorer needs. The caller gathers it.
type Input struct {
    Operation      Operation
    Amount         float64
    IP             string
    Profile        *Profile // nil = user has no profile yet
    RecentRequests int64    // this user's requests in the last 60 s (excluding this one)
}

type Result struct {
    Score   int      // 0..100, 100 = looks completely normal
    Risk    Risk
    Reasons []string // empty (not nil) when nothing was suspicious
}

func Score(in Input) Result
```

> Struct tags (`bson:"..."`) on a type in a "pure" package are fine. They're
> just metadata, and `scoring` still doesn't import the driver.

### Rules

Start at **100** and subtract a penalty for each rule that applies:

| # | Rule | Penalty | Reason string |
|---|------|--------:|---------------|
| 1 | `Profile == nil` (unknown user). **Skip rules 2 and 3.** There is no baseline to compare against. | 30 | `unknown_user` |
| 2 | `IP` is not in `Profile.CommonIPs` | 30 | `unknown_ip` |
| 3a | Count for this operation > 0 **and** `Amount > 3 × average` | 40 | `amount_far_above_average` |
| 3b | otherwise, count > 0 **and** `Amount > 1.5 × average` | 20 | `amount_above_average` |
| 4 | `RecentRequests > 5` | 20 | `high_velocity` |

- Use the withdrawal average and count for `Withdraw` and the ingress average
  and count for `Ingress`. If that count is `0`, skip rule 3. An average of 0
  means "no data", not "everything is suspicious".
- Comparisons are **strict** (`>`). Exactly 1.5 × the average is not
  suspicious.
- Clamp the score to `[0, 100]`.
- Risk: `score >= 70` → `low`, `40..69` → `medium`, `< 40` → `high`.
- Reasons appear in the **table order** above.

### Worked examples (with the seed data)

| Request | Score | Risk | Reasons |
|---------|------:|------|---------|
| alice withdraw 80 from `10.0.0.1` | 100 | low | — |
| alice withdraw 150 from `10.0.0.1` | 100 | low | — (not *strictly* above 150) |
| alice withdraw 200 from `10.0.0.1` | 80 | low | `amount_above_average` |
| alice withdraw 500 from `10.0.0.1` | 60 | medium | `amount_far_above_average` |
| alice withdraw 500 from `203.0.113.9` | 30 | **high** | `unknown_ip`, `amount_far_above_average` |
| bob ingress 99999 from `192.168.1.10` | 100 | low | — (`ingress_count` is 0) |
| `u-zed` (no profile) withdraw 10 from anywhere | 70 | low | `unknown_user` |

These examples are a starting point for your tests, **not** a complete test
suite. Look at every rule, every boundary and every "skip" in the list above.

---

## 4. The HTTP API: `internal/api` + `main.go`

### Endpoints

| Method | Path | Body | Purpose |
|--------|------|------|---------|
| `POST` | `/withdraw` | `{"user_id": "u-alice", "amount": 200}` | score a withdrawal |
| `POST` | `/ingress` | `{"user_id": "u-alice", "amount": 200}` | score an ingress |
| `GET`  | `/healthz` | — | `200` if MongoDB answers a ping, else `503` |

Use the standard library router with method patterns, no framework:

```go
mux := http.NewServeMux()
mux.HandleFunc("POST /withdraw", h.Withdraw)   // Go 1.22+ syntax
```

> With method patterns, `GET /withdraw` automatically answers
> `405 Method Not Allowed`. Try it with `curl -i`.

### Client IP

Take the **first** entry of the `X-Forwarded-For` header if present.
Otherwise use the host part of `r.RemoteAddr` (`net.SplitHostPort`).

> 🔐 In real life, **never trust `X-Forwarded-For` blindly**. Any client can
> send it. You only trust it when your own reverse proxy sets it. We use it
> here so tests can simulate different IPs from one machine. Write one
> sentence about this risk in your README.

### Response

Same JSON body in both cases, `Content-Type: application/json`:

| Risk | Status | Meaning |
|------|--------|---------|
| `low` / `medium` | `200 OK` | accepted; the profile learns from it |
| `high` | **`403 Forbidden`** | refused; logged in `requests`, the profile is **not** updated |

```json
{
  "user_id": "u-alice",
  "operation": "withdraw",
  "amount": 500,
  "ip": "203.0.113.9",
  "score": 30,
  "risk": "high",
  "reasons": ["unknown_ip", "amount_far_above_average"]
}
```

`reasons` must be `[]`, never `null`, when it's empty.

> **Why 403?** The request is well-formed (so not `400`) and the client is
> identified (so not `401`). The server understood it and **refuses to perform
> it**, which is exactly what `403` means. Returning the score in the body too
> lets the client show *why* (e.g. "confirm by SMS").

### Errors

| Situation | Status |
|-----------|--------|
| Body is not valid JSON, or has unknown fields | `400` |
| `user_id` empty, or `amount` ≤ 0 | `400` |
| MongoDB unreachable / timed out | `503` |

Error body: `{"error": "<message>"}`. Use `json.NewDecoder(r.Body)` with
`DisallowUnknownFields()`. Limit the body size with `http.MaxBytesReader`
(e.g. 1 MiB). Never trust a client to send small bodies. Validate **before**
touching the database: invalid requests are not logged.

---

## 5. Concurrency: the heart of the exercise

Every request to `/withdraw` or `/ingress` must go through **three stages**.
Each stage uses goroutines, and each stage **waits** for the previous one:

```
              ┌─────────────── stage 1: READ (parallel) ───────────────┐
 request ───▶ │  go loadProfile(user_id)      → user_profiles           │
              │  go countRecent(user_id, 60s) → requests                │
              └──────────────── wg.Wait() ──────────────────────────────┘
                                   │
              ┌─────────────── stage 2: ANALYZE ───────────────────────┐
              │  go func() { results <- scoring.Score(input) }()        │
              └──────────────── <-results ──────────────────────────────┘
                                   │
              ┌─────────────── stage 3: WRITE (parallel) ──────────────┐
              │  go insertRequestLog(...)      → requests               │
              │  go updateProfile(...)         → user_profiles          │
              │     (only if risk != high)                              │
              └──────────────── wg.Wait() ──────────────────────────────┘
                                   │
                      200 (low/medium) or 403 (high)
```

### Requirement 5.1 — Parallel reads (stage 1)

Run the two reads in **two goroutines** and wait for both with a
**`sync.WaitGroup`**. Each goroutine writes its result and its error into its
**own** variables. If either fails, respond `503`.

> Go 1.25 added `wg.Go(func() { ... })`, which does `Add(1)`, starts the
> goroutine and calls `Done()` for you. Use it. Then look up what
> `golang.org/x/sync/errgroup` adds on top (first error + context
> cancellation) and explain the difference in your README.

> "No profile" is **not** an error: `FindOne` returns `mongo.ErrNoDocuments`.
> Check for it with `errors.Is` and turn it into `Profile == nil`.

### Requirement 5.2 — Analysis waits for the reads (stage 2)

Run `scoring.Score` in its **own goroutine** and receive the `Result` through
a **channel**. It must start **only after** stage 1 finished. Wait for it with
a `select` that also listens to `ctx.Done()`.

> Question to answer in your README: if `ctx` expires and you stop waiting,
> what happens to the scoring goroutine when the channel is **unbuffered**?
> And when it is `make(chan scoring.Result, 1)`?

> Honest note: a pure function that takes microseconds doesn't *need* a
> goroutine. We do it here to practice the channel hand-off "goroutine A
> produces, goroutine B waits for it". In a real system, this stage might call
> an ML model over the network, and then it would matter.

### Requirement 5.3 — Parallel writes (stage 3)

Two goroutines, one `WaitGroup`, both started **after** the result arrives:

1. **Insert** a document into `requests`, **always**, including high-risk
   requests, because it's an audit log.
2. **Upsert** the user's profile, **only if `risk != high`**: add the IP to
   `common_ips` and update the running average + count for this operation.

Only after both writes finish, respond: `200`, or `403` if the risk is high.

> **Why skip the profile update for high-risk requests?** Otherwise an
> attacker could "train" the profile. They send many suspicious requests, the
> averages drift up and their IP becomes "common", and then the fraud looks
> normal.

### Requirement 5.4 — The profile update must be atomic

Two requests for the same user can arrive at the same time. If you do
"`FindOne` → compute new average in Go → `UpdateOne`", one update can
overwrite the other (a **lost update**). Do the whole calculation **inside
MongoDB** in a single `UpdateOne` with an **update pipeline** and
`SetUpsert(true)`:

```go
// hint: the shape, not the full solution
update := mongo.Pipeline{
    {{Key: "$set", Value: bson.D{
        {Key: "common_ips", Value: bson.D{{Key: "$setUnion", Value: bson.A{
            bson.D{{Key: "$ifNull", Value: bson.A{"$common_ips", bson.A{}}}},
            bson.A{ip},
        }}}},
        // average_money_withdrawal_amount = (avg*count + amount) / (count + 1)
        // withdrawal_count = count + 1
        // ... use $ifNull for both, since a brand-new user has neither field
    }}},
}
_, err := coll.UpdateOne(ctx, bson.D{{Key: "user_id", Value: userID}}, update,
    options.UpdateOne().SetUpsert(true))
```

### Requirement 5.5 — Timeouts and cancellation

- Each request gets a deadline: `ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)`.
  Pass `ctx` to **every** MongoDB call.
- If the client disconnects, `r.Context()` is cancelled. Your goroutines must
  stop and must not leak.

### Requirement 5.6 — No data races

Your program must be free of data races. `riskcheck` builds it with `-race`
and hammers it with concurrent requests. Typical bugs: two goroutines
appending to the same slice, or writing the same `err` variable.

---

## 6. `main.go`: configuration, logging, shutdown

### Configuration (environment variables)

| Variable | Default | Meaning |
|----------|---------|---------|
| `MONGO_URI` | `mongodb://mongo1:27017,mongo2:27018,mongo3:27019/?replicaSet=rs0` | connection string |
| `MONGO_DB` | `riskdb` | database name |
| `ADDR` | `:8080` | listen address |

### Startup

1. Connect (`mongo.Connect(options.Client().ApplyURI(uri))`) and **ping** with a
   5 s timeout. If the ping fails → log at ERROR and exit **1**.
2. Create the indexes (Requirement 2.3).
3. Start the HTTP server in a **goroutine**.

### Graceful shutdown

`main` waits for `SIGINT`/`SIGTERM` using
`signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`. Then it:

1. calls `srv.Shutdown(ctx)` with a 10 s timeout, which finishes in-flight
   requests,
2. calls `client.Disconnect(ctx)`,
3. exits **0**.

> This is another "one goroutine waits for another" pattern: `main` blocks on
> `<-ctx.Done()` while the server goroutine works.

### Logging

`log/slog` to **stderr**, like exercise 01. Log one INFO line per scored
request with `user_id`, `operation`, `score`, `risk` and `duration_ms`. Log
errors at ERROR with an `"error"` attribute.

---

## 7. Write your own tests

There is no official test suite to copy. **You** write the tests, and
`riskcheck` checks that they're good (section 9). All of them must pass with
`go test -short -race ./...`.

### Requirement 7.1 — `internal/scoring/scoring_test.go`

- Use the **external test package**: `package scoring_test`. Your tests can
  then only use the exported API from §3, exactly like a real caller.
  (`riskcheck` swaps in its own implementation of `scoring.go`, so tests that
  touch unexported helpers won't compile.)
- Write **table-driven** tests: a slice of `{name, input, want...}` structs and
  one loop with `t.Run(tt.name, ...)`.
- Check `Score`, `Risk` **and** `Reasons` (content *and* order).

**How `riskcheck` judges them: mutation testing.** It runs your tests against:

1. a **correct** implementation. Your tests must **pass**. If they fail, one
   of your expected values is wrong.
2. many **mutants**: copies of the correct implementation, each with **one
   small bug** injected (a `>` changed to `>=`, a wrong penalty, a skipped
   rule...). Your tests must **fail** on every one. A mutant that survives
   is a bug your tests would never notice.

```
FAIL §7.1   your scoring tests catch injected bugs: 12/18
            MISSED: an amount of EXACTLY 3x the average is flagged as amount_far_above_average ...
            MISSED: EXACTLY 5 recent requests already triggers high_velocity ...
```

Each `MISSED` line describes the bug, not the test. Working out which input
exposes it is the exercise.

> This is a real industry technique. Code coverage only tells you a line *ran*
> during a test. Mutation testing tells you a test would *notice* if that line
> were wrong. Tools like `gremlins` do this for whole Go projects.

### Requirement 7.2 — `internal/api/api_test.go`

Test the handlers **without MongoDB**:

- In `internal/api`, define a small **interface** with only the methods the
  handlers need (load profile, count recent, log request, update profile,
  ping). The real `*store.Store` satisfies it automatically. Go interfaces are
  implicit, with no `implements` keyword.
- In the test, write a **fake** that implements that interface with a map and
  a slice, and can be told to return errors. Protect it with a `sync.Mutex`:
  your handler calls it from several goroutines at once.
- Use `net/http/httptest` (`httptest.NewRequest` + `httptest.NewRecorder`) to
  call the handler directly, with no real server or port.
- Cover: 200, **403** (and that the profile was *not* updated), 400s, 503 when
  the store fails, `X-Forwarded-For`, and many concurrent requests.

Coverage of `internal/api` must be **≥ 70 %**:

```bash
go test -short -cover ./internal/api
go test -short -coverprofile=c.out ./internal/api && go tool cover -html=c.out   # see what's untested
```

### Requirement 7.3 — Integration tests (optional)

You may test `internal/store` against the real replica set. Make them skip in
short mode so `go test -short ./...` works without Docker:

```go
if testing.Short() {
    t.Skip("needs MongoDB")
}
```

Give **each test its own empty database** (e.g. `riskdb_test_<random hex>`),
drop it in `t.Cleanup`, and never test against `riskdb`. Databases persist
between runs (that's the point of the volumes), so a test that uses a shared
database depends on what earlier runs left behind, and on the order tests run
in. Because MongoDB creates databases lazily, "a new empty database" costs
nothing: just use a new name.

---

## 8. Try it by hand

```bash
docker compose up -d --wait
docker compose exec mongo1 mongosh --quiet --eval 'rs.status().members.map(m => m.name + " " + m.stateStr)'
go run .

curl -s -X POST localhost:8080/withdraw \
     -H 'X-Forwarded-For: 10.0.0.1' \
     -d '{"user_id":"u-alice","amount":80}' | jq
curl -si -X POST localhost:8080/withdraw \
     -H 'X-Forwarded-For: 203.0.113.9' \
     -d '{"user_id":"u-alice","amount":500}'          # -i shows the 403
```

### Why indexes matter: `explain()`

Import `data/requests.json` (§2.4), then ask MongoDB *how* it runs the
velocity query (§5) for one user:

```bash
docker compose exec mongo1 mongosh riskdb --quiet --eval '
  const q = {user_id: "u-0007", created_at: {$gte: new Date("2026-06-01")}};
  const s = db.requests.find(q).explain("executionStats");
  printjson({plan: s.queryPlanner.winningPlan.inputStage?.stage ?? s.queryPlanner.winningPlan.stage,
             returned: s.executionStats.nReturned,
             docsExamined: s.executionStats.totalDocsExamined,
             keysExamined: s.executionStats.totalKeysExamined})'
```

Run it **before** your app has created the indexes (on a fresh stack) and
**after**:

| | Plan | Documents examined |
|---|---|---|
| no index | `COLLSCAN`: reads every document | ~2017, for a handful returned |
| `{user_id: 1, created_at: -1}` | `IXSCAN` then `FETCH` | only the ones returned |

With 2000 documents both are instant. With 200 million (a real bank), the
`COLLSCAN` reads the whole collection **on every request**. Write the two
`explain` results in your README. What happens with an index on `created_at`
alone?

> It works on any member, even a SECONDARY after a failover: data *and*
> indexes are replicated, so every node has the same plan.

### Failover

Then **kill the primary** and watch the replica set elect a new one while
your API keeps working (maybe after a short retry):

```bash
docker compose stop mongo1
docker compose exec mongo2 mongosh --port 27018 --quiet --eval 'db.hello().primary'
curl -s -X POST localhost:8080/ingress -d '{"user_id":"u-bob","amount":10}' | jq
docker compose start mongo1
```

---

## 9. Check your work with `riskcheck`

`riskcheck` is a single binary. It doesn't contain tests you can copy. It
*runs* your project and your tests and tells you what's wrong, pointing to
the README section (`§5.4`, `§7.1`...).

### Install

Download the Linux binary from the
[`riskcheck-v1.0.0` release](https://github.com/AlejandroTA-NTTDATA/go-tutorial/releases/tag/riskcheck-v1.0.0)
inside WSL:

```bash
arch=$(uname -m); arch=${arch/x86_64/amd64}; arch=${arch/aarch64/arm64}
mkdir -p ~/.local/bin
curl -fsSL -o ~/.local/bin/riskcheck \
  "https://github.com/AlejandroTA-NTTDATA/go-tutorial/releases/download/riskcheck-v1.0.0/riskcheck-linux-$arch"
chmod +x ~/.local/bin/riskcheck
riskcheck -version
```

> `${arch/x86_64/amd64}` is bash pattern substitution: it replaces `x86_64` in
> `$arch` with `amd64`. `uname` and Go use different names for the same CPU.
> (`aarch64` = Windows on ARM laptops.)
>
> `riskcheck: command not found`? Ubuntu's `~/.profile` adds `~/.local/bin` to
> `PATH` only if the folder existed when you logged in. Open a new terminal,
> or run `export PATH="$HOME/.local/bin:$PATH"` now.

### Run

From your project folder:

```bash
riskcheck tests     # are your tests good?          (no Docker needed)
riskcheck app       # does your program meet the spec? (needs Docker)
riskcheck           # both
```

Both commands first check **your machine**: `gcc` is installed, and the
project isn't under `/mnt/c`. `app` also checks that Docker is reachable, that
`mongo1..3` resolve, and that WSL won't overwrite `/etc/hosts`.

| `riskcheck tests` checks | `riskcheck app` checks |
|---|---|
| `go test -short -race ./...` passes | layout, `go.mod` (Go version, driver v2), gofmt, vet, tidy |
| your scoring tests pass on a correct implementation | `scoring` is pure; `api` uses goroutines, WaitGroup, channel, timeout |
| your scoring tests catch every injected bug (§7.1) | compose file (3 nodes, named volumes); start from **empty volumes**, replica set, seed values + BSON types; data survives `down` + `up` |
| `internal/api` coverage ≥ 70 % (§7.2) | your app built with `-race` on an empty database: indexes, every worked example (status + body), what's written to **both** collections, a new user's profile being created and then used, 400/405, client IP, velocity, **50 concurrent requests** for an existing *and* for a brand-new user (no lost updates, no duplicate profiles, no data races), graceful shutdown, exit 1 when MongoDB is unreachable |

Good to know:

- It uses the Go from your `mise.toml`, with `GOTOOLCHAIN=local`.
- **`app` starts from empty volumes**, like a fresh clone. It stops your stack
  (same ports) and starts a **copy** of it as compose project
  `riskcheck-fresh` with new volumes. It checks init, seed (values and BSON
  types), your API, then `docker compose down` + `up` to prove the data
  persists. Finally it deletes the copy (`down -v`) and restarts your stack.
  Your own volumes and data are never touched.
- Your app runs with `MONGO_DB=riskcheck_<random>`, a new empty database, so
  every check starts from a known state (`-keep` keeps it for inspection).
- `-reuse` tests your already-running stack instead. It's faster while you
  iterate on Go code, but it skips the empty-start and persistence checks and
  only checks the seed's types (your profiles may have learned since).
- `-v` prints more output, `-h` shows all flags.

## 10. Bonus (optional, not checked)

- **Transactions.** Replica sets enable multi-document transactions. Write
  the log and the profile update in **one transaction** instead of two
  parallel goroutines. Why can't you share one `mongo.Session` between two
  goroutines? Which version do you prefer, and why?
- **Read preference.** Read profiles with `readPreference=secondaryPreferred`.
  What can go wrong with the velocity check? (Hint: replication lag.)
- Use `errgroup.WithContext` instead of `WaitGroup` and cancel the sibling
  read as soon as one fails.
- **Trust on first use.** With an empty database, a user's *first* request
  defines "normal": its IP becomes common and its amount becomes the average.
  An attacker who gets there first owns the baseline. How would you
  mitigate it? (Ideas: a stricter score for users with fewer than N requests,
  or requiring an IP to be seen K times before it counts as common.)
- Cap `common_ips` to the last 10 IPs (`$slice`).
- Add a Dockerfile and run the API as a 4th Compose service.

## Deliverable

A Git repo with the layout above, including `mise.toml`,
`docker-compose.yml`, the seed files and your tests. `riskcheck` must end with
**ALL CHECKS PASSED**, and your README must answer the questions from §2.1
(`/etc/hosts`), §2.4 (import mode), §4 (`X-Forwarded-For`), §5.1 (WaitGroup vs
errgroup), §5.2 (buffered channel) and §8 (`explain`).
