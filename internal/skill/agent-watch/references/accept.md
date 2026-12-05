# Accepting

- `aw task list --state qa-passed`: tasks waiting for your decision.
- Judge them against the spec and the acceptance criteria, not the code:
  ```sh
  aw mail send orchestrator -s "T-n accepted" --kind accepted --task T-n -m "Why it meets the spec."
  aw mail send orchestrator -s "T-n rejected" --kind rejected --task T-n -m "What the spec needs that this doesn't do."
  ```
- Bugs you find go in with `aw task report`: see [bugs.md](bugs.md).
