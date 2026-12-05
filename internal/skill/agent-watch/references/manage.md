# Managing tasks

```sh
aw task new -s "Login form" -m "What, and numbered acceptance criteria." [--spec docs/specs/x.md]
aw task assign T-n builder-1 --reviewer reviewer    # also mails the owner
aw task block T-n -m "why"                          # and aw task unblock T-n
aw task close T-n -m "why"                          # stop it without finishing it
```

## Watching the team
- `aw who`: agents, status (idle, busy, waiting, and alerts such as `stalled 25m`), unread mail.
- `aw task list`, `aw task list --state blocked`.
- `aw check`: files changed outside a persona's `writes`.
- The watcher mails you (`--kind status`) when a task stays still for an hour, or an agent ignored its reminders about one. Reassign, unblock or ask.
- New tasks, `qa-failed` and `blocked` are your move.
