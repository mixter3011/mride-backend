This file says HOW to work. docs/tasks.md says WHAT to work on. AGENTS.md holds the standing rules.

1. Start of session (always)
Read AGENTS.md and this file.
Read ONLY these parts of docs/tasks.md: the task table, "Operator actions", "Open questions", and the latest 3 "Handoff notes". Do not read the whole file and do not read docs/archive/ unless a task needs history.
Read docs/architecture.md if it exists.
Work on the task(s) named in the prompt. If none is named, take the first [ ] task whose dependencies are [x].
Restate the task in 2-3 lines with its acceptance criteria. Then proceed.
2. Resume protocol (when the previous session was cut off)

Before new work, run git status --short, git log --oneline -n 30, git tag --list 'pre-T*', git stash list.

Uncommitted work that builds and passes tests and meets the acceptance criteria: commit it as T<id>: <summary> and mark the row [x].
Uncommitted work that compiles but is incomplete: commit as T<id>: WIP, mark [~], and write exactly what remains.
Uncommitted work that does not compile or fails tests: git stash push -u -m "T<id> wip" (never discard), mark [ ], and note the stash.
Update docs/tasks.md to match reality before continuing.
3. The loop for a task
Locate the relevant handlers, models, queries and migrations with targeted search. Do not read the whole repo.
Reproduce (bugs): record the exact request, response, root cause, and the side at fault (backend / frontend / proxy / both).
Plan in <= 10 lines: migrations, files, endpoints, env vars.
Implement in small steps: migration (additive, with down) -> code -> tests.
Verify: build, vet, tests (go build ./..., go vet ./..., go test -race ./...). Confirm new tests fail before a bug fix.
Document: env vars -> .env.example; endpoints -> openapi.yaml; client-visible changes -> "Client contract changes"; anything the operator must do on the server -> "Operator actions" (exact commands, in order).
Checkpoint (after EVERY subtask, not at the end): commit T<id>: <summary>, update that row's status in docs/tasks.md, and add a 3-line handoff note (done / next / open questions). Never stop with uncommitted work: if you are running low on budget, checkpoint immediately and stop.
Stop at the end of the task or the batch. Do not begin an unlisted task.
4. Batch mode

When the prompt lists several tasks: do them in the given order, one commit and one pre-T<id> tag per task, a full verify after each. Stop at the first failure you cannot fix in a reasonable effort, record it under Handoff notes, and do not skip ahead.

5. Definition of done
Acceptance criteria are met and demonstrated (test output or curl output).
Build and all tests pass; no new vet warnings.
No secrets in code, logs, or commits. .env.example updated.
IDOR/authorisation checked on any new route that takes an ID.
Backwards compatible, or the break is logged under "Client contract changes".
Anything the operator must run (migrations that are not automatic, SQL scripts, env vars, Traefik changes) is listed under "Operator actions".
6. Bug triage format

Symptom -> Reproduction -> Root cause -> Side at fault -> Fix -> Regression test.

7. Staying inside quota
Keep tasks small. If a task is bigger than ~10 files, split it (e.g. T12b1, T12b2), record that, and do only the first.
Use grep and line ranges; do not re-read large files; keep replies short; no unused boilerplate.
8. When unsure or blocked

Missing credentials, provider docs or product decisions: stop, record the exact question under "Open questions", mark the task [!]. Never fake an external integration to make a test pass; use the mock interface and say so.

9. Replies

Brief and factual. Lead with what changed and whether tests pass. Quote only the relevant diff or output.