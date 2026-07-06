# git-gpg-sendmail

A sendmail-compatible mailer for `git send-email` that signs messages with
GnuPG and submits them over SMTP — without a mail client. The original message,
including the patch, is preserved (content unchanged; line endings normalized
to CRLF per RFC 3156).

## Why

Free-software projects often want both `git send-email` patches *and* OpenPGP
signed mail. `git send-email` preserves patches but cannot sign; mail clients
can sign but mangle whitespace/MIME and break patches. `git-gpg-sendmail`
connects the two: Git generates the message, GnuPG signs it, SMTP delivers it.

## Requirements

- **GnuPG** (`gpg`) — the only external program; used for signing and for
  decrypting the SMTP password.
- To build from source: **Go** (standard library only — no third-party modules).

## Install

```bash
go install github.com/mfilippov/git-gpg-sendmail/cmd/git-gpg-sendmail@latest
```

Or build from a checkout:

```bash
go build ./cmd/git-gpg-sendmail
```

## Configure

`git-gpg-sendmail` reads `~/.config/git-gpg-sendmail/config.json` by default.
Override the location with the `GGS_CONFIG` environment variable.

`config.json`:

```json
{
  "smtp": {
    "host": "smtp.example.org",
    "port": 587,
    "username": "alice@example.org",
    "password_file": "~/.config/git-gpg-sendmail/smtp-password.gpg",
    "starttls": true
  },
  "openpgp": {
    "executable": "gpg",
    "homedir": "~/.gnupg",
    "key": "0123456789ABCDEF"
  }
}
```

`openpgp.key` is the identifier of your signing key — a fingerprint
(recommended), long key ID, or email. Find yours with:

```bash
gpg --list-secret-keys --keyid-format=long
```

### Store the SMTP password (encrypted)

The password is never stored in plaintext. Encrypt it to your signing key,
reading it from the terminal so it never touches an environment variable:

```bash
umask 077
mkdir -p ~/.config/git-gpg-sendmail
IFS= read -rsp 'SMTP password: ' pw; echo
IFS= read -rsp 'Confirm:      ' pw2; echo
[ "$pw" = "$pw2" ] || { echo 'passwords do not match' >&2; exit 1; }
printf '%s' "$pw" \
  | gpg --armor --encrypt --recipient 0123456789ABCDEF \
  > ~/.config/git-gpg-sendmail/smtp-password.gpg
unset pw pw2
```

Because `git-gpg-sendmail` signs the message **before** decrypting the
password, `gpg-agent` is already unlocked — so you typically unlock your key
only once per run.

## Use with git send-email

Tell `git send-email` to use it (git ≥ 2.39):

```bash
git config sendemail.sendmailCmd 'git-gpg-sendmail'
```

Then send patches as usual:

```bash
git send-email *.patch
```

For older git, point the SMTP server at the binary instead:

```bash
git send-email --smtp-server="$(command -v git-gpg-sendmail)" *.patch
```

`git-gpg-sendmail` implements the traditional sendmail interface, so anything
that speaks sendmail can drive it.

## How it works

For each message it reads the RFC 5322 bytes, separates the envelope headers
from the content, signs the content verbatim with `gpg --detach-sign`, wraps it
in an RFC 3156 `multipart/signed` body, decrypts the SMTP password, and submits
via SMTP (STARTTLS always verified; AUTH only over TLS). The `micalg` parameter
is read back from the signature rather than assumed.

## Security

- Secrets live only in a GPG-encrypted file — no plaintext, no environment
  variable.
- STARTTLS certificates are always verified.
- The original message content is preserved (line endings normalized to CRLF per RFC 3156).

> **Windows:** use a native `gpg.exe` (e.g. Gpg4win, or
> `C:\ProgramData\gnupg\bin\gpg.exe`), not the MSYS/Git-Bash `gpg`. Set
> `openpgp.executable` accordingly, or ensure native gpg precedes Git's
> `usr\bin` on PATH.

## Development

```bash
go build ./...
go test ./...
# integration tests exercise real gpg (each run spins up a throwaway key):
go test -tags=integration ./...
```

On Windows where the `gpg` on PATH is the MSYS build, point the tests at native
gpg:

```bash
GGS_GPG='C:\ProgramData\gnupg\bin\gpg.exe' go test -tags=integration ./...
```

Design: [`docs/Design.md`](docs/Design.md) ·
Plan: [`docs/ImplementationPlan.md`](docs/ImplementationPlan.md)

## License

Apache 2.0 — see [LICENSE](LICENSE).
