# GOAL — Fix Low security findings & CI hardening in lds-cli

## Goal
- Goal ID: 20261231-cli-low-fixes
- Outcome: Fix all actionable Low security findings (L-01, L-04, L-05) in `lds-cli` — fail closed instead of `.` config fallback, harden terminal BiDi/table/JSON sanitization and Access/URL parsing, and harden CI/release workflows — with unit tests.
- Done when: Both phases pass their checks, `test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -race ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify` passes cleanly, and all GitHub workflows pin Actions to commit SHAs.
- Goal status: completed
- Goal status meaning: drafting | approved | executing | blocked-on-human | in-review | awaiting-acceptance | completed | abandoned
- Last completed phase: phase-0002

## Execution
- Execution mode: delegated
- Planner tier: Gemini Neon (High)
- Executor tier: Claude Code (opus, effort high) via herdr-subagent
- Full verification: test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -race ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify

## Git
- Repository: yes
- Strategy: isolated-branch
- Starting branch: main
- Work branch: goal/20261231-cli-low-fixes
- Baseline commit: 305a0704220d6b6bbf572f56c8bbcafb3069d4d2
- Starting upstream at start: origin/main@305a0704220d6b6bbf572f56c8bbcafb3069d4d2
- Work upstream at start: none

## Phases
- [done] phase-0001 — Config fallback, terminal BiDi/table sanitizer, Access & URL parsing hardening (L-01, L-04)
- [done] phase-0002 — CLI CI & release workflow hardening (L-05)

## Handoff
- Current position: completed
- Next role: planner
- Next action: none
- Last verified evidence: Gate D full verification passed (gofmt, go vet, go test -count=1 -race, go build, staticcheck@v0.8.2 -checks=inherit,-ST1005, govulncheck@v1.11.0, both workflows SHA-pinned, validate_goal_ledger.py clean)
- Blockers: none

## Review
- Reviewed by: Gemini Neon (High)
- Verification result: PASS — gofmt clean, go vet, go test -count=1 -race (38 tests PASS), go build, staticcheck@v0.8.2 clean, govulncheck@v1.11.0 (0 vulnerabilities), both GitHub workflows SHA-pinned, zero personal/homelab leaks
- Diff reviewed: 305a0704220d6b6bbf572f56c8bbcafb3069d4d2..HEAD (read in full across phases 1-2; 13 files, all within declared phase scopes)
- Findings: none

## Log
- created ledger with 2 phases
- Gates A-C approved by user; created isolated branch goal/20261231-cli-low-fixes from main (305a0704220d6b6bbf572f56c8bbcafb3069d4d2)
- delegated phase-0001 to Claude Code (opus, high) via herdr-subagent
- phase-0001 done: L-01 and L-04 fixed with tests; Verify passed
- planner accepted phase-0001 and delegated phase-0002 to Claude Code (opus, high) via herdr-subagent
- phase-0002 needs-human: govulncheck fails on go1.26.0, the version go.mod gives CI
- planner resolved phase-0002 blocker (approved adding `toolchain go1.27.5` to `go.mod`) and resumed sub-low-cli-p2
- phase-0002 done: Actions pinned, Go 1.27.5 set through go.mod, staticcheck and govulncheck added to CI; Verify passed
- Gate D review passed; squashed onto baseline 305a0704220d6b6bbf572f56c8bbcafb3069d4d2 and marked completed per user end-to-end approval
