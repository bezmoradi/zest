# .github

[`docs/rules/gates.md`](../docs/rules/gates.md) holds for every check here, and [`proctor/AGENTS.md`](../proctor/AGENTS.md) for `workflows/proctor.yml`.

- CI runs its checks in parallel jobs, all of them required. A new job on pull requests goes into `rulesets/main.json` or into the `needs` of a required job with `if: always()`, and a required job has no other `if` and no path filter; `scripts/lint.sh required` checks it. The live ruleset is the owner's to change.
- Workflow actions are pinned by full commit SHA. The version each SHA stands for is listed in `docs/development.md`, since the files can't carry comments; `scripts/lint.sh pins` fails when a pin is missing there.
- The workflow guard requires an approval that only the owner gives, newer than the latest push and the last change of the base branch, on any pull request that changes `.github/`, `.githooks/`, `scripts/`, `tools/`, a Proctor suite, `docs/rules/`, an `AGENTS.md` anywhere, the `Makefile`, a linter config anywhere or `.gitleaks.toml`. Keep its `GUARDED` list, CODEOWNERS and `rulesets/` in step with the live settings.
