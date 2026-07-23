# git-gpg-sendmail

Sign `git send-email` patches with OpenPGP/MIME (RFC 3156) — without
letting anything re-wrap them.

`git-gpg-sendmail` implements the traditional Unix sendmail interface
and is configured as the sendmail program of `git send-email`: git
generates the message, this tool wraps it into a `multipart/signed`
entity with a detached GnuPG signature and submits it to your SMTP
relay. The patch bytes are preserved exactly (modulo the CRLF
canonicalization RFC 3156 requires), so the result both verifies with
`gpg --verify` and applies cleanly with `git am`.

> **Status: design stage.** The complete specification is in
> [docs/Design.md](docs/Design.md); implementation has not started yet.

## Why

Mail clients that can sign PGP/MIME re-encode and re-wrap message
bodies, corrupting patches; `git send-email` preserves patches
perfectly but cannot sign. This tool splits the work: git builds the
message, GnuPG signs it, the tool only assembles MIME and talks SMTP.

The signature survives mailing-list transit (verified empirically
against GNU Mailman). Web archives strip signature parts, so
archive-based tooling (`b4`, patchwork, lore) cannot verify — the tool
serves reviewers who verify the mail they received; for archive-side
attestation use [patatt](https://github.com/mricon/patatt) instead.

## Requirements

- GnuPG **2.1+** — `gpg` with a working `gpg-agent`/pinentry
- git **≥ 2.33** recommended (`sendemail.sendmailCmd`); older git
  works via an absolute-path `--smtp-server`
- Go — only to build; the result is a single static binary with zero
  third-party dependencies

## Install

```bash
go install github.com/mfilippov/git-gpg-sendmail/cmd/git-gpg-sendmail@latest
```

Prebuilt binaries for Linux, macOS, and Windows will ship with
releases.

## Setup

1. Point git at the tool and pin the transfer encoding (required — the
   tool refuses content that is not quoted-printable or base64, see
   [Transport Robustness](docs/Design.md#transport-robustness)):

   ```bash
   git config sendemail.sendmailCmd git-gpg-sendmail
   git config sendemail.transferEncoding quoted-printable
   ```

2. Create the configuration —
   `~/.config/git-gpg-sendmail/config.json` on Linux (see
   [Configuration](docs/Design.md#configuration) for macOS/Windows
   paths, defaults, and multiple identities via `GGS_CONFIG`):

   ```json
   {
     "smtp": {
       "host": "smtp.example.org",
       "port": 587,
       "username": "alice@example.org",
       "password_file": "~/.config/git-gpg-sendmail/smtp-password.gpg",
       "tls": "starttls"
     },
     "openpgp": {
       "key": "0123456789ABCDEF"
     }
   }
   ```

   `openpgp.key` is your signing key (fingerprint recommended). On
   Windows also set `openpgp.executable` to the absolute path of the
   intended `gpg.exe` — Git for Windows' bundled MSYS2 gpg shadows
   Gpg4win on `PATH`.

3. Create the encrypted SMTP password file — no plaintext secrets,
   ever ([Credential Storage](docs/Design.md#credential-storage) has
   the full recipes, including PowerShell):

   ```bash
   umask 077
   mkdir -p ~/.config/git-gpg-sendmail
   IFS= read -rsp 'SMTP password: ' pw; echo
   printf '%s' "$pw" \
     | gpg --armor --encrypt --recipient 0123456789ABCDEF \
     > ~/.config/git-gpg-sendmail/smtp-password.gpg
   unset pw
   ```

## Usage

```bash
git send-email *.patch
```

Pre-flight a whole series without sending anything (real signatures,
every check exercised, zero submissions):

```bash
git send-email --smtp-server-option=--dry-run *.patch
```

Debug an SMTP rejection:

```bash
git send-email --smtp-server-option=--verbose *.patch
```

Every error is reported on stderr with its remedy when known; see the
[CLI contract](docs/Design.md#command-line-interface) for the full
flag list.

## Limitations

- Only the patch content and its `Content-*` headers are signed; outer
  headers (`From`, `Subject`, `Date`, …) are not covered by an
  RFC 3156 detached signature — verify identity by the signing key.
- `git send-email --attach` (composite MIME) is rejected, not signed.
- Sign only — no encryption, no S/MIME, no DKIM.
- SMTP AUTH: PLAIN and LOGIN over mandatory TLS; no OAuth (use an app
  password).

See [Non-goals](docs/Design.md#non-goals) for rationale.

## License

[Apache 2.0](LICENSE)
