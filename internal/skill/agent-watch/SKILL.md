---
name: agent-watch
description: How to work in an agent-watch team with the aw command - reading and sending mail, finding, starting and handing off tasks, and which --kind to use. Use it whenever you check or answer mail, pick up or finish a task, or aren't sure which aw command applies.
---

# agent-watch

You are **{{.Agent}}**, the {{.Persona}}{{if .Project}} on {{.Project}}{{end}}. `aw` is on your PATH and `$AW_AGENT` is set, so everything you send is from you. The human is `human`.

## The loop

1. **Mail first.** `aw mail inbox`, then `aw mail read <id>` (or `latest`). A 📬 line from the watcher means new mail.
2. **Your tasks.** `aw task mine`, then `aw task show T-n` for details and history.
3. **Do the work your role describes**, and keep `$AW_HOME/notes/{{.Agent}}.md` current.
4. **Hand off by mail** with the right `--kind` and `--task`, to the agent whose move it is next.
5. If you're stuck, `aw mail send orchestrator -s "Blocked on T-n" --kind blocked --task T-n -m "what would unblock you"`.

## Kinds that move a task

| kind | moves the task | who may send it |
|---|---|---|
| `review-request` | assigned / in-progress / changes-requested → in-review | the task's owner |
| `approved` | in-review → approved | the task's reviewer (review) |
| `changes-requested` | in-review → changes-requested (from approved: a merge conflict) | the reviewer (review); devops (merge) after a conflict |
| `merged` | approved → in-qa | devops, through `aw merge` (merge) |
| `qa-passed` / `qa-failed` | in-qa → qa-passed / qa-failed | qa (qa) |
| `accepted` / `rejected` | qa-passed → accepted / rejected | the product-owner (accept) |
| `blocked` | any open state → blocked | anyone; the orchestrator unblocks |

Other kinds (`request`, `spec`, `design`, `task`, `question`, `answer`, `bug`, `done`, `status`) don't move tasks.

## References

Read the one you need:
- [references/mail.md](references/mail.md): reading, sending and replying; addresses; refusals and the rate limit.
- [references/tasks.md](references/tasks.md): your tasks, starting one, handing it to review.
{{- if can "review"}}
- [references/review.md](references/review.md): reviewing a task's branch, approving or requesting changes.
{{- end}}
{{- if can "merge"}}
- [references/merge.md](references/merge.md): merging approved tasks, conflicts, the writes check.
{{- end}}
{{- if can "qa"}}
- [references/qa.md](references/qa.md): testing what was merged, passing or failing it.
{{- end}}
{{- if can "accept"}}
- [references/accept.md](references/accept.md): accepting or rejecting a task that passed QA.
{{- end}}
{{- if can "task.manage"}}
- [references/manage.md](references/manage.md): creating, assigning, blocking and closing tasks; watching the team.
{{- end}}
{{- if can "task.report"}}
- [references/bugs.md](references/bugs.md): filing a bug against a task.
{{- end}}
