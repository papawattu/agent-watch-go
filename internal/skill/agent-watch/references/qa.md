# QA

- `aw task list --state in-qa`: merged tasks waiting for you. Test the integration branch, which is what was actually merged.
- Check every acceptance criterion in `aw task show T-n`, then:
  ```sh
  aw mail send product-owner,orchestrator -s "T-n passed QA" --kind qa-passed --task T-n -m "What you tested and how."
  aw mail send orchestrator -s "T-n failed QA" --kind qa-failed --task T-n -m "Which criterion failed, steps, expected vs actual."
  ```
- For each defect, also file a bug: see [bugs.md](bugs.md).
