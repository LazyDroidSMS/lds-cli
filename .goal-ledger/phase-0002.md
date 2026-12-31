# phase-0002 — Reject --certificate and --access on non-login commands (L-03)

- Status: done
- Owner: executor
- Depends on: phase-0001
- Goal: Stop silently ignoring `--certificate` and `--access` when passed to commands other than `login`.
- Done when: `main.go` rejects `--certificate` and `--access` on every command except `login` with a clear error message matching existing flag-mismatch errors, and unit tests verify both rejection on non-`login` commands and acceptance on `login`.
- Pattern to follow: `main.go:206-211`, `main_test.go` (existing flag-mismatch tests)

## Context
- L-03 part 3: `main.go:209-211` already rejects `--header`, `--secret`, and `--insecure` on every command except `add-webhook`, and rejects `--phone` on offline commands except `logout`/`help`. However, `--certificate` and `--access` are silently ignored on commands other than `login` (e.g. `lds --certificate <fp> status` runs without applying the flag!).
- Fix in `main.go`: right after line 211 (`if name != "add-webhook" && ...`), add:
  ```go
  if name != "login" && (a.certificate != "" || a.access) {
      return fmt.Errorf("--certificate and --access only go with \"login\". See lds help")
  }
  ```
  (Note: `LDS_CERTIFICATE` env var for `connect()` is read from `a.env("LDS_CERTIFICATE")`, not `a.certificate`, so scripted commands using `LDS_URL` + `LDS_CERTIFICATE` keep working cleanly!)
- Verify `main_test.go` for existing error-wording conventions.

## Scope
- In: `main.go`, `main_test.go`
- Out: `client.go`, `phones.go`, `keys.go`, `webhooks.go`, `stats.go`, `README.md`

## Sub-tasks
1. [done] Add the `name != "login" && (a.certificate != "" || a.access)` guard in `main.go` right after the `add-webhook` flag guard (around line 211), and reject an explicitly empty `--certificate ""` value (mirroring `--phone ""`'s `flag.Func` check in `main.go`) so an unset variable in a script never silently drops pinning — done when: passing `--certificate` or `--access` to any command other than `login`, or passing `--certificate ""`, returns a clear error before executing the command.
2. [done] Add unit tests in `main_test.go` verifying `--certificate` and `--access` are rejected on non-`login` commands (such as `status`, `phones`, `keys`), `--certificate ""` is rejected, and `LDS_URL` + `LDS_CERTIFICATE` and `lds login --certificate` / `lds login --access` continue working — done when: `gofmt -l .`, `go vet ./...`, `go test ./...`, and `go build` all pass.

## Verify
```sh
test -z "$(gofmt -l .)" && go vet ./... && go test -v ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify
```

## Escalate when
- Any existing test passes `--certificate` or `--access` to a non-`login` command → stop, set `Status: needs-human — reason: existing test uses --certificate/--access outside login`

## Log
- (append-only, one line per event)
- sub-task 1: added the login-only guard after the add-webhook guard in main.go, and made --certificate a flags.Func that refuses an empty value, like --phone
- sub-task 2: added TestOptionsOfLogin in main_test.go: 11 other commands refuse both options before and after the command, with a saved phone and with LDS_URL; an empty --certificate is refused, also for login; LDS_CERTIFICATE, login --certificate and login --access still work

## Evidence
- (append-only: command → observed result)
- sub-task 1: built program: `lds --certificate AB status` and `lds phones --access` → "--certificate and --access only go with "login". See lds help"; `lds --certificate= status` → "invalid value "" for flag -certificate: the fingerprint is missing. See lds help"
- sub-task 2: `go test -run TestOptionsOfLogin .` with main.go from 5cc8161 → FAIL (want an error, got <nil>); with the fix → PASS, no key and no request sent, saved file unchanged; `go test -count=3 -race -shuffle=on ./...` → ok
- Verify: `test -z "$(gofmt -l .)" && go vet ./... && go test -v ./... && go build -o /tmp/lds-verify . && rm -f /tmp/lds-verify` → exit 0, 31 tests PASS
