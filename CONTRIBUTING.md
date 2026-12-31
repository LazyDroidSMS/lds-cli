# Contributing

Bug reports, fixes and ideas are welcome. Open an [issue](https://github.com/LazyDroidSMS/lds-cli/issues) before you start
on something big.

## Build

You need only [Go](https://go.dev):

```sh
gofmt -l . && go vet ./... && go test ./... && go build -o lds .
```

CI also runs `staticcheck` and `govulncheck` on Linux, using the Go version in `go.mod` (its `toolchain` line). When a new Go
standard library vulnerability is published and `govulncheck` fails, bump `toolchain` in `go.mod`.

| File | What is in it |
| --- | --- |
| `main.go` | The commands, and most of what they do |
| `phones.go` | Login, logout, names, and which phone is in use |
| `client.go` | The file with the saved phones, requests, certificates, and the answers of the API |
| `keys.go`, `webhooks.go`, `stats.go` | The commands of the same name |

## Rules

- **The API belongs to the app.** It's described in the app's
  [docs/admin-api.md](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin-api.md). Read only the fields you
  need, and leave the checks of values to the phone. If a command needs something new from the app, it has to say so on a phone
  that is too old, with the help of `features`.
- **Same words as [`ldh`](https://github.com/LazyDroidHost/ldh-cli)**, its sibling for LazyDroidHost. `login`, `phones`, `use`,
  `--phone` and so on work the same in both.
- **Only Go's standard library**, and `golang.org/x/term` to hide what is typed.
- **Secrets never show up** on the screen, in arguments or in error messages. The only exception is a new one, which the phone
  shows once.
- **A key never goes to the wrong phone:** it follows no redirect, and goes to no certificate that nobody has checked. A question
  before removing something names the phone.
- **Scripts use it.** Don't rename commands, options, variables or the files of a release. What isn't the result goes to stderr.
- The commands are listed in three places: `usage` and `run` in `main.go`, and `README.md`.
- Try new commands against the app on an emulator, and say in the pull request what you tested.

## Releases (maintainers)

Push a version tag, such as `v0.1.0-beta.1`, or `v0.1.0` for a full release. The workflow builds the program for all
computers and publishes the files with their checksums. The versions are apart from those of the app.

## License

By contributing, you agree that your contributions are licensed under the project's [BSD 3-Clause License](LICENSE).
