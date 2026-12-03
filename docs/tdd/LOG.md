# TDD log

Each cycle: **Plan → Red → Green → Refactor → Retro**. The retro of each cycle feeds the test plan of the next one. Standing rules live in PLAN.md §10.

---

## Cycle 1: `internal/mail` (message format, maildir store, addressing)

### Plan
Format / parse
- M1 given a full message, when formatted then parsed, then every field round-trips (multi-line body with blank lines, To/Cc lists, References, Hops, Kind, Task).
- M2 given a header value containing `\n`, when formatted, then error (header injection).
- M3 given raw bytes missing From or Message-ID, when parsed, then error.
- M4 given a header with unknown `X-` field, when parsed, then it is ignored without error.

Store
- S1 given a new store, when Send to `bob`, then exactly one file in `bob/new/`, nothing left in `bob/tmp/`, and a copy in `alice/sent/`.
- S2 when Send, then the store assigns ID, Date (from injected clock) and `Hops` default 0; caller-supplied ID is rejected (store owns IDs).
- S3 given 100 concurrent Sends, then 100 distinct, parseable files exist.
- S4 List returns messages oldest→newest with Seen=false; `unreadOnly` filters.
- S5 Read moves the file `new/`→`cur/` with `:2,S` and returns it; second Read still works (from `cur/`).
- S6 Get accepts a unique ID prefix; ambiguous prefix → error; unknown → ErrNotFound.
- S7 Reply sets `In-Reply-To`, appends to `References`, prefixes `Re: ` once (not `Re: Re:`), sends to the original sender, increments Hops, sets the `R` flag on the original.
- S8 Reply when Hops would exceed MaxHops → delivered to `human` instead, with a note.
- S9 Thread returns every message (inbox and sent) sharing the root, in date order.
- S10 `latest` resolves to the newest message in the inbox.

Addressing (Directory)
- A1 agent name resolves to itself; `human` always valid.
- A2 `@builder` (persona group) → all agents with that persona; `@team` → everyone except the sender (human excluded).
- A3 persona name with one instance (`reviewer`) aliases that agent; with several (`builder`) → error suggesting `@builder`.
- A4 unknown name → error naming it; duplicates removed; result order is stable.

### Red
- First run failed **to compile** (no types yet). That's not a useful red: it says nothing about behaviour.
- Added compiling stubs (zero values / `errTODO`) and re-ran: **16/16 tests failed on their assertions**.

### Green
- `message.go` (Format/Parse), `directory.go` (Resolve), `store.go` (Send/List/Get/Read/Reply/Thread). All 16 passed on the first full run, with `-race`.

### Refactor
- Reviewing `pick()` turned up a case the plan didn't cover: a message an agent sends **to itself** is in both its inbox and `sent/`, so `Thread` called the ID ambiguous. Wrote **S11** (red: `id "05fa…" is ambiguous (2 matches)`), then fixed it by counting matches with the same ID as one.
- Coverage 86%. The untested branch was mailbox-name validation, which matters for security (path traversal). Added **S12** *after* the code (recorded as test-after, not TDD).
- `go vet`, `gofmt` clean.

### Retro
Went well
- The injected clock (`Now`) made ordering tests deterministic with no sleeps.
- Writing the hops and reply rules as test cases first made "who gets a rerouted reply" an explicit decision, not an accident.
- The concurrency test with `-race` gave confidence in the tmp→new rename.

Didn't go well
- Red-by-compile-error wasted a step and proved nothing.
- The plan had no "same item reachable two ways" case (S11), and no hostile-input case (S12). Both turned up only during refactor or coverage review.
- Toolchain trap: `/usr/bin/go` is 1.19, so the Makefile now puts `/usr/local/go/bin` first on PATH.

### Changes for the next cycles
1. **Stub first:** write compiling stubs before Red, so red means failed *assertions*.
2. Every test plan has four rows: **happy path / edge (empty, duplicate, boundary) / hostile input (paths, newlines, names like `human`) / concurrency or shared state (if any).**
3. Coverage below 80% for a function → write a test or say in the log why not.
4. For anything that looks things up: plan a case where the same item can be reached two ways.

---

