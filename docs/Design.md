# git-gpg-sendmail

## Overview

`git-gpg-sendmail` is a small command-line utility implementing the
traditional Unix **sendmail** interface, meant to be configured as the
sendmail program of `git send-email`: git executes it, pipes the
RFC 5322 message to stdin, and passes the recipients as argv. The tool

1. reads the message from stdin,
2. produces an RFC 3156 OpenPGP/MIME detached signature via `gpg`,
3. submits the resulting `multipart/signed` message to a configured
   SMTP relay.

The original message — patches included — is preserved byte for byte,
except that line endings are canonicalized to CRLF as RFC 3156
requires.

---

## Motivation

Some projects require both `git send-email` patches and OpenPGP-signed
mail. The two are hard to combine: git preserves patches perfectly but
cannot sign PGP/MIME; mail clients sign but re-wrap and re-encode
content, breaking patches. Here git generates the message, GnuPG
signs, this tool assembles and submits.

Scope, established empirically on gnupg-devel traffic (June–July
2026): GNU Mailman list transit preserves the signature (rewrites only
unsigned outer headers, adds no footer); web archives destroy it —
pipermail scrubs the signature part, so nothing fetched from an
archive can verify, including through `b4`, patchwork, and lore-style
tooling. The tool serves reviewers who verify the *received mail*
(MUA, or `gpg --verify` on the raw message); archive-side attestation
belongs to patatt (`X-Developer-Signature`).

Upstreaming into git: evaluated, rejected.
`Documentation/SubmittingPatches` discourages PGP-signed patches
(naming `multipart/signed` as the only acceptable form of one); the
sole public request (git list, June 2022) drew no maintainer response.
`sendemail.sendmailCmd` is also the only clean seam: a
`sendemail-validate` hook can add a header (patatt's route) but cannot
restructure into `multipart/signed` — git regenerates the headers it
controls after the hook runs.

---

## Goals

- Preserve the original message body and Git-generated patches; the
  only transform is RFC 3156 CRLF canonicalization.
- Produce RFC 3156 compliant multipart/signed messages.
- Refuse to send a message whose signature could be invalidated in
  transit (see Transport Robustness).
- Support standard `git send-email` workflows (with
  `transferEncoding=quoted-printable` configured).
- No Git or GnuPG modifications, no background service.
- Single static executable; Go standard library only (zero third-party
  dependencies).
- Never require secrets in plaintext configuration files.

---

## Non-goals

- Encrypting the message body — sign only.
- S/MIME or DKIM signing — OpenPGP only.
- Editing or transforming message content — only the multipart/signed
  envelope is assembled (modulo CRLF canonicalization).
- Signing composite content — input whose inner entity is itself
  `multipart/*` or `message/*` (e.g. `git send-email --attach`) is
  rejected, not signed (see Transport Robustness).
- Protected headers — duplicating `From`/`Subject`/`Date` into the
  signed part (Thunderbird's `protected-headers="v1"`) would close the
  unsigned-outer-header gap (see What the signature covers) but
  requires synthesizing content, which byte preservation forbids; a
  candidate extension, deliberately absent from v1.
- Verifiability from web archives — archives scrub the signature part
  (see Motivation); no sender-side tool can change that.
- Receiving or relaying mail (mail client / MTA).

---

## Processing Pipeline

stdin carries the RFC 5322 message, argv the recipients:

1. Load and strictly validate configuration.
2. Read message and recipients; validate envelope addresses.
3. Split headers/body; relocate `Content-*` headers.
4. CRLF-canonicalize the content to be signed.
5. Validate transport safety (declared QP/base64 + byte checks, else
   error).
6. `gpg --detach-sign` (unlocks gpg-agent).
7. Assemble `multipart/signed`.
8. Decrypt `password_file`; submit to the SMTP relay.

---

## Git Integration

Recommended setup (git ≥ 2.33, which introduced
`sendemail.sendmailCmd`):

```bash
git config sendemail.sendmailCmd git-gpg-sendmail
git config sendemail.transferEncoding quoted-printable
```

The second line is required in practice: the tool never re-encodes and
refuses input that is not QP or base64 (see Transport Robustness).

Older git: point `--smtp-server` at the binary. Git treats the value
as a sendmail-like program only when it is an absolute path (per its
`file_name_is_absolute` wrapper: leading slash on POSIX; on Windows —
MSYS2 perl — drive-letter paths like `C:\...` also qualify); a bare or
relative name is treated as an SMTP host name:

```bash
git send-email --smtp-server=/usr/local/bin/git-gpg-sendmail *.patch
```

`sendemail.smtpServerOption` / `--smtp-server-option` values are
*prepended* by git to the tool's argv. A value left over from an
msmtp/sendmail setup (e.g. `-a work`) fails every send with an
unknown-flag error — hence that error names this key as the likely
source. It is also the sanctioned route for passing `--dry-run`
through the full git pipeline (the recommended series pre-flight — see
Transport Robustness).

---

## Command-line Interface

Example git invocation: `git-gpg-sendmail -i recipient@example.org`

Flags:

- `-i` — accepted, ignored. Input is always read to EOF; a lone `.`
  line never terminates it.
- `-f <address>` — envelope sender; git passes it when
  `sendemail.envelopeSender` is configured.
- `--dry-run` — every step except SMTP submission; assembled message
  to stdout. The signature is *real* (signing pinentry may fire; the
  agent cache is warmed). The password file is not decrypted and no
  AUTH is performed — no pinentry for it, but also no credential
  check. The configuration must still be fully valid, `smtp` section
  included.
- `--help`, `--version` — usage / build version (see Distribution) to
  stdout, exit 0. Git never passes them, but the `smtpServerOption`
  route can deliver them by accident — so these success paths also
  drain stdin (see Error Handling).
- `--verbose` (or env `GGS_DEBUG=1`) — the SMTP dialogue, verbatim,
  to stderr, AUTH payloads redacted (see SMTP Submission for the tap
  point that makes it verbatim). "Last server reply" alone cannot
  diagnose client-side causes: the PLAIN-vs-LOGIN choice, EHLO-name
  filtering, a TLS-mode/port mismatch that presents as a silent
  stall. Replaces git's `--smtp-debug`.

Any other flag is an error naming `sendemail.smtpServerOption` as the
likely source (see Git Integration) — silently ignoring a sendmail
option could change delivery semantics. `-t` (recipients from headers)
is deliberately rejected. Flags are recognized only until the first
non-flag argument; it and everything after it are recipients (the
SMTP envelope `RCPT TO` list), and the flag errors note that flags
must precede the first recipient. The stop rule is a defense, not a
convenience: recipients are untrusted (see below), git always places
them after its own `-i`, and a parser that recognized flag-shaped
strings anywhere in argv would let a hostile `Cc:` trailer shaped
like `--help` or `--dry-run` exit 0 with nothing transmitted — git
would count the patch as sent. Behind the stop rule such a string is
a recipient and fails address validation loudly. An empty recipient
list is an error, not a silent no-op.

Envelope sender (`MAIL FROM`): the `-f` value if present, else the
`From` header address. The header is unfolded first (`net/mail`'s
parser does not unfold); exactly one mailbox is required — a
multi-mailbox `From` (legal per RFC 5322 §3.6.2), group syntax, or an
unparsable value is a hard error naming `-f`/`sendemail.envelopeSender`
as the remedy. Reference parser: `net/mail.ParseAddress`, not
`ParseAddressList` (which would silently pick the first mailbox).

Every envelope address — argv recipients, `-f`, the From-derived
sender — must parse with `net/mail.ParseAddress`; the addr-spec must
round-trip exactly and be printable 7-bit ASCII only (0x21–0x7E),
rejecting whitespace, `<`, `>`, control characters, Unicode whitespace
look-alikes, and un-negotiated SMTPUTF8 envelopes (which `net/mail`
accepts per RFC 6532). Deliberately rejected: RFC 5321-legal quoted
local parts (`"john smith"@example.org` — vanishingly rare in patch
workflows, and the whitespace ban is load-bearing for the injection
defense) and domain-less local parts (`--to=root`, passed through
verbatim by git) — a fully qualified address is always required, and
the error says so. The parsed addr-spec, never the raw argv string,
goes to `MAIL FROM`/`RCPT TO`: the transport splices addresses into
`MAIL FROM:<%s>`/`RCPT TO:<%s>` verbatim, so
`a@example.org> AUTH=<>` would inject ESMTP parameters — and
recipients are untrusted input (`git send-email` harvests them from
`Cc:` trailers inside patch files, which may come from third parties).

Contract: stdin — the message; stdout — nothing (`--dry-run`,
`--help`, `--version` excepted); stderr — all diagnostics, every error
with its remedy when known, SMTP failures with the server's last reply
code and text (git's own reporting here is minimal — see Error
Handling). Exit 0 on success, non-zero on failure.

---

## Message Processing

`git send-email` output is always unsigned — there is no existing
signature to detect or skip.

### Header/body split

- Separator: the first empty line, under both LF and CRLF
  conventions — the split runs *before* CRLF canonicalization, and git
  pipes LF-only messages on every platform (Git for Windows runs
  send-email under MSYS2 perl — no CRLF translation). No separator, or
  empty stdin: hard error before signing.
- All `Content-*` headers (`Content-Type`,
  `Content-Transfer-Encoding`, `Content-Disposition`, …) move to the
  signed inner part. Moving only `Content-Type` would be a bug: git
  also emits `Content-Transfer-Encoding`, without which the inner part
  is misinterpreted.
- Field names match ASCII case-insensitively (RFC 5322);
  `content-type:` is relocated byte for byte too. The splitter is
  hand-rolled: textproto's canonicalizing parser cannot relocate
  verbatim.
- Every other header (`From`, `To`, `Subject`, `Date`, `Message-ID`,
  …) stays outer — except `Bcc:`/`Resent-Bcc:`: hard error (written to
  the wire it would disclose blind-carbon recipients). git never emits
  it (bcc travels only as argv recipients), so only manual piping hits
  this; the error says to pass those recipients as arguments instead.
- `MIME-Version: 1.0` is outer; added if absent (git always adds it —
  the fallback covers manual piping).
- Input with no `Content-*` headers splits cleanly, then fails the
  transfer-encoding check (see Transport Robustness).
- Folded headers (RFC 5322 §2.2.3) are recognized when locating header
  ends; relocated slices are copied verbatim, folding included.

### Critical Design Rule

The signed content (the MIME entity that becomes part 1) is preserved
exactly, except line endings are canonicalized to CRLF. Mandatory:
RFC 3156 / RFC 2049 require the signed content in canonical (CRLF)
form, and SMTP transmits DATA with CRLF — signing anything else yields
a signature that does not verify after transport.

Canonicalization, exact and idempotent:

- every LF not preceded by CR becomes CRLF; existing CRLF stays
  untouched. (A naive `ReplaceAll("\n", "\r\n")` corrupts already-CRLF
  input into CR CR LF — invisible to `gpg --verify`, which runs after
  the corruption; only `git am` at the receiver fails.)
- a bare CR not followed by LF is a hard error — illegal in SMTP DATA
  and mangled in transit.
- applying the transform twice equals applying it once, so
  already-canonical input (a manually piped `.eml`) passes unchanged.

It runs immediately after the split, so the transport-safety checks
operate on the exact canonical bytes to be signed.

The signed byte range is exact at both edges: from the first relocated
`Content-*` header line to the last byte of the canonicalized body —
including the body's final CRLF when present, without one when not.
The CRLF preceding each boundary delimiter is emitted by the assembler
as part of the delimiter (RFC 2046 §5.1.1 attaches it to the boundary,
not the preceding part) and is never part of the signed bytes. Reusing
the body's final CRLF as the delimiter's leading CRLF would make every
conformant verifier extract part 1 minus its final line ending —
silently breaking verification on essentially every git patch (they
end with a newline).

Never done: decoding to text, re-wrapping, re-folding headers,
altering patch content. Data is sliced, not re-serialized; header
relocation only *recognizes* header boundaries (folded lines included)
to decide which slice goes where.

---

## Transport Robustness

A detached signature covers exact bytes; mail transport is not
byte-transparent. Three hazards silently invalidate signatures in
transit (RFC 3156 §3): **8bit content** (an intermediate MTA may
re-encode it), **trailing whitespace** (some MTAs strip it; patch
context lines contain it routinely), and **lines beginning with
`From `** (mbox-style quoting).

The fix is signing content that is already 7-bit clean and
whitespace-protected — hence `transferEncoding=quoted-printable` in
the recommended setup: git produces the QP encoding, the tool signs
the received bytes unchanged. QP covers the first two hazards but
**not** the third — QP leaves a line-initial `From ` unencoded, and
git's encoder does not apply RFC 3156's recommended hex-escape. base64
covers all three: its alphabet cannot produce a `From ` line.

The tool never re-encodes (see Critical Design Rule). Instead, three
hard preconditions, all checked before signing:

1. The inner part must declare `Content-Transfer-Encoding:
   quoted-printable` or `base64`. Anything else — `8bit`, `7bit`,
   `binary`, or missing — is an error whose message includes the fix:

   ```
   git config sendemail.transferEncoding quoted-printable
   ```

   Checked first: a composite inner `Content-Type` (`multipart/*`,
   `message/*` — e.g. `--attach` output) is a separate hard error
   *without* that remedy. RFC 2045 §6.4 forbids QP/base64 on
   composites, so the precondition can never be legally satisfied —
   and git's `apply_transfer_encoding` has no multipart guard, so
   following the remedy would make git emit the forbidden combination,
   which would pass every byte check and be signed as a nonconforming
   message. The error states `--attach` input is unsupported.

2. A QP body must not contain a line beginning with `From ` — a
   deterministic byte check on the exact content to be signed. The
   error recommends `transferEncoding=base64` for such a series.
   (base64 bodies need no scan.)

3. The exact bytes must actually have the declared properties:

   - no byte ≥ 0x80, no NUL, no C0 control except TAB (CR/LF are
     policed by canonicalization) — RFC 2045 §2.7 excludes NULs from
     7bit data, valid QP/base64 contains no raw controls, and a relay
     or milter may strip or reject them;
   - no SP/TAB before a line ending, nor as the very last byte of
     content lacking a final line ending — on the wire the boundary
     delimiter adds its own leading CRLF (RFC 2046 §5.1.1), turning
     that byte into trailing whitespace;
   - no overlong lines: encoded body lines ≤ 76 characters excluding
     the line ending (RFC 2045 §§6.7–6.8), and no line anywhere in the
     signed bytes over 998 octets (RFC 5321 §4.5.3.1.6) — a relay may
     fold or reject longer lines, and folding inside the signed part
     breaks the signature.

   RFC 3156 §3 makes the first two properties normative on the bytes,
   not the label; the line limits follow from RFC 2045 and RFC 5321.
   Conformant QP/base64, git's included (it wraps at 76), always
   passes; these checks fire only on manually piped input whose
   declared encoding is already invalid. The outer header block is
   checked against the 998-octet limit too — not signature-relevant,
   but an overlong header draws a hard rejection at DATA time; git
   folds the headers it generates.

The `Content-Transfer-Encoding` value comparison: unfold, strip
surrounding whitespace and any trailing RFC 5322 comment, compare
ASCII case-insensitively (`Quoted-Printable` is valid, RFC 2045 §6.1).
More than one `Content-Transfer-Encoding` field in the inner part is
an error.

Why error instead of warn:

- A broken signature is discovered by the *recipient* — the worst
  failure mode — and a warning buried in `git send-email` output is
  easily missed.
- 8BITMIME would not save an 8bit body: even if negotiated, it covers
  only the first hop — a downstream 7-bit hop may still re-encode
  (RFC 6152 permits it) — and this transport never volunteers the
  `BODY` parameter at all (see SMTP Submission). Against a relay
  without 8BITMIME, sending 8bit as-is would itself be the protocol
  violation.
- A plain-ASCII `7bit` body *may* happen to be safe, but accepting it
  after a content scan would make acceptance depend on ordinary patch
  content — trailing whitespace in context lines is routine, so series
  would fail unpredictably ("it worked yesterday"). The `From `-line
  check differs in kind: it fires only on the rare literal line, and
  the error names the remedy.
- The precondition-1 error occurs once, at setup, with a one-line fix.
  The `From `-line check can fire mid-series on a fully valid setup:
  git stops at the failing patch; already-sent patches stay sent.
  Recovery is subtler than "resend the rest": mixed encodings are
  harmless to `git am`/`b4`/patchwork, but a fresh `git send-email`
  run threads the remainder under its *own* first message (git seeds
  `In-Reply-To` from message 1 of each run), splitting the series for
  threading-aware consumers. The complete recipe, included in the
  error message: identify the failing patch from git's output, then
  resend only the remainder with
  `git send-email --in-reply-to='<Message-ID of the original first
  message>' --transfer-encoding=base64 000k-*.patch …` — and do not
  re-run the original command, which would duplicate already-sent
  patches.
- The abort is fully preventable — the check is deterministic on bytes
  that exist before anything is sent. Pre-flight the whole series with
  `git send-email --smtp-server-option=--dry-run …` (zero submissions;
  exercises every precondition on the exact assembled bytes); the
  precondition-2 error recommends this for next time. A
  `sendemail-validate` hook grepping for line-initial `From ` is a
  coarser alternative (it sees pre-encoding bytes) that git runs over
  the entire series before the first send.

There is deliberately no override flag in v1.

QP is transparent to the receiving side: `git am` (via
`git mailinfo`), `b4`, and patchwork decode the transfer encoding
before applying — the maintainer applies the original bytes
losslessly. Git's own `transferEncoding=auto` already switches to QP
for overlong lines.

---

## MIME Assembly

Input:

```
Content-Type: text/plain; charset=UTF-8
Content-Transfer-Encoding: quoted-printable

<patch>
```

Output:

```
Content-Type: multipart/signed;
 protocol="application/pgp-signature";
 micalg=pgp-sha256;
 boundary="boundary"

--boundary
Content-Type: text/plain; charset=UTF-8
Content-Transfer-Encoding: quoted-printable

<patch>

--boundary
Content-Type: application/pgp-signature

(signature)

--boundary--
```

Part 1's headers follow the boundary line immediately: a blank line
there would terminate an (empty) header block and demote the
`Content-*` headers into body text. The CRLF preceding each boundary
delimiter is emitted by the assembler, never taken from the signed
content (see Critical Design Rule).

The assembler applies the same idempotent CRLF canonicalization
(bare-CR hard error included) to the outer header block, to all
framing it emits, and to the armored signature (GnuPG's armor writer
emits LF on non-Windows platforms). Safe: the RFC 3156 signature
covers part 1, not the armor bytes, and armor decoding is
line-ending-agnostic. `Message.Raw` is therefore CRLF throughout by
construction; the byte-for-byte relocation guarantee is modulo this
transform, and only the part-1 canonicalization is signature-relevant.
Do not rely on `net/textproto`'s DotWriter to fix bare LFs on the
wire: `--dry-run` output and `Message.Raw` would differ from the
transmitted bytes, and a bare CR would pass through undetected.

The `micalg` parameter reflects the hash actually used, taken from
gpg's `SIG_CREATED` status line (see OpenPGP Backend); never
hardcoded.

The `boundary` is 32 lowercase-hex characters from 16 CSPRNG bytes —
128 bits of entropy, so collision with message content is practically
impossible; the entropy is the actual guarantee. The shape is pinned
deliberately: RFC 2046 §5.1.1 constrains the parameter (≤ 70
characters, restricted alphabet, no trailing space) — a naive
"maximize entropy" choice (hex of 48 bytes = 96 chars) would produce a
syntactically illegal `Content-Type` a strict verifying MUA may refuse
to parse. The assembler nevertheless scans defensively and regenerates
the boundary if it occurs in either encapsulated part — the signed
content or the armored signature, both available at selection time
since signing precedes assembly (RFC 2046 requires the delimiter
absent from every part).

### What the signature covers

Only part 1 — the patch content plus its relocated `Content-*`
headers. The outer RFC 5322 headers (`From`, `To`, `Subject`, `Date`,
`Message-ID`, `In-Reply-To`, …) are not covered by an RFC 3156
detached signature and remain mutable in transit — and threading tools
(`b4`, patchwork) order and attach series by exactly those unsigned
fields. A verifier must take the signer's identity from the signing
key, never from the unsigned `From`. The known mitigation — protected
headers (see Non-goals) — is deliberately not implemented: it would
synthesize content the sender never piped in.

---

## OpenPGP Backend

The GnuPG command-line tool (`gpg`) is the only external runtime
dependency, invoked for two purposes: **signing** the message and
**decrypting** the SMTP password (see Credential Storage) — credential
storage adds no new prerequisite.

```bash
gpg \
    --batch \
    --status-fd 2 \
    --local-user 0123456789ABCDEF \
    --armor \
    --detach-sign
```

`--local-user` selects the configured signing key (`openpgp.key`). In
`--batch` mode the passphrase comes from `gpg-agent`/`pinentry`, never
from the command line or an environment variable.

`--status-fd` provides machine-readable `[GNUPG:] …` status lines; the
`micalg` hash is read from `SIG_CREATED`, so no OpenPGP packet parsing
exists anywhere in the codebase. Status lines are exactly the lines
prefixed `[GNUPG:] `; the parser must tolerate their interleaving with
ordinary diagnostics on the shared stream. fd 2 is a choice, and the
right one: stdout carries the armored signature; a dedicated fd
(`--status-fd 3` + `os/exec` `ExtraFiles`) is unsupported on Windows;
temp files (`--status-file`, or `--output` freeing stdout for
`--status-fd 1`) add lifecycle for no gain; parsing `[GNUPG:] ` off
the shared stderr is exactly what git's own `gpg-interface.c` does
when signing commits.

`SIG_CREATED` reports the hash as a numeric OpenPGP algorithm ID in
its third field (RFC 4880 §9.4); a static table maps every ID gpg can
produce: 1 = MD5 → `pgp-md5`, 2 = SHA-1 → `pgp-sha1`,
3 = RIPEMD-160 → `pgp-ripemd160`, 8 = SHA-256 → `pgp-sha256`,
9 = SHA-384 → `pgp-sha384`, 10 = SHA-512 → `pgp-sha512`,
11 = SHA-224 → `pgp-sha224`, plus the forward-looking RFC 9580 SHA3
IDs no current GnuPG emits: 12 → `pgp-sha3-256`, 14 → `pgp-sha3-512`.
Defaults land on 8 (RSA) or 10 (EdDSA); gpg.conf `digest-algo` /
`personal-digest-preferences` make the others reachable. RFC 3156 §5
makes `micalg` mandatory, so three success-path deviations are hard
errors (do not send):

- gpg exits 0 without a `SIG_CREATED` line (GnuPG's DETAILS gives no
  contractual guarantee it appears);
- the hash ID is not in the table — a genuinely unknown algorithm for
  which no `micalg` can be formed; the error names the ID;
- more than one `SIG_CREATED` line. Reachable, not theoretical:
  `local-user` in gpg.conf *accumulates* with the configured
  `--local-user` — gpg deduplicates same-key entries, but a genuinely
  different key in gpg.conf makes gpg silently sign with both, and two
  possibly different hashes admit no single-hash `micalg`. The error
  points at `local-user` in gpg.conf. (`default-key` is safe:
  `--local-user` overrides it.)

Field calibration: `micalg` is not verification-load-bearing in
practice — verifiers take the hash from the signature packet itself (a
real Thunderbird message declaring `micalg=pgp-sha256` over an actual
SHA-512 signature verified cleanly). It is still derived exactly
(cheap, and RFC 3156 §5 demands it); the hard errors above exist
because in each case no correct value can be produced at all.

The gpg child inherits the full environment (`GPG_TTY`, `DISPLAY`,
`GNUPGHOME`, …): gpg's stdin carries the data being signed, so
pinentry must be reachable through the agent. Terminal pinentries
(`pinentry-tty`, `pinentry-curses`) need `GPG_TTY` exported; GUI ones
(Gpg4win, `pinentry-mac`) need no setup. On non-zero exit, gpg's
stderr is included in the error with the `[GNUPG:] ` lines filtered
out — "gpg: signing failed: No secret key", not machine noise. An
unreachable pinentry is the most common failure mode of gpg run from
inside another tool.

Reusing gpg buys: the existing trust database, smartcard support,
agent integration, no OpenPGP implementation in this codebase.

---

## SMTP Submission

Supported:

- STARTTLS (`tls: "starttls"`) — plaintext connect, then a
  **mandatory** upgrade: STARTTLS is issued unconditionally after
  EHLO, and the send hard-fails before `MAIL FROM` if the server does
  not advertise it or the handshake fails — with or without AUTH. The
  common idiom (upgrade only when the EHLO response advertises
  STARTTLS) is explicitly not acceptable: an on-path attacker strips
  STARTTLS from the EHLO response and keeps the session in plaintext,
  and on that path the certificate guarantee below never engages.
  After the server's 220 to STARTTLS the plaintext reader must hold
  zero buffered bytes: a buffered byte is data pipelined *before* the
  security upgrade — the STARTTLS plaintext-injection class — and
  aborts the session rather than being silently discarded.
- Implicit TLS (`tls: "implicit"`) — TLS from the first byte (SMTPS,
  typically port 465).
- The relay's certificate is always verified; no opt-out. "Verified" =
  chain validation plus hostname verification against `smtp.host`:
  both modes hand `tls.Client` a `tls.Config{ServerName: smtp.host}`
  (also yields correct SNI). `tls.Client`, unlike `tls.Dial`, does not
  derive `ServerName` from the connection — an empty `tls.Config`
  fails the handshake with an error that steers implementers toward
  `InsecureSkipVerify`, exactly the opt-out this design forbids.
- SMTP AUTH — enabled iff `username` is set. Mechanisms: PLAIN
  (RFC 4616) and LOGIN, both implemented in the transport (a dozen
  lines each; LOGIN is still required by some providers). Selection
  is deterministic: the `AUTH` parameter of the post-upgrade EHLO
  response, split on spaces and matched as whole tokens, ASCII
  case-insensitively (a substring test would mistake Gmail's
  `PLAIN-CLIENTTOKEN` for `PLAIN`) — use PLAIN if advertised, else
  LOGIN, else fail clearly. Defense-in-depth: the transport refuses to
  authenticate on a plaintext connection (unreachable with mandatory
  TLS).
- OAuth (XOAUTH2) is out of scope; providers that require it (e.g.
  Gmail) work with an app password.

Implementation: SMTP is spoken through `net/textproto` — the stdlib
layer `net/smtp` is itself built on. `net/smtp` was evaluated and
rejected for one load-bearing reason: `--verbose`. The dialogue
exists in plaintext only between the `*tls.Conn` and the
`textproto.Conn`, and `net/smtp` owns that seam privately — its
`StartTLS` rebuilds the `textproto.Conn` directly over the fresh
`*tls.Conn`, and success reply texts are read and discarded inside
the client — so the full dialogue is unobservable from outside, and
`--verbose` could only ever be a reconstruction. Speaking through
textproto puts the `--verbose` tap exactly on that seam in both TLS
modes (payload redaction during the AUTH exchange is driven by the
transport's state, not by pattern-matching) and leaves the transport
in control of every byte it sends. What stays stdlib is the protocol
mechanics: reply parsing, multiline replies included
(`textproto.ReadResponse`), and dot-stuffing (`textproto`'s
`DotWriter` — the same code `net/smtp.Client.Data` uses). What this
codebase owns is command sequencing only — greeting, EHLO parsing,
the mandatory STARTTLS upgrade, AUTH, MAIL/RCPT/DATA/QUIT — a small
deterministic sequence with no byte-level parsing in it, covered
scenario by scenario by the integration sinks (see Testing).
Composition: a `net.Dialer` dial, the per-operation deadline wrapper
below, `tls.Client` over it (immediately for implicit TLS; after the
STARTTLS 220 for starttls), the `--verbose` tap, then the
`textproto.Conn`. The transport stays swappable behind the
`Transport` interface.

Owning `MAIL FROM` means no volunteered parameters: the command is
`MAIL FROM:<addr-spec>` exactly. `BODY=8BITMIME` is never sent — the
content is 7-bit by precondition (see Transport Robustness) — and
` SMTPUTF8` is never sent — the envelope is pure ASCII by
validation — honoring the SHOULD NOT of RFC 6531 §3.4 that
`net/smtp` would have violated on this tool's behalf (it appends
both, without opt-out, whenever the server advertises them).

Transmission is the `DATA` command followed by `textproto`'s
`DotWriter`, which performs the mandatory RFC 5321 §4.5.2
dot-stuffing and emits the terminating
`<CRLF>.<CRLF>` — the DotWriter caveat in MIME Assembly forbids
*relying on it to repair bare LFs*, not bypassing it. Stuffing happens
after signing and is removed by the receiving server, so the signature
is unaffected; the duplicated leading dot is excluded from the
1000-octet line limit (RFC 5321 §4.5.3.1.6). `Message.Raw` and
`--dry-run` output legitimately differ from the wire bytes by exactly
this reversible stuffing.

Session teardown: on success *and* on any abort after the connection
is established, send `QUIT` and await the reply within the
per-operation timeout before closing — RFC 5321 §4.1.1.10 requires it
even after an error response; the RCPT-abort path (see Error Handling)
is "send QUIT instead of DATA". Dropped connections are logged as
premature closes and count against client reputation on anti-abuse
relays.

Timeouts: neither `net` nor `net/textproto` imposes any by default,
and a hung relay would hang `git send-email` indefinitely.
RFC 5321 §4.5.3.2 requires per-command
timeouts and rules out timing the whole transaction (a session
deadline would kill a large base64 series mid-`DATA` or be uselessly
long). So: 30-second dial timeout (`net.Dialer{Timeout: 30s}`), and
the `net.Conn` wrapped in a type whose `Read`/`Write` refresh
`SetDeadline` before every operation with a 2-minute per-operation
timeout — each command/reply gets a fresh window, and `DATA` upload
scales with size because every written buffer refreshes the deadline.
Two minutes sits at the bottom of the SHOULD-level minimums of
§4.5.3.2.1–.6 (2–10 minutes, written for store-and-forward relaying):
an interactive submission client is better served reporting a
two-minute-silent relay than waiting it out. Both values fixed in v1.

Structural cost: git invokes the sendmail program once per message, so
an N-patch series performs N dials, N TLS handshakes, N fresh AUTH
logins — connection reuse is impossible by construction, and git's
mitigations (`--batch-size`, `--relogin-delay`, session reuse) apply
only to its native SMTP path. Some providers throttle rapid re-logins
(Gmail transiently answers `454 4.7.0 Too many login attempts`); the
failure is server-reported, and recovery is the same
resend-the-remainder recipe as the precondition-2 abort, after a wait.
Accepted for v1 — msmtp users exercise the same pattern daily.

EHLO name: `smtp.hello` when set, else `os.Hostname()`, else an
address literal derived from the connection's own local address
(`conn.LocalAddr()`, per RFC 5321 §4.1.3, e.g. `[192.0.2.10]` or
`[IPv6:2001:db8::1]`) — truthful for free, where a hardcoded
`[127.0.0.1]`, or the `localhost` many clients default to, is
neither of the two forms RFC 5321 §2.3.5 permits and is rejected by
HELO-filtering servers. Authenticated submission rarely enforces HELO
checks; the config key exists for relays that do.

---

## Configuration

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
    "executable": "gpg",
    "key": "0123456789ABCDEF"
  }
}
```

`tls` is `"starttls"` or `"implicit"`. `smtp.host`, `tls`, and
`openpgp.key` are required. Omitting `username` disables SMTP AUTH;
`password_file` is required exactly when `username` is present.
Defaults: `port` 587 for starttls / 465 for implicit;
`openpgp.executable` `"gpg"`; optional `smtp.hello` overrides the EHLO
argument. Deliberately no `homedir` key: gpg's own default homedir
applies (`GNUPGHOME` if set, else `~/.gnupg` on Unix,
`%APPDATA%\gnupg` for native Windows builds) — to override, set
`GNUPGHOME`, which the gpg child inherits.

Parsing is strict: an unknown or misspelled key anywhere is a hard
error (`Decoder.DisallowUnknownFields`) — leniently, a misspelled
`executable` would silently reproduce the Windows PATH trap below, a
misspelled `port` would silently use the default, a misspelled
`username` would silently disable AUTH. Two gaps
`DisallowUnknownFields` cannot close: trailing content after the JSON
object is rejected explicitly (the loader requires `io.EOF` from a
second `Decode`); duplicate keys, which `encoding/json` resolves
last-wins without error, are accepted as a known limitation (closing
it needs a token-level pre-pass not worth its weight in v1). JSON
because `encoding/json` is stdlib — zero dependencies.

Default path: `os.UserConfigDir()` + `git-gpg-sendmail/config.json` —
Linux `$XDG_CONFIG_HOME/…` (`~/.config/…`), macOS
`~/Library/Application Support/…`, Windows `%AppData%\…`. The
`GGS_CONFIG` environment variable overrides the path and is the
mechanism for multiple identities (one config per identity):
`sendemail.sendmailCmd` is executed by the shell, so

```bash
git config sendemail.sendmailCmd \
    'GGS_CONFIG=~/.config/git-gpg-sendmail/work.json git-gpg-sendmail'
```

selects an identity per repository. (The pre-2.33 `--smtp-server` path
cannot pass environment variables or embed arguments — there, a small
wrapper script per identity is required.) `~` expansion in path
values — the `GGS_CONFIG` value included, so behavior never depends on
MSYS2's path-conversion heuristics — resolves against the user's home
on every platform. On Windows the robust form is a forward-slash
absolute path
(`GGS_CONFIG="C:/Users/me/AppData/Roaming/git-gpg-sendmail/work.json"`);
sendmailCmd runs under Git for Windows' MSYS2 `sh`, so the env-prefix
idiom works there too.

`openpgp.executable` is looked up via `PATH`. On Windows this is a
trap: Git for Windows prepends `/mingw64/bin:/usr/bin` to the spawned
program's `PATH`, and `/usr/bin` contains a bundled MSYS2 `gpg.exe`
whose homedir is `~/.gnupg` — it shadows a Gpg4win installation and
sees an empty keyring even though the keys are visible in Kleopatra.
Windows users should set `openpgp.executable` to the absolute path of
the intended gpg, e.g. `"C:/Program Files (x86)/GnuPG/bin/gpg.exe"`.

---

## Credential Storage

Secrets (the SMTP password) MUST NOT be stored in plaintext. The only
supported store is a **GPG-encrypted file**, decrypted with the same
`gpg` used for signing — no plaintext field, no environment variable,
no OS-keychain integration. Normally encrypted to the signing key (the
recommended setup below, not enforced: gpg picks the decryption key
from the ciphertext).

The decryption invocation, pinned down like the signing one:

```bash
gpg --batch --quiet --status-fd 2 --decrypt "$password_file"
```

The path is an argument (stdin is free here); plaintext from stdout,
diagnostics from stderr (same `[GNUPG:] ` filtering), non-zero exit is
a hard error. Differences from the signing call: `--quiet` suppresses
the "encrypted with …" chatter, and `--local-user` plays no role —
`openpgp.key` does not constrain which key decrypts.

The plaintext is the password verbatim, except one trailing newline
(`\n` or `\r\n`) is stripped — otherwise a file created with
`echo "pw" | gpg …` fails authentication in a way that is very hard to
debug.

In-memory: the password lives in a `[]byte` zeroed after the SMTP
session; the transport's own PLAIN and LOGIN consume it as bytes and
zero their encoding buffers likewise, so no un-zeroable `string` copy
exists (a residue the `net/smtp` `Auth` API would have forced).
Zeroization is best-effort hygiene; the no-plaintext goal is an
at-rest guarantee.

Passphrase prompts: `gpg-agent` caches per **keygrip**. A default key
has a signing primary and a separate encryption subkey — the first run
prompts twice (sign + decrypt), then both stay cached for the agent's
TTL; subsequent messages in a series prompt no further.

Creating the password file (encrypt to the signing key). The password
is read silently from the terminal — never an environment variable, so
it cannot leak into shell history, process listings, or
`/proc/*/environ`:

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

Windows / PowerShell (`umask` is moot — the file is ciphertext, and
`%APPDATA%` is private to the user):

```powershell
$pw  = Read-Host -AsSecureString -Prompt 'SMTP password'
$pw2 = Read-Host -AsSecureString -Prompt 'Confirm'
$p1 = [System.Net.NetworkCredential]::new('', $pw).Password
$p2 = [System.Net.NetworkCredential]::new('', $pw2).Password
if ($p1 -cne $p2) { throw 'passwords do not match' }
New-Item -ItemType Directory -Force "$env:APPDATA\git-gpg-sendmail" | Out-Null
$p1 | & 'C:/Program Files (x86)/GnuPG/bin/gpg.exe' --armor --encrypt `
      --recipient 0123456789ABCDEF `
      --output "$env:APPDATA\git-gpg-sendmail\smtp-password.gpg"
Remove-Variable pw, pw2, p1, p2
```

(PowerShell appends one newline when piping to a native command —
exactly the one the loader strips.)

`0123456789ABCDEF` is a placeholder for your signing key — the same
key as `openpgp.key`: a fingerprint (recommended; see
`gpg --list-secret-keys --keyid-format=long`), a long key ID, or an
email/user ID. Encrypting to your own key keeps one identity and one
passphrase; an unrelated key also works but means a second passphrase.

One prerequisite the recipe assumes: the `--recipient` key must have
an encryption-capable subkey whose *secret* half lives on the sending
machine. A sign-only key (`gpg --quick-generate-key <uid> ed25519
sign` — a deliberate choice precisely among git-signing users) fails
already at setup with gpg's terse "unusable public key"; an
offline-primary provisioning that copied only the signing subkey's
secret material fails *later*, at send time, with "No secret key"
(encrypting needs only the public half, so setup succeeds silently).
Remedy: `gpg --quick-add-key <fpr> cv25519 encr`, or encrypt to a
different key.

The signing passphrase itself is handled by `gpg-agent`/`pinentry`
(which may cache in the OS keychain, e.g. `pinentry-mac`); no signing
secret ever passes through `git-gpg-sendmail`.

---

## Internal Packages

```
cmd/
    git-gpg-sendmail/   flag parsing (-i, -f, --dry-run, --verbose,
                        --help/--version, unknown-flag rejection),
                        stdin draining on every pre-read exit, wiring

internal/
    config/     load + strictly validate configuration; ~ expansion;
                GGS_CONFIG; defaults
    gpg/        running the gpg executable (sign and decrypt); [GNUPG:]
                status parsing incl. SIG_CREATED and the hash-ID → micalg
                table; stderr filtering
        gpgtest/    fake gpg + fixtures
    message/    stdin read; header/body split + Content-* relocation;
                CRLF canonicalization; transport-safety preconditions
                (incl. composite-content and Bcc rejection);
                envelope-address validation + envelope-sender resolution
    mime/       multipart/signed assembly; boundary generation +
                collision scan
    secret/     SecretStore: password-file decryption (via gpg/),
                trailing-newline strip, zeroization
    signer/     the Signer interface (implemented by gpg/)
    smtp/       the Transport: STARTTLS/implicit TLS, AUTH, EHLO name,
                timeouts, all-or-nothing RCPT, QUIT teardown,
                --verbose dialogue logging
        smtptest/   local SMTP sinks (TLS, downgrade, partial-RCPT,
                    hung-relay scenarios)
```

Suggested interfaces:

```go
type Signer interface {
    // Sign returns the detached ASCII-armored signature and the micalg
    // value ("pgp-sha256", …) derived from gpg's SIG_CREATED status line.
    Sign(data []byte) (sig []byte, micalg string, err error)
}

// Message is the fully assembled multipart/signed message together with
// its SMTP envelope.
type Message struct {
    EnvelopeFrom string   // MAIL FROM (see Command-line Interface)
    Recipients   []string // RCPT TO, from argv
    Raw          []byte   // complete message, CRLF line endings
}

type Transport interface {
    Send(*Message) error
}

type SecretStore interface {
    Get() ([]byte, error)
}
```

---

## Error Handling

Nothing is transmitted and the exit code is non-zero when:

- the invocation or input is invalid — unknown flag, empty recipient
  list, malformed envelope address, no derivable envelope sender,
  `Bcc:`/`Resent-Bcc:` present, composite inner content, or any
  transport-safety precondition fails;
- the configuration is missing or invalid, or the password file cannot
  be decrypted;
- signing fails.

A failed SMTP submission likewise exits non-zero.

Stdin discipline: on *every* path taken before or during the message
read — errors, and equally the `--help`/`--version` success paths —
stdin is drained to EOF before exiting whenever it is not a TTY.
`git send-email` writes the whole message with one buffered print and
installs no SIGPIPE handler; exiting without consuming stdin kills git
with SIGPIPE on POSIX before it reaches its own reporting — or, if the
message fit the pipe buffer, git reports the patch as sent when
nothing was transmitted.

Delivery is all-or-nothing per message: the transport MUST treat any
rejected `RCPT TO` as fatal and abort before `DATA` (with `QUIT` — see
SMTP Submission), so the message is delivered to no one. This is a
requirement on the transport's sequencing, not a protocol property:
each `RCPT TO` is an independent SMTP command, and the server happily
proceeds to `DATA` with whatever subset it accepted. `git send-email`
then stops the series and reports the failure.

Git's own reporting on the sendmail path is minimal — its
`close $sm or die $!` does not surface the child's exit status — so
this tool's stderr is the primary diagnostic: every error, with the
remedy when known, and for SMTP failures the server's last reply code
and text.

---

## Testing

- CLI: unknown-flag and `-t` rejection; empty recipient list;
  flag-shaped arguments after the first recipient (`--help`,
  `--dry-run`, `-f`) treated as recipients and rejected by address
  validation, never acted on as flags;
  envelope-sender resolution with and without `-f` — a folded `From`
  (unfolded before parsing), a multi-mailbox `From` (hard error), a
  missing/unparsable `From` with no `-f` (hard error); rejection of
  hostile envelope addresses (`>`, whitespace, control characters,
  non-ASCII, domain-less local parts); `--help`/`--version`; stdin
  drained to EOF on every pre-read exit, `--help`/`--version`
  included; `--dry-run` output contains no bare LF.
- Header/body split: folded `Content-Type`; lowercase/uppercase field
  names; no `Content-*` headers at all; `MIME-Version` handling; no
  header/body separator; empty stdin; LF-only vs CRLF input;
  `Bcc:`/`Resent-Bcc:` rejected.
- CRLF canonicalization: LF-only, already-CRLF, and mixed input
  canonicalize to the same bytes; idempotence; bare CR rejected.
- RFC 3156 compliance.
- SMTP integration: STARTTLS and implicit TLS; PLAIN and LOGIN and the
  PLAIN-before-LOGIN rule, matched token-wise (a sink advertising
  `AUTH PLAIN-CLIENTTOKEN` but not `PLAIN` must not select PLAIN);
  AUTH over implicit TLS through the deadline wrapper; refusal to
  authenticate over plaintext (unit test — the assembled transport
  cannot reach that path); STARTTLS-downgrade sink (no STARTTLS in
  EHLO → refusal to send), run in the AUTH-disabled configuration
  too, where the plaintext-auth backstop cannot mask a regression; a
  sink that pipelines plaintext after the STARTTLS 220 → refusal
  (the buffered-byte injection check); multiline EHLO replies parsed
  correctly; `MAIL FROM` carries no parameters even when the sink
  advertises 8BITMIME and SMTPUTF8; partial `RCPT TO` rejection
  aborts before `DATA` and still sends `QUIT`; `QUIT` sent and
  awaited on success; negative certificate tests (hostname mismatch,
  self-signed → refusal, both TLS modes); hung-relay sinks (no
  greeting; mid-session stall → failure within the per-operation
  timeout); dot-stuffing round-trip (a lone `.` body line reaches the
  sink byte-identically); `--verbose` output matches the sink's byte
  log verbatim, with the client's AUTH lines redacted.
- GnuPG interop: `micalg` extraction from `SIG_CREATED`.
- gpg failures: non-zero exit → nothing sent, error contains gpg
  stderr with `[GNUPG:] ` filtered; executable not found; exit 0
  without `SIG_CREATED`; multiple `SIG_CREATED` (the gpg.conf
  `local-user` double-signing case); an unmapped hash-algorithm ID.
- Byte preservation: including a body with no final newline — the CRLF
  before the following boundary delimiter belongs to the delimiter,
  not the signed content; getting this wrong breaks verification.
- Boundary: regeneration when the boundary occurs in either part;
  every generated boundary satisfies RFC 2046 §5.1.1 (≤ 70 chars,
  `bcharsnospace` alphabet).
- Transfer-encoding enforcement: `8bit`/`7bit`/`binary`/missing header
  rejected before signing; `quoted-printable`/`base64` accepted
  case-insensitively; duplicate `Content-Transfer-Encoding` rejected;
  QP body with line-initial `From ` rejected; declared-QP/base64 body
  with a raw 8-bit byte, trailing whitespace before a line ending,
  SP/TAB as the very last byte with no final line ending, an encoded
  line over 76 characters, a NUL or C0 control other than TAB, or any
  line over 998 octets rejected; overlong line in the *outer* header
  block rejected; composite inner content (`multipart/mixed` as
  `--attach` produces, or `message/rfc822`) rejected with the
  attach-specific error, not the transferEncoding remedy.
- Password file: trailing-newline stripping, verbatim bytes otherwise.
- Dry run: succeeds with an absent or undecryptable password file; the
  output is a real, verifiable signature.
- Config: missing/invalid file; unknown-key rejection; required fields
  (`smtp.host`/`tls`/`openpgp.key`); `username`/`password_file`
  coupling; port defaults 587 vs 465; `smtp.hello` default and
  override; `~` expansion, `GGS_CONFIG` value included; `GGS_CONFIG`
  override; trailing content after the JSON object rejected.

The most important test is end-to-end: a quoted-printable patch
exactly as `git send-email` emits it is signed, submitted through a
local SMTP sink, and the result both verifies with `gpg --verify` and
applies cleanly with `git am` — byte preservation (modulo CRLF
canonicalization) checked at every step.

---

## Distribution and Supported Versions

One static executable per platform (Linux, macOS, Windows), built with
`CGO_ENABLED=0 go build`; releases ship prebuilt binaries, and
`go install` works too. `--version` reports the version from
`runtime/debug.ReadBuildInfo` — with a caveat that shapes the release
process: plain `go build` stamps a real version only on Go ≥ 1.24
*and* from a tagged, clean git checkout; anything older, or a
release-tarball build, reports `(devel)`. Release builds therefore
stamp explicitly (`-ldflags "-X main.version=…"`), with
`ReadBuildInfo` keeping `go install module@version` builds accurate; a
user's own `go build` may legitimately print `(devel)`.

Version floors:

- **Go**: any recent stable release; nothing newer than
  `os.UserConfigDir` (Go 1.13) is strictly required — the effective
  floor is whatever the released `go.mod` states, and CI tests that
  exact version.
- **GnuPG**: **2.1+**. The credential/passphrase model — gpg-agent as
  the only passphrase channel in `--batch`, keygrip-based caching — is
  2.1+ behavior; GnuPG 1.4 does not use the agent and is unsupported.
- **git**: ≥ 2.33 recommended (`sendemail.sendmailCmd`); older git
  works via the absolute-path `--smtp-server` form.

---

## License

Apache 2.0
