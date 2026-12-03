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

## Cycle 2: `internal/persona` + `internal/config` (personas, team expansion)

### Plan
Persona: happy path
- P1 Parse frontmatter + body: name, description, runtime, model, workspace, writes, readonly, mail.allow_from, mail.default_to, capabilities; body is the rest.
- P3 `Builtins()` returns exactly the 7 personas; each parses; each body uses `{{.MailProtocol}}` and `{{.Roster}}`.
- P4 Built-in policy is as §5.1 says: reviewer/orchestrator/product-owner readonly; qa writes only its test/qa paths; only devops has `merge`; only orchestrator has `task.manage`; qa + product-owner have `task.report`; builder/reviewer/qa use worktrees.
- P5 Render fills Agent/Persona/Project/Roster/MailProtocol/Workspace/Branch.
- P7 `Load(dir)`: a file in `.aw/personas/` overrides the built-in with the same name; a new file adds a persona.

Persona: edge and hostile input
- P2 Missing frontmatter or name → error; workspace not main|worktree|none → error; empty runtime → default `claude-code`.
- P6 Persona name with `/`, starting with `.`, or equal to `human` → error.
- P8 Render with an unknown template field (`{{.Nope}}`) → error, not a silent "<no value>".
- P9 Malformed file in dir → error that names the file.

Config: happy path
- C1 Load `aw.toml`; settings defaults (poll_ms 500, nudge idle, max_hops 10) when absent.
- C2 `[team]`: count 1 → name = persona; count 2 → `persona-1`, `persona-2`; count 0 → none; agents sorted by name.
- C3 `[[agent]]` with an expanded name overrides fields (cwd, model) and keeps the persona; a new name adds an agent.
- C6 Effective model = agent.model, else persona.model.
- C7 `Directory()` → `mail.Directory` (bridges to cycle 1).

Config: edge and hostile input
- C3b `[[agent]]` with a new name and no persona → error.
- C4 Unknown persona in `[team]` or `[[agent]]` → error naming it.
- C5 Duplicate `[[agent]]` names → error. Agent names that are invalid (`a/b`, `.x`, `human`, `@team`) → error.
- C8 Unknown key in aw.toml (typo like `[teams]`) → error naming the key.
- C9 Same agent reachable two ways: `[team] builder = 2` plus `[[agent]] name="builder-1"`, so builder-1 is overridden, not duplicated (from cycle 1 retro rule 4).

### Red
- Stubs first (retro rule 1): everything compiled, and **15 tests failed on their assertions**.
- **False green:** `TestParseRejectsBadNames` and `TestRenderUnknownFieldFails` *passed* against the stubs, because the stubs return errors and the tests only checked `err != nil`.

### Green
- `names` (one shared naming rule), `persona` (frontmatter parse, `missingkey=error` templates, embedded built-ins + overrides from a directory), `config` (TOML with unknown-key detection, `[team]` expansion, `[[agent]]` overrides).
- Wrote the 7 built-in persona prompts and the shared `protocol.md`.
- All tests green on the first full run.

### Refactor
- Tightened the two false-green tests to assert on the error *content* ("invalid name", "Nope"). They now fail against the stubs.
- `mail.validBox` now uses `names.Valid` (plus `human`), so there's one naming rule instead of two.
- Added a test for "`[[agent]]` persona conflicts with `[team]`" (test-after; found in coverage review).
- Coverage: config 95%, names 100%, persona 86%, mail 87%. Functions below 80%:
  - mail `Send`/`deliver`/`Reply`/`Read`: only their filesystem-error branches are untested. Faking the FS would cost more than it gains. **Accepted.**
  - persona `MailProtocol`/`BuiltinFiles`: used by spawn and `aw init` in cycle 3, and covered there.

### Retro
Went well
- Stub-first gave a real red, so retro rule 1 worked.
- The four-row plan (happy / edge / hostile / two-ways) found the naming rules (`human`, `@team`, `a/b`) and the C9 override case *before* coding, not after.
- Unknown-key detection in TOML comes almost free and catches typos like `[teams]`.

Didn't go well
- Tests that only check `err != nil` gave a false green against error-returning stubs.
- `mail.allow_from` uses persona names, agent names and `*`, but nothing defines or tests that. It turned up while writing the persona files. → planned for the watcher/policy cycle.
- Cycle 1's hostile-input check was copied into `mail` instead of shared. Fixed now; the lesson is to look for an existing rule before writing a new one.

### Changes for the next cycles
5. **Error tests assert on what went wrong** (substring or `errors.Is`), never just `err != nil`.
6. Anything that builds a **shell command or argv** gets a hostile-input test that runs it through a real `sh` and checks the arguments arrive unchanged.
7. Code that shells out (`tmux`, `git`) takes a `Runner` interface. Unit tests use a recording fake; integration tests use the real binary in a temp dir or on a temp socket, are skipped with `-short`, and are `t.Parallel()`.

---

## Cycle 3a: `internal/tmux` + `internal/runtime`

### Plan
tmux: happy path (fake runner)
- T1 Every command starts with `-L <socket>`. `NewSession` passes `-d -s aw-<name> -c <dir>`, then `-e K=V` for each env var in sorted order, then the command string last.
- T3 `ListSessions` parses the tab-separated `-F` output into {Name, Dead, ExitStatus, Activity, PID}.

tmux: edge and hostile input
- T2 `SendText` uses `send-keys -l -- <text>` as a single argv element, then a separate `send-keys Enter`. Text such as `C-c`, `;` or `-t x` is sent literally.
- T3b "no server running" / "error connecting" → empty list, not an error.
- T7 Session names are checked with `names.Valid` before tmux is called.

tmux: integration (real tmux, temp socket, parallel)
- T4 Spawn `bash` with env, `SendText "echo $AW_AGENT"` → `Capture` shows the value.
- T5 `sh -c 'exit 3'` with remain-on-exit → Dead=true, ExitStatus=3.
- T6 `Kill` → `HasSession` false.

runtime
- R1 claude-code: `claude --model M --append-system-prompt-file P --settings S`. Readonly personas add `--disallowedTools Edit,Write,NotebookEdit`. `agent.cmd` replaces `claude`, and the flags are still added.
- R2 The settings JSON is valid and has hooks: UserPromptSubmit → `aw status busy`, Stop → `aw status idle`, Notification → `aw status waiting`.
- R3 shell adapter: runs `bash`, with `AW_PERSONA_PROMPT=<path>` in the env.
- R4 Unknown runtime → error naming it.
- R5 (rule 6) Model `x; touch pwned` and a prompt path containing spaces and quotes: the command string, when run by `sh`, gives exactly the original argv.

## Cycle 3b: `internal/agent` (spawn, up/down, status) + worktrees

### Plan
- G1 Spawn writes `.aw/prompts/<agent>.md`, rendered with the roster (every agent + persona) and the mail protocol, with no `{{` left.
- G2 Spawn calls tmux NewSession `aw-<name>` with `AW_AGENT`, `AW_PERSONA`, `AW_HOME`, and cwd = the workspace.
- W3 A `main` workspace → `<root>/<agent.cwd>`.
- W1 A `worktree` workspace in a git repo → `git worktree add -B aw/<agent>/base .aw/worktrees/<agent>`. A second spawn reuses it.
- W2 A worktree persona when the root isn't a git repo → error mentioning git.
- G3 Spawn when the session is already running → `ErrRunning`.
- G4 `Up` starts only the missing agents (running ones untouched); `Down` kills only `aw-*` sessions on our socket.
- G5 `Status` merges config with tmux: running / exited(code) / stopped; an orphan session that isn't in the config is reported as such.
- G6 (integration) shell-runtime agent end to end: Up → env visible in the pane → Down.

### Cycle 3a results
- **Red:** 11 assertion failures. The integration tests **panicked**, because the stub `New()` returned nil, and the panic hid the other tests' results.
- **Green:** `tmux` (private socket, `remain-on-exit` set in the same command queue as `new-session`, literal `send-keys -l --`, "no server" treated as empty) and `runtime` (claude-code: `--model`, `--append-system-prompt-file`, `--settings` with status hooks, `--disallowedTools` for readonly personas; shell). All green on the first run. Checked with `-v` that the 3 real-tmux tests run, and that they skip under `-short`.
- **Refactor:** the runner's error message read `args[2]` (would crash on short args) → now joins all the args. `readonlyDenied` → const.
- **Retro:**
  - ✅ The R5 real-`sh` test (rule 6) gives real confidence that shell quoting is safe. It's much better than comparing strings.
  - ✅ Using `--settings` for hooks means we don't write into the user's `.claude/` directory. Changed from the plan after checking `claude --help`, *before* writing the tests.
  - ⚠️ T1 asserts the exact argv, so it's brittle. Accepted, because the argv *is* the contract with tmux, but there's only one such test.
  - ❌ A stub returning nil turned red into a crash. **Rule 8: stubs return usable zero values (non-nil structs, empty slices), never nil pointers.**

---

## Cycle 3b: `internal/agent`, plan as above (G1–G6, W1–W3), plus
- G3b Spawn when the session exists but is **dead** → the dead session is replaced (restart), not `ErrRunning`.
- G7 Hostile input: an agent name that isn't in the config → error naming it; tmux is not called.

### Cycle 3b results
- **Red:** 9 failures, plus a panic. This time the panic came from the **test**: `TestStatus` ignored the error from its setup `Spawn` and then dereferenced a session that was never created. Fixed the test so setup steps are checked with `t.Fatalf`. After that, 9 clean assertion failures.
- **Green:** `agent.Manager`: Spawn (render prompt with roster + protocol, runtime adapter, write files, AW_* env, replace dead sessions), Workspace (main/cwd, git worktree on `aw/<agent>/base` with reuse, `none` scratch), Up/Down (only `aw-*` sessions), Status (running / exited / stopped / orphan). All green on the first run, including real git worktrees and an end-to-end shell agent on real tmux.
- **Refactor:** extracted `prepare()` from `Spawn`. Added **W4** (missing `cwd` → clear error; `none` workspace) after the code, because coverage showed `Workspace` at 62%.
- **Retro:**
  - ✅ The in-memory fake tmux made Up/Down/Status tests trivial and fast. The one real-tmux test (G6) checks that the parts actually fit together.
  - ✅ Asserting on the *rendered prompt text* ("orchestrator (orchestrator, you)") caught nothing new but documents the prompt contract.
  - ❌ Setup steps whose errors were ignored → a panic instead of a clear failure. **Rule 9: every setup call in a test checks its error.**
  - ⚠️ The fake tmux lives in a `_test.go` file, so the CLI cycle can't reuse it. → move it to `internal/tmux/tmuxtest`.

---

