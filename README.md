<p align="center"><img src="brand/lds-logo.svg" alt="" width="120"></p>

<h1 align="center">lds</h1>

**Manage your [LazyDroidSMS](https://github.com/LazyDroidSMS/lazy-droid-sms) phones from the command line.** See how they
are doing, start and stop them, create API keys, add webhooks, change settings, and update the app.

> **In development.** It needs LazyDroidSMS 1.5.0 or newer on the phone.

It doesn't send or read texts. For that, use the [API](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/api.md)
or [LDS Companion](https://github.com/LazyDroidSMS/lds-companion).

## Install

`lds` is one file. Download it from the [Releases page](https://github.com/LazyDroidSMS/lds-cli/releases):

| Computer | File |
| --- | --- |
| Mac with an Apple chip | `lds-macos-arm64` |
| Mac with an Intel chip | `lds-macos-amd64` |
| Linux | `lds-linux-amd64`, or `lds-linux-arm64` for a Raspberry Pi and the like |
| Windows | `lds-windows-amd64.exe` |

On macOS and Linux, allow it to run, and put it where your shell finds it:

```sh
chmod +x lds-macos-arm64
sudo mv lds-macos-arm64 /usr/local/bin/lds
```

If macOS says that it can't check the program, run `xattr -d com.apple.quarantine /usr/local/bin/lds` once.

To update, replace the file. Your logins stay.

From version 0.1.0-beta.5 on, you can check that a file was built from this repository, with
[GitHub's own program](https://cli.github.com): `gh attestation verify lds-macos-arm64 -R LazyDroidSMS/lds-cli`.

## Connect

First, turn on **Connect → Admin page** in the app, and create an admin key there. The app's
[admin guide](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin.md) has the steps, also for a phone that
you want to reach from anywhere.

```sh
lds login http://192.168.1.50:9001
lds status
```

If LazyDroidSMS was installed before version 1.8.0, the port is usually 8088. The app shows the address.

`lds login` asks for the key, and saves it in a file that only your user can read.

> **An admin key is worth as much as the whole inbox of the phone.** Whoever has it can create an API key that reads every
> text. To only look, a read-only key is enough, see [In a script](#in-a-script).

- **If the phone uses HTTPS with a certificate of its own**, the address is `https://192.168.1.50:9444`. `lds` then shows the
  certificate's fingerprint. Compare it with the one in the app, under **Connect → Admin page → Certificate**, or up to
  version 1.5.0 under **Connect → Server → Certificate**. After that, `lds` sends the key only to a phone with this certificate.
- **If Cloudflare Access is in front of the phone**, `lds` notices it and asks for a service token too. The app's guide says
  [how to make one](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin.md#protect-it-with-cloudflare-access).
  Each phone can have its own. To enter another one later, for example because it has expired: `lds login --access attic`.
- **If macOS says "no route to host"** although the phone is there, it keeps `lds` out of the local network. Allow the program
  that you use `lds` in, under **System Settings → Privacy & Security → Local Network**. Apple's own Terminal doesn't need that.

## Several phones

Give each phone a name when you connect to it. The newest one is in use: all commands are for that phone, until you
choose another one.

```sh
lds login attic http://192.168.1.50:9001
lds login office https://sms-admin.example.com
lds phones
lds use attic
lds --phone office status
```

- `--phone` is only for this one command. The phone in use stays the same.
- A phone without a name goes by its address, such as `192.168.1.50:9001`. To give it a name:
  `lds rename 192.168.1.50:9001 attic`.
- If the key or the certificate of a phone has changed, run `lds login attic`. `lds login attic <address>` is for a new address.
- `lds logout` forgets the phone in use, and `lds logout attic` that one.
- Before `lds` removes or replaces something, it asks, and says on which phone.

## Commands

| Command | What it does |
| --- | --- |
| `lds phones` | Shows the phones you are connected to, and which one is in use |
| `lds use attic` | Chooses the phone that the commands are for |
| `lds rename attic cellar` | Gives a phone another name |
| `lds status` | Shows how the phone is doing, and what needs attention |
| `lds stop`, `lds start` | Stops and starts the server. While it's stopped, no app can send or read texts, but the phone still answers `lds` |
| `lds stats` | Shows texts sent, received and failed. Add `--range week` or `month` for more than 24 hours |
| `lds keys` | Shows the API keys |
| `lds add-key billing send` | Creates an API key and shows it once. The permissions are `send`, `read`, `events`, `webhooks` and `send:shortcode`. Without any, it's `send` and `read` |
| `lds set-key billing enabled=off` | Switches a key off, or on again. `permissions=send,read` changes what it may do |
| `lds set-key billing countries=PH,US per-day=200` | Limits how much a key may send, so that a leaked one can't run up a big bill. There are `countries`, `max-parts` (SMS parts per text: a long text is sent in parts, and carriers charge for each), `per-minute` and `per-day`. `countries=all` and `per-day=off` take a limit away. Needs LazyDroidSMS 1.9.0 or newer |
| `lds renew-key billing` | Gives a key a new value, for example if somebody else has seen it |
| `lds remove-key billing` | Revokes a key, and deletes the webhooks it has added |
| `lds webhooks` | Shows the [webhooks](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/webhooks.md): the addresses that the phone tells about each text |
| `lds add-webhook https://example.com/sms received` | Adds one, and shows its secret once. The events are `received`, `sent`, `delivered` and `failed`. Without any, it's all |
| `lds set-webhook 1a2b enabled=off` | Switches a webhook off, or on again |
| `lds remove-webhook 1a2b` | Deletes a webhook |
| `lds settings` | Shows the [settings](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin-api.md#settings). `lds settings keep-messages-days=14 start-on-boot=on` changes them |
| `lds token` | Enters a new token for the Cloudflare Tunnel |
| `lds tunnel-log` | Shows the last lines that the tunnel has written |
| `lds backup` | Saves a backup in the folder that was chosen on the phone |
| `lds update` | Updates the app |

An API key is its name, or how it starts. A webhook is its address, or the start of its ID. `lds help` has the rest.

**Some things can only be done on the phone**, so that nobody can open further doors from far away: admin keys, who can reach
the admin page, certificates, and restoring a backup.

## In a script

- Set `LDS_URL` and `LDS_KEY` instead of a login. If the phone needs them, also `LDS_CERTIFICATE` with the fingerprint, and
  `LDS_ACCESS_ID` and `LDS_ACCESS_SECRET` for Cloudflare Access. They come before the saved phones.
- For a script that only looks, such as `lds status --json`, use a
  [read-only key](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin.md#a-key-that-can-only-read). It can't change
  anything, and needs a version of LazyDroidSMS newer than 1.9.0.
- With saved phones, name the phone, for example `lds --phone attic status`. Otherwise it's the one in use.
- Add `--json` to get the phone's answer as JSON, and `--yes` to answer the questions in advance.
- `add-key`, `renew-key` and `add-webhook` write only the new secret to the standard output:
  `key=$(lds add-key billing send)`.
- Never give a secret as an argument, because other programs could see it. `lds` asks for it, also from a pipe.
- If something goes wrong, the exit code is 1.

To write your own program, see the [admin API](https://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin-api.md).

## Contributing

Bug reports, fixes and ideas are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) says how to build it.

## License

[BSD 3-Clause](LICENSE) © Joseph Baking
