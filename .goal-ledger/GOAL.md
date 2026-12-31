# GOAL — Fix CLI certificate pinning bypasses (L-03)

## Goal
- Goal ID: 20261231-cli-certificate-pinning
- Outcome: Fix all three silent `--certificate` / `LDS_CERTIFICATE` bypasses in `lds-cli` (L-03) so certificate pins always fail closed on `http://`, on system-CA-trusted certificates at `login`, and when passed to non-`login` commands.
- Done when: Both phases are done with unit tests covering every bypass case, and `test -z "$(gofmt -l .)" && go vet ./... && go test ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify` passes cleanly.
- Goal status: completed
- Goal status meaning: drafting | approved | executing | blocked-on-human | in-review | awaiting-acceptance | completed | abandoned
- Last completed phase: phase-0002

## Execution
- Execution mode: delegated
- Planner tier: Gemini Neon (High)
- Executor tier: Claude Code (opus, effort high) via herdr-subagent
- Full verification: test -z "$(gofmt -l .)" && go vet ./... && go test ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify

## Git
- Repository: yes
- Strategy: isolated-branch
- Starting branch: main
- Work branch: goal/20261231-cli-certificate-pinning
- Baseline commit: c2cfeb8b96e5587b7c7fc5b14a20808251658e0f
- Starting upstream at start: origin/main@c2cfeb8b96e5587b7c7fc5b14a20808251658e0f
- Work upstream at start: none

## Phases
- [done] phase-0001 — Fail closed on --certificate and LDS_CERTIFICATE in client and login (L-03)
- [done] phase-0002 — Reject --certificate and --access on non-login commands (L-03)

## Handoff
- Current position: completed
- Next role: planner
- Next action: none
- Last verified evidence: test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -race -v ./... && go build → PASS (31 tests, 0 failed)
- Blockers: none

## Review
- Reviewed by: Gemini Neon (High) (planner)
- Verification result: PASS — gofmt clean, go vet clean, go test -count=1 -race -v ./... PASS (31 tests), go build clean, validate_goal_ledger.py valid
- Diff reviewed: c2cfeb8b96e5587b7c7fc5b14a20808251658e0f..HEAD read in full across both phases (5 non-ledger files, zero scope drift)
- Findings: none blocking; note executor commits include Goal-ID in the commit message above a blank line before Co-Authored-By (all commits match Goal-ID in body, clean linear history)

## Log
- created ledger with 2 phases
- Gates A-C approved by user; created isolated branch goal/20261231-cli-certificate-pinning from main (c2cfeb8b96e5587b7c7fc5b14a20808251658e0f)
- delegated phase-0001 to Claude Code (opus, high) via herdr-subagent
- phase-0001 blocked: sub-tasks 1-3 done and Verify passes; planner to decide whether trusted() may accept only the pin
- planner resolved phase-0001 escalation (approved strict pinning in trusted(), added sub-task 4), amended phase-0002 to reject empty --certificate "", and re-delegated phase-0001
- phase-0001 done: strict pinning in newClient, login and trusted(), with 5 new tests
- planner accepted phase-0001 and delegated phase-0002 to Claude Code (opus, high) via herdr-subagent
- phase-0002 done: --certificate and --access only go with login, and an empty --certificate is refused, with 1 new test
- planner Gate D review passed: full verification clean, zero scope drift, set Goal status awaiting-acceptance
- user accepted goal and chose squash; soft-reset to baseline c2cfeb8b96e5587b7c7fc5b14a20808251658e0f and squashed into one completed commit retaining .goal-ledger/
