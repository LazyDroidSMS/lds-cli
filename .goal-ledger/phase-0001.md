# phase-0001 — Config fallback, terminal BiDi/table sanitizer, Access & URL parsing hardening (L-01, L-04)

- Status: done
- Owner: executor
- Depends on: none
- Goal: Eliminate the silent `.` config-dir fallback (L-01) and close terminal sanitizer, Access detection, and URL userinfo hardening gaps (L-04).
- Done when: `configFile()` returns an error instead of falling back to `.` when `os.UserConfigDir()` fails, `newClient()` rejects URLs with `address.User != nil`, `behindAccess()` checks 3xx status and parses the `Location` host (`cloudflareaccess.com` or `*.cloudflareaccess.com`), `plain` strips Unicode BiDi override/isolate runes while leaving `--json` raw output untouched, untrusted fields in table/prompt output sanitize `\r`/`\n`/`\t`, and unit tests cover every fix.
- Pattern to follow: `client.go:57-70`, `client.go:164-195`, `client.go:265-285`, `main.go:105-125`, `main_test.go`

## Context
- L-01: `configFile()` (`client.go:60-66`) currently falls back to `dir = "."` if `os.UserConfigDir()` fails, which could silently drop plaintext `login.json` into `./lds/login.json` or follow a `./lds` symlink. Change `configFile()` to return `(string, error)` (or check when `a.config == ""` before reading/writing saved phones, so commands using `LDS_URL` or `help`/`version` still work even if `UserConfigDir` fails!).
- L-04:
  1. `plain` writer (`main.go:109-119`): currently filters C0/DEL/C1 bytes but leaves Unicode BiDi override/isolate runes (`U+202A`–`U+202E`, `U+2066`–`U+2069`, plus `U+200E`/`U+200F`/`U+061C` if helpful — definitely `U+202A`–`U+202E` and `U+2066`–`U+2069`) intact, and wraps `a.out` even when `--json` (`a.raw`) writes raw JSON bytes (mutating valid UTF-8 sequences containing `0x80`–`0x9f` continuation bytes! Wait: inspect `plain.Write` carefully — UTF-8 multibyte chars have continuation bytes `0x80..0xBF`, so check how `plain` handles UTF-8 vs C1!). Ensure `plain` decodes UTF-8 properly (never corrupting valid multi-byte UTF-8!), strips C0 (except `\n`/`\t`), DEL, C1 (`U+0080`–`U+009F`), and BiDi overrides/isolates (`U+202A`–`U+202E`, `U+2066`–`U+2069`), AND let `a.raw()` write unmutated JSON bytes (or bypass `plain` for `--json` raw output). Also sanitize `\r`/`\n`/`\t` to spaces in untrusted phone-returned strings before writing them into `tabwriter` rows or `confirm()` prompts (via a small `cell(s string) string` helper).
  2. `behindAccess(response *http.Response)` (`client.go:270-279`): only inspect `Location` when `response.StatusCode >= 300 && response.StatusCode < 400`, parse `Location` with `url.Parse`, and verify `host := strings.ToLower(u.Hostname())` equals `"cloudflareaccess.com"` or ends with `".cloudflareaccess.com"` (not a raw `strings.Contains`).
  3. `newClient(l login)` (`client.go:164-188`): reject `address.User != nil` with a clear error (e.g. `"the address can't have a user name or password"`) instead of silently stripping `user@`.
- Follow `CONTRIBUTING.md`: Go stdlib + `golang.org/x/term` only; keep plain-English error messages; run `gofmt`.

## Scope
- In: `client.go`, `main.go`, `phones.go`, `keys.go`, `webhooks.go`, `stats.go`, `main_test.go`, `phones_test.go`
- Out: `.github/`, `README.md`, `scripts/`

## Sub-tasks
1. [done] Update `configFile()` in `client.go` (and its callers in `main.go`/`phones.go`) to return an error instead of falling back to `"."` when `os.UserConfigDir()` fails (while still letting `LDS_URL`, `help`, and `version` work without a config dir) — done when: unit test verifies `configFile()` fails closed rather than returning `./lds/login.json`.
2. [done] Harden `newClient` and `behindAccess` in `client.go`: reject `address.User != nil`, and in `behindAccess` require 3xx status + parsed `Location` hostname matching `cloudflareaccess.com` or `*.cloudflareaccess.com` — done when: unit tests verify `http://192.168.1.50:9001@evil.example` is rejected and a non-3xx or spoofed-path `Location: https://evil.example/cloudflareaccess.com` does not trigger Access detection.
3. [done] Harden `plain` and table/prompt cell sanitization in `main.go` (and `keys.go`/`webhooks.go`/`stats.go`/`phones.go` where untrusted server fields enter `tabwriter` or `confirm`): strip BiDi overrides/isolates (`U+202A`–`U+202E`, `U+2066`–`U+2069`) and C1 (`U+0080`–`U+009F`) on UTF-8 runes without corrupting valid UTF-8 or `--json` output, and sanitize `\r`/`\n`/`\t` in table/prompt cells — done when: `gofmt`, `go vet`, and `go test -count=1 -race -v ./...` pass with tests covering BiDi, UTF-8 preservation, `--json`, and table cells.

## Verify
```sh
test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -race -v ./...
```

## Escalate when
- Existing `TestPlain` or JSON tests contradict preserving raw UTF-8/JSON bytes → stop, set `Status: needs-human — reason: existing TestPlain expectation conflict`

## Log
- (append-only, one line per event)
- sub-task 1: configFile() returns (string, error); new app.saved() looks the file up only when a command needs saved phones, so LDS_URL, help and version work without a config folder
- sub-task 2: newClient rejects address.User; behindAccess needs a 3xx and a Location host of cloudflareaccess.com or below it
- sub-task 3: plain also drops BiDi overrides/isolates; cell() cleans phone texts in all tables and every confirm(); --json bypasses plain. First test run failed only on two wrong expectations in the new TestCells (padding, line count), corrected

## Evidence
- (append-only: command → observed result)
- sub-task 1: `go test -count=1 -race -v -run TestNoConfigFolder .` → PASS; `go vet ./... && go test -count=1 -race ./...` → ok
- sub-task 2: `go test -count=1 -race -v -run 'TestAddressWithUser|TestBehindAccess|TestCloudflare' .` → all PASS; `go vet ./... && go test -count=1 -race ./...` → ok
- sub-task 3: `go test -count=1 -race -v ./...` → 38 top-level tests PASS; in a temp copy, disabling cell() fails TestDirection and TestCells, and disabling the --json bypass fails TestJSONStaysTheSame
- Verify: `test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -race -v ./...` → exit 0, 38 top-level tests PASS, 0 FAIL
