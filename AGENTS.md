# AGENTS.md — Working Agreement

Ground rules for agent + human collaboration on this repo.
**PLAN.md** describes *what* we build; this file describes *how* we work.
Changes to this file go through the same review process as any other change.

## Ownership

- The human is the reviewer and the owner of git: branches, commits, rebases,
  remotes, PRs.
- The agent implements content in the working tree but never records anything in
  git history on its own. Read-only git (`status`, `diff`, `log`, `show`,
  `format-patch`) is fine.

## 1. Atomic, planned-up-front changes

- Every unit of work is atomic: one logical change per commit, small enough for
  the human to review comfortably.
- Before writing code, the agent proposes the breakdown for the upcoming work:
  for each planned commit, its one-line message and the files it touches. The
  human approves or adjusts it before implementation starts.
- The human reviews every commit; a unit is not "done" until approved.

## 2. Git is handled by the human (git-spice)

- The agent does not create branches or commits. Branch creation and commit are
  the human's job; the agent asks when something needs to land.
- If work needs a branch before it can be committed, the agent asks the human to
  run `git-spice bc <branch> --no-commit`, and the human owns the branch
  lifecycle from there on.
- Branch naming: milestone-based with room to improvise, e.g.
  `m0-skeleton/<something>`, `m2-head-tracking/<something>`.
- Preferred shape: **one commit per branch/PR**. Multiple commits on one branch
  only when it clearly helps review, and only with the breakdown pre-approved.
- Fixes to logic that already landed are folded into the commit that introduced
  it (dynamic rebase + amend), done by the human. The agent prepares the
  corrected content and saves a patch (§4) instead of stacking fixup commits.

## 3. Commit messages

- One-liners only, Conventional Commits style: `feat: ...`, `fix: ...`,
  `chore: ...` (types as needed; short imperative subject, no body).
- The agent suggests messages when a unit is ready to land; the human writes
  them.

## 4. Patches for fixes under test

- When testing reveals a fix that logically belongs to an earlier commit, save
  it as a patch under `patches/` (name: `<topic>.patch`; gitignored — transient
  tooling, not project history) so the human can apply it to the introducing
  commit via rebase/amend rather than losing it in the working tree.
- Produce patches with `git format-patch` / `git diff` against the relevant
  commit or the working tree.

## 5. Every feature ships with tests

- Every new feature includes tests in the same unit of work.
- The agent runs tests before declaring a unit ready: at minimum
  `go test ./...`, plus targeted `-run` / `-bench` for the new code.
- Tests must run without hardware (no camera, no ONNX `.so`): dependencies live
  behind interfaces with pure-Go fakes (PLAN.md §7).

## 6. PR descriptions

- The agent drafts PR descriptions on request; the human posts them. Format
  (keep minimal; extend only when the stack needs it):

  ```markdown
  ## Summary
  <1–3 lines: what and why>

  ## Changes
  - <one bullet per commit in the stack, in order>

  ## Test
  <exact commands + expected outcome>

  ## Notes
  <open questions / follow-ups / position in the stack>
  ```

- After the first real PR lands, codify the drafting workflow as a skill.
