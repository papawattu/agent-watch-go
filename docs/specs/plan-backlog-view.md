# Spec: plan and backlog views from PLAN*.md files

**Status:** decided by the human (2026-12-05), see Decisions. Author: Claude. Built in cycle 15.

## Problem

The human's projects keep their plan in markdown: `PLAN.md`, plus one `docs/PLAN-<name>.md` per phase. coxswain has ten of these, and agent-watch has one. The agents and the human work from them, but:
- To see where a phase stands, you open the file and read it. Nothing lists the phases, their slices and their status together.
- What's waiting (deferred work, open owner decisions, risks) is spread across a dozen "Explicitly deferred" and "Owner decisions" sections.
- Tasks in aw aren't linked to the slice they implement, so the board can't answer "what's left in Phase 9?".

## The format (what the files have in common; surveyed 2026-12-05)

| element | how it's written | seen in |
|---|---|---|
| title | `# <title>` on the first line | all |
| status | `**Status:** …` or `> **Status:** …` within the first 10 lines. The first word or phrase is the state: *accepted*, *approved*, *in progress*, *PLANNED — not started*, *design settled* | all the PLAN-*.md files |
| slices | `### <ID>. <title>` under `## Slices` (or `## Phases and slices`). The ID is a letter and digits with an optional suffix: `A0`, `B1`, `P5a`, `J5b`, `A0.1`, `A1-defects` | ALPHA, BETA, PHASE5–9, AGENT-ADAPTERS |
| phases | `## Phase <N>: <title>` | PLAN.md (both repos) |
| slice markers | in the heading: `Needs **D59**`, `DROPPED`, `(only if …)`, `(docs only)` | BETA, PHASE7 |
| done-when | `**Done when …:**` paragraph, or a `## Done when` section | PLAN.md, BETA, PHASE9 |
| backlog sections | `## Explicitly deferred …`, `## Known limitations (backlog)` | most |
| decisions | `## Owner decisions[ needed]`, `## Questions for the owner`, `## Assumptions to confirm (open)` | most |
| risks | `## Risks` | most |

The parser is deliberately forgiving. Anything it doesn't recognise is kept as plain text under its heading, and an unrecognised file still lists with its title.

## Scope (proposed)

### 1. Finding plans (Q3)
- Every `*.md` in the project, skipping hidden and vendored directories (`node_modules`, `vendor`) and `[plans] exclude` globs. A file is listed when its name contains `plan` or `backlog` (any case), or it has slices, phases or backlog-like sections.

### 2. `:plans` view in `aw tui`
- **One row per file:** NAME (`PLAN-BETA`), TITLE, STATUS (the status phrase, coloured: planned grey, accepted/approved cyan, in progress green, done/released dim), SLICES (`6`, or `4/6` when tasks are linked, see §4), DECISIONS (open count), UPDATED (git commit time of the file).
- **`enter` → the plan's slices** (or phases): ID, TITLE, MARKERS (`needs D59`, `dropped`), TASK (linked task and its state).
  - `enter` on a slice shows its section text.
  - `o` opens the file in `$EDITOR` at the heading.
  - `d` shows the whole file in the text view (search and wrap as usual).

### 3. `:backlog` view
- **One row per item** from every plan's backlog-like sections: KIND (`deferred`, `decision`, `risk`, `limitation`), PLAN, TEXT (the bullet's first line), and REF (`D140`, `R56` and the like, when the bullet names one).
- Filter with `/` as usual. Sort by kind or plan.
- **`n` on a slice or backlog row** creates an aw task with the slice title and a link back (`--spec docs/PLAN-BETA.md#b1`). This is human-only and asks first.

### 4. Linking tasks to slices
- A task whose `spec` is `<plan file>#<slice id>` is linked to that slice. Tasks made with `n` are linked this way, and the orchestrator can write the same thing by hand: `aw task new --spec docs/PLAN-BETA.md#B1`.
- A slice's TASK column shows the linked task's state. A plan's SLICES column shows accepted or closed out of the total.

### 5. CLI
- `aw plan list`, `aw plan show <name>`, `aw backlog [--kind decision]`, all with `--json`. The same data as the views, so agents (the orchestrator, the product-owner) can read it too.

## Out of scope
- Editing plan files from aw, apart from opening `$EDITOR`.
- Status from GitHub PRs or CI.
- A full markdown renderer. Text views show the source, as `d` on a task does now.

## Acceptance criteria (draft)
1. Against a copy of coxswain's `docs/` (a fixture), `:plans` lists all ten files with their titles. PLAN-BETA's status is "accepted", PLAN-PHASE9-ADOPTION's is "PLANNED — not started", and PLAN.md has 9 phases.
2. PLAN-BETA has slices B1–B6, with B1's marker `needs D59`. PLAN-PHASE7 has K1 marked `dropped`. PLAN-PHASE9-ADOPTION has `A0.1` and `A1-defects` as IDs.
3. `:backlog` has PLAN-BETA's "Explicitly deferred" bullets as `deferred` and its "Owner decisions needed" bullets as `decision`. A section the parser doesn't know adds nothing to the backlog.
4. A file with no status line, no slices and no known sections lists with its title and `-` everywhere, and never errors.
5. `n` on B1 asks, then creates a task with spec `docs/PLAN-BETA.md#b1`. The slice row then shows `new`, and the plan row `0/6`.
6. `aw plan list --json` and `aw backlog --json` hold the same rows as the views.
7. The views refresh when a plan file changes (mtime check on the existing tick).

## Decisions (human, 2026-12-05)
- **Q1:** both TUI views and the CLI ("1 bit", read as "both").
- **Q2:** track slice progress through linked aw tasks (`--spec <file>#<id>`).
- **Q3:** any markdown that looks like a plan or a backlog, not only `PLAN*.md`. A file counts by its name (`plan` or `backlog` in it) or by its headings (slices, phases, or backlog-like sections). Hidden directories (`.git`, `.aw`, `.samples`) and vendored ones are skipped. `[plans] exclude` drops more.
- **Q4:** yes. Risks count, and so do TDD logs' "Known limitations (backlog)" sections.
- **Q5:** the human and the orchestrator (`task.manage`) can turn a slice into a task.

## The questions as asked
- **Q1. Where:** both TUI views and the CLI (proposed), or only the TUI?
- **Q2. Slice progress:** link aw tasks to slices with `--spec <file>#<id>` (proposed), or show only what the file itself says?
- **Q3. Which files:** root and `docs/` `PLAN*.md` (proposed), or do you also want other plan-like docs (`*-PLAN.md`, such as coxswain's `CLI-PLAN.md`)?
- **Q4. Backlog contents:** deferred, decisions, risks and limitations (proposed). Should risks be left out, and should TDD logs' "Known limitations (backlog)" (agent-watch's `docs/tdd/LOG.md`) count?
- **Q5. `n` to make a task from a slice:** human only (proposed), or also the orchestrator from the CLI?
