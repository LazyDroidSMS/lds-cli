# phase-0002 — CLI CI & release workflow hardening (L-05)

- Status: done
- Owner: executor
- Depends on: none
- Goal: Pin GitHub Actions to commit SHAs, pin Go version to `go.mod`, and add `staticcheck` and `govulncheck` to CI in `lds-cli` (L-05).
- Done when: Both `.github/workflows/ci.yml` and `.github/workflows/release.yml` pin all `uses:` Actions to 40-char commit SHAs and use `go-version-file: go.mod`, `ci.yml` runs `staticcheck` and `govulncheck` on Linux, and `gofmt`, `go vet`, `go test`, and `go build` pass cleanly.
- Pattern to follow: `.github/workflows/ci.yml`, `.github/workflows/release.yml`

## Context
- Exact verified commit SHAs (resolved 2026-12-31 from GitHub):
  - `actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7`
  - `actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7`
- L-05 fixes:
  1. Replace `go-version: stable` with `go-version-file: go.mod` in both `ci.yml` and `release.yml`.
  2. Pin `actions/checkout` and `actions/setup-go` to the exact SHAs above in both `ci.yml` and `release.yml`.
  3. In `ci.yml` (on Linux, inside the `test` job or a separate step guarded by `if: runner.os == 'Linux'`): run `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 -checks=inherit,-ST1005 ./...` and `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` (exact verified versions; `-ST1005` excludes false positives on proper-noun error messages like `"Cloudflare answers..."`).
  4. Note: if running `staticcheck` or `govulncheck` locally reports any warning in `*.go`, escalate rather than editing Go source files out of scope!
  5. Planner answer: Option (a) — add `toolchain go1.27.5` to `go.mod` (keeping `go 1.26.0` as the minimum language version) so `go-version-file: go.mod` pins CI and releases to patched Go 1.27.5 where `govulncheck` passes with 0 vulnerabilities.

## Scope
- In: `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `go.mod`
- Out: `*.go`, `go.sum`, `README.md`, `scripts/`

## Sub-tasks
1. [done] Update `.github/workflows/ci.yml` and `.github/workflows/release.yml` to pin `actions/checkout` and `actions/setup-go` to their 40-char commit SHAs and replace `go-version: stable` with `go-version-file: go.mod` — done when: zero unpinned `uses:` tags or `go-version: stable` remain in `.github/workflows/*.yml`.
2. [done] Add `toolchain go1.27.5` to `go.mod`, add `staticcheck` and `govulncheck` checks to `.github/workflows/ci.yml` (running on Linux), and run them locally plus the full Verify command to confirm they pass — done when: both tools and Verify exit 0 and the workflow YAML is valid.

## Verify
```sh
python3 -c "import glob, re, sys; files = sorted(glob.glob('.github/workflows/*.yml')); bad = [(f, l.strip()) for f in files for l in open(f) if 'uses:' in l and not re.search(r'@[0-9a-f]{40}\b', l)]; print('checked', len(files), 'workflows'); sys.exit('\n'.join(map(str, bad)) if bad else 0)" && test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -race ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify
```

## Escalate when
- `staticcheck` or `govulncheck` reports a finding in `*.go` (which is outside `Scope: In`) or fails to build on the `go.mod` Go version → stop, set `Status: needs-human — reason: <exact tool output>`

## Log
- (append-only, one line per event)
- sub-task 1: pinned checkout and setup-go to the given SHAs and switched to go-version-file in ci.yml and release.yml
- sub-task 2: added the Linux staticcheck and govulncheck step to ci.yml
- sub-task 2 blocked: govulncheck passes on local go1.27.5 but fails on go1.26.0, the version CI would install from go.mod; escalated
- planner answer: approved option (a) — added go.mod to Scope: In for adding `toolchain go1.27.5` (keeping `go 1.26.0`), returned phase-0002 and sub-task 2 to [todo], and resumed sub-low-cli-p2
- sub-task 2: added `toolchain go1.27.5` to go.mod; staticcheck, govulncheck and Verify pass

## Evidence
- (append-only: command → observed result)
- `git ls-remote` for actions/checkout and actions/setup-go → tag v7 equals the pinned SHA for both
- Verify's SHA check (python3) → `checked 2 workflows`, exit 0; `grep 'uses:|go-version'` → no unpinned uses, no `go-version: stable`
- Ruby YAML parse of both workflows → valid
- staticcheck v0.8.2 `-checks=inherit,-ST1005 ./...` → exit 0 on go1.27.5 and go1.26.0
- govulncheck v1.11.0 `./...` → go1.27.5: exit 0, no vulnerabilities; go1.26.12: exit 0, no vulnerabilities; go1.26.0: exit 1, "Your code is affected by 30 vulnerabilities from the Go standard library"
- setup-go README at the pinned SHA, line 25 → uses the `toolchain` directive in go.mod if present, otherwise the `go` directive
- gofmt, `go vet ./...`, `go test -count=1 -race ./...`, `go build` on go1.27.5 (run in parallel, not as the literal Verify line) → all exit 0
- `GOTOOLCHAIN=go1.26.0+auto go version` with the new go.mod → go1.27.5, so the toolchain line takes effect; `go mod tidy -diff` → no changes
- staticcheck v0.8.2 and govulncheck v1.11.0 run with `GOTOOLCHAIN=go1.26.0+auto` → both exit 0, "No vulnerabilities found."
- Ruby YAML parse of both workflows → valid
- the exact `## Verify` command → `checked 2 workflows`, tests ok, exit 0
