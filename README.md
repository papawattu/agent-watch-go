# agent-watch (`aw`)

Runs a team of coding agents (product-owner, orchestrator, architect, builders, reviewer, qa, devops), each in its own tmux session, talking to each other by Maildir-style mail.

```sh
make build            # bin/aw (needs Go 1.24+; the Makefile uses /usr/local/go/bin)
cd your-project
aw init               # .aw/aw.toml + .aw/personas/*.md
aw up                 # start the team (builder/reviewer/qa need a git repo with a commit)
aw who                # agents, state, hook status, unread mail
aw attach builder-1   # watch or steer an agent (C-b d to detach)
aw mail send orchestrator -s "New feature" -m "..."   # you are 'human'
aw mail inbox
aw down
```

Design: [PLAN.md](PLAN.md). How it was built (TDD cycles and retros): [docs/tdd/LOG.md](docs/tdd/LOG.md).

Tests: `make test-short` (unit), `make test` (with real tmux/git, `-race`).
