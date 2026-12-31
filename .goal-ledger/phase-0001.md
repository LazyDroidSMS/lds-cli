# phase-0001 — Fail closed on --certificate and LDS_CERTIFICATE in client and login (L-03)

- Status: done
- Owner: executor
- Depends on: none
- Goal: Ensure `--certificate` / `LDS_CERTIFICATE` never silently allows cleartext HTTP or skips pin verification against system-CA-trusted certificates.
- Done when: `newClient` rejects `http://` when a certificate pin is set and infers `https://` when scheme is omitted with a pin (and handles IP:port/path cleanly), `app.trust` always validates an explicit `--certificate` against the actual peer leaf certificate even when system-trusted, and unit tests verify zero cleartext leakage and strict pin matching.
- Pattern to follow: `client.go:165-248`, `client.go:297-327`, `phones.go:55-96`, `phones_test.go:1-120`

## Context
- L-03 has two bypasses in `client.go` / `phones.go`:
  1. *HTTP downgrade bypass:* In `newClient(l login)` (`client.go:165-190`), when `l.Address` has no scheme, `net.SplitHostPort(text)` fails if a path is attached (e.g. `192.168.1.50:9444/admin`), and an IP on a non-`443`/`444` port infers `http://`. Worse, even when `l.Certificate != ""` (from `--certificate` or `LDS_CERTIFICATE`), `newClient` allows `http://` and attaches `VerifyConnection` to `tls.Config` which `net/http` never calls on `http://` — sending the admin key in cleartext! Also `strange()` returns `"", nil` on `http://` before `trust()` checks `a.certificate`.
     - Fix in `newClient(l login)`:
       - When `l.Address` has no `"://"`: if `l.Certificate != ""`, infer `"https://" + text` (never downgrade a pinned address to `http://`). Otherwise, split host:port on the portion before any `'/'` so `192.168.1.50:9444/admin` sees port `9444` and infers `https://` properly.
       - After parsing `address`: if `l.Certificate != ""` and `address.Scheme != "https"`, return a clear error (e.g. `errors.New("a certificate fingerprint needs https://, not http://")`) before building any HTTP client.
       - In `app.login` (`phones.go`): when `a.certificate != ""`, set `l.Certificate = a.certificate` (or validate `a.certificate` with `readFingerprint` and pass it into `newClient(l)` / check scheme) BEFORE calling `a.trust(l)` so `lds login --certificate <fp> http://...` fails immediately without sending any request, and `lds login --certificate <fp> 192.168.1.50:9001` infers `https://` rather than `http://`.
  2. *System-CA bypass at login:* In `client.go:231-248` (`strange()`) and `client.go:297-327` (`trust()`), `strange()` only records `found` when `verify(state, host) != nil`. So if a server (or MITM proxy) presents a system-trusted certificate, `strange()` returns `"", nil` and `trust()` returns `"", nil` without checking or saving `a.certificate`!
     - Fix: probe the peer leaf fingerprint unconditionally (e.g., `c.probe()` returning `(leafFingerprint string, systemTrusted bool, err error)` or keeping `strange()` for untrusted while `trust()` always checks the actual peer leaf when `a.certificate != ""`). When `a.certificate != ""`:
       - Reject non-HTTPS with the same clear error.
       - Validate `a.certificate` with `readFingerprint(a.certificate)` first.
       - Always compare `showFingerprint(wanted)` against the server's presented leaf fingerprint (even when `systemTrusted == true`). If they differ, return the mismatch error (`"the phone shows another certificate, with the fingerprint\n" + leaf`); if they match, return `leaf` so the pin is actually saved!
       - When `a.certificate == ""`, preserve existing behavior: if `systemTrusted`, return `"", nil`; otherwise compare with `l.Certificate` or prompt via `a.agree(...)`.
- Follow `CONTRIBUTING.md`: Go stdlib + `golang.org/x/term` only; keep error messages in the repo's plain-English style; run `gofmt`.
- Planner answer (escalation 1): Approved — drop `|| verify(state, host) == nil` from `trusted()` in `client.go` so whenever a certificate pin is set (whether via `--certificate`, `LDS_CERTIFICATE`, or a saved login), only that pinned leaf certificate is accepted (matching `README.md`). Update the comment on `trusted()` accordingly and add a unit test verifying a wrong `LDS_CERTIFICATE` against a system-trusted server is refused with zero requests sent.

## Scope
- In: `client.go`, `phones.go`, `phones_test.go`, `main_test.go`
- Out: `main.go`, `keys.go`, `webhooks.go`, `stats.go`, `README.md`

## Sub-tasks
1. [done] Update `newClient` in `client.go` so (a) scheme inference splits host:port before any `/` and always infers `https://` when `l.Certificate != ""`, and (b) explicit `http://` with `l.Certificate != ""` returns an error immediately without constructing an HTTP client — done when: `newClient(login{Address: "http://127.0.0.1:9001", Certificate: fp})` returns an error and `newClient(login{Address: "192.168.1.50:9444/admin"})` produces `https://192.168.1.50:9444`.
2. [done] Update `strange()` / peer-cert probing in `client.go` and `app.trust` / `app.login` in `client.go` and `phones.go` so `lds login --certificate <fp>` fails closed on `http://`, infers `https://` on scheme-less addresses, validates `<fp>`, and verifies `<fp>` against the server's presented leaf certificate even if the cert is trusted by system CAs (and saves the pin on match) — done when: a mismatched `--certificate` fails even when `verify` succeeds, and a matching `--certificate` returns and saves the normalized fingerprint.
3. [done] Add Go unit tests in `phones_test.go` (and/or `main_test.go`) verifying: (a) `LDS_CERTIFICATE` with `http://` fails and makes zero HTTP requests to a local `httptest.NewServer`; (b) `lds login --certificate <fp> http://...` fails and makes zero HTTP requests; (c) scheme-less `192.168.1.50:9444/admin` resolves to `https://192.168.1.50:9444`; (d) `lds login --certificate <wrong-fp>` against a TLS server fails even when the cert is system-trusted (test the helper/probe logic directly if OS trust roots cannot be injected in unit tests, plus end-to-end against `httptest.NewTLSServer` for both wrong and right `--certificate`) — done when: `go test ./...` passes with all new tests green.
4. [done] Tighten `trusted()` in `client.go` to accept only the pinned certificate (drop `|| verify(state, host) == nil`), update its comment, and add a unit test in `phones_test.go` confirming a wrong `LDS_CERTIFICATE` (and saved pin mismatch) against a system-trusted server is refused with zero admin-key requests sent — done when: `gofmt -l .`, `go vet ./...`, and `go test -v ./...` pass.

## Verify
```sh
test -z "$(gofmt -l .)" && go vet ./... && go test -v ./...
```

## Escalate when
- Existing tests in `main_test.go` or `phones_test.go` intentionally pass `http://` together with a certificate pin → stop, set `Status: needs-human — reason: existing test conflicts with pin-requires-https`
- `go test ./...` fails on an unrelated test → stop, set `Status: needs-human — reason: <exact failure>`

## Log
- (append-only, one line per event)
- sub-task 1: newClient splits host:port before "/", infers https:// with a pin, and refuses http:// with a pin
- sub-task 2: strange() became probe() (leaf fingerprint + whether the computer trusts it); trust() compares --certificate with the leaf in every case and returns it on a match; login() puts --certificate into the login before the first newClient
- sub-task 3: added TestAddressesWithCertificate, TestCertificateNeedsHTTPS, TestCertificateThatEverybodyTrusts, TestCertificateOfItsOwn in phones_test.go; a test-only authority is injected with x509.SetFallbackRoots, so the system-trusted case runs end to end
- escalated: trusted() still lets a system-trusted certificate replace the pin after login; not changed, because no sub-task covers it and its comment documents it as intended
- planner: approved dropping system-CA fallback from trusted() (added sub-task 4) and re-delegated phase-0001
- sub-task 4: trusted() accepts only the pinned leaf (host parameter gone, comment updated); added TestOnlyTheComparedCertificate for LDS_CERTIFICATE and a saved pin

## Evidence
- (append-only: command → observed result)
- sub-task 1: temporary test, `go test -run TestZZ -v .` → http://127.0.0.1:9001 with pin: "a certificate fingerprint needs https://, not http://"; 192.168.1.50:9444/admin → https://192.168.1.50:9444; 192.168.1.50:9001 with pin → https://192.168.1.50:9001; `go test ./...` → ok
- sub-task 2: `go vet ./... && go test ./...` → ok; TestCertificateThatEverybodyTrusts: probe() says trusted, wrong --certificate → "another certificate", right one is saved normalized
- sub-task 3: `go test -count=2 -race ./...` → ok; the new tests on c2cfeb8 (with a probe() shim around strange()) → all four FAIL
- Verify: `test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -v ./...` → exit 0, 29 tests PASS
- blocker: temporary test, `lds status` with a wrong LDS_CERTIFICATE against a system-trusted server → err=<nil>, key sent 1 time; with `|| verify(state, host) == nil` temporarily removed → refused, key sent 0 times, all existing tests still ok (reverted)
- sub-task 4: TestOnlyTheComparedCertificate before the fix → FAIL (want an error, got <nil>); after it → PASS, 0 requests of any kind with a wrong LDS_CERTIFICATE or a wrong saved pin; `go test -count=3 -race -shuffle=on ./...` → ok
- Verify: `test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 -v ./...` → exit 0, 30 tests PASS; `go build -o /tmp/lds-verify .` → ok
