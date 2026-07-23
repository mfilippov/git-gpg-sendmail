# Implementation Plan

This plan sequences the implementation of [Design.md](Design.md). The
design is normative: where this plan and the design disagree, the
design wins, and the fix is a design change first. The plan adds only
ordering, test infrastructure, and the small set of decisions the
design leaves open (pinned below, each marked).

Working style, fixed for the whole project:

- **Defensive, no assumptions.** Every external input — stdin, argv,
  environment, config file, gpg output, SMTP replies — is validated at
  the package boundary. Interior code may rely only on what a
  validator established, and the doc comment says which one. Anything
  ambiguous is a hard error with a remedy, never a warning (design
  §Transport Robustness rationale applies everywhere).
- **Compact, no overengineering.** No frameworks, no dependency
  injection containers, no error hierarchies. Interfaces only where
  the design names them (`Signer`, `Transport`, `SecretStore`).
  Errors are `fmt.Errorf` values whose text carries the remedy;
  sentinel errors only where a caller or test must branch on identity.
  Per-package size budgets below are a guard: exceeding one triggers a
  review of the approach, not a bigger budget.
- **Zero third-party dependencies.** `go.mod` contains no `require`
  directive, ever — including test code. CI enforces it.
- **Tests land with the code.** A stage is not done until every
  Design §Testing bullet assigned to it passes. Message content is
  `[]byte` end to end; tests compare bytes, not strings through
  decoding.

---

## Decisions pinned by this plan

Things the design leaves open; decided here so no stage stalls on
them. Each is reviewable — object now, not in a stage PR.

1. **Module path and Go floor.** Module
   `github.com/mfilippov/git-gpg-sendmail`; `go.mod` says `go 1.21`.
   Raised only if an API we actually need demands it (design: nothing
   newer than `os.UserConfigDir` is strictly required; fuzzing needs
   1.18). CI proves the floor: one job runs the full suite on exactly
   the `go.mod` version (ubuntu is enough); the rest of the matrix
   runs current stable. A floor no CI job compiles would be an
   untested claim — exactly the kind of assumption this project bans.
2. **Exit code.** `1` for every failure. Git's sendmail path ignores
   the child's exit status anyway (design §Error Handling); stderr is
   the diagnostic channel. No sysexits taxonomy.
3. **Flag parsing is a hand-rolled argv loop** (~40 lines), not
   `package flag`: the contract — `-f` with a separate value argument
   and the unknown-flag error naming `sendemail.smtpServerOption` —
   is easier to state and test directly than to bend `flag` into.
   **Flags are recognized only until the first non-flag argument**;
   everything after it is a recipient (getopt convention, no `--`
   marker). The stop rule is load-bearing, not cosmetic: recipients
   are untrusted input (git harvests them from `Cc:` trailers inside
   patch files and passes domain-less tokens verbatim), so a parser
   that classified `-`-prefixed strings as flags *anywhere* in argv
   would let a hostile trailer inject `--help` or `--dry-run` (exit
   0, stdin drained — git counts the patch as sent when nothing was
   transmitted) or `-f` (silently consumes the next recipient as the
   envelope sender). git always builds argv as `[smtpServerOption
   values…, -f, sender, -i, recipients…]`, so trailer-derived strings
   land after `-i`, in recipient territory, where `--help` fails
   envelope-address validation loudly. For manual invocations the
   unknown-flag and invalid-recipient errors note that flags must
   precede the first recipient.
4. **`~` expansion** covers exactly `~` and `~/...` (and `~\...` on
   Windows), resolved against the current user's home. `~user/...` is
   a hard error — expanding another account's home would be an
   assumption; the error says to use an absolute path.
5. **Timeouts are injectable, values fixed.** The dial (30 s) and
   per-operation (2 min) timeouts are unexported fields on the
   transport, set by the constructor. No config key (design: fixed in
   v1); tests set millisecond values so hung-relay tests run fast.
   Same pattern for the boundary entropy source (`io.Reader`,
   default `crypto/rand.Reader`) so the collision-regeneration path is
   testable, and for the TLS root pool (default nil = system roots) so
   integration sinks can present a test CA. None of these are
   reachable from configuration. A unit test pins the shipped
   defaults (30 s dial, 2 min per-operation, `crypto/rand`, nil root
   pool), so injectability cannot let them drift from the design
   unnoticed.
6. **The transport speaks SMTP via `net/textproto` directly, not
   `net/smtp`** — the one deliberate design amendment, applied to
   Design.md on 2026-07-23 (§SMTP Submission rewritten; echoes fixed
   in §Command-line Interface, §Transport Robustness, §Credential
   Storage, §Error Handling, §Testing, §Distribution).
   Why: `--verbose` replaces git's `--smtp-debug`, and
   under `net/smtp` the dialogue is unobservable — `Client.StartTLS`
   rebuilds its `textproto.Conn` directly over the `*tls.Conn`,
   leaving no seam for a plaintext tap, and success reply texts are
   discarded inside the client. On textproto the tap sits between the
   `*tls.Conn` and the `textproto.Conn` in both TLS modes, so
   `--verbose` is the verbatim dialogue, AUTH payloads redacted.
   Still stdlib-only: textproto is the layer `net/smtp` is itself
   built on — multiline-reply parsing (`ReadResponse`) and RFC 5321
   dot-stuffing (`DotWriter`, the same code `Client.Data` uses)
   remain stdlib; ours is only the command sequencing (~150–200 LOC:
   greeting, EHLO parse, mandatory STARTTLS, AUTH PLAIN/LOGIN,
   MAIL/RCPT/DATA/QUIT) — exactly the surface the Stage 6 sinks
   exercise scenario by scenario. Two accepted design warts dissolve:
   nothing is auto-appended to `MAIL FROM` (the RFC 6531 §3.4 SHOULD
   NOT is now honored — the escape hatch the pre-amendment design
   reserved, "issue MAIL FROM via a raw `Text.Cmd`", generalized into
   the implementation), and the plaintext-auth guard rests on the
   transport's own TLS state instead of `net/smtp`'s `*tls.Conn` type
   assertion via `ServerInfo.TLS`.
7. **Fake gpg for unit tests** uses the re-exec pattern: the child
   process is the test binary itself, whose `TestMain` — when a
   scenario environment variable is set — acts out the scripted gpg
   behavior (reading its own argv as gpg arguments) and exits before
   `m.Run()`. The package under test receives only an executable
   path, exactly as in production — no test-only argv plumbing in the
   runner. Cross-platform, no shell scripts, works on Windows; the
   scenario variable rides the inherited environment the design
   already mandates for the gpg child.
8. **Integration prerequisites skip locally, fail in CI.** Tests
   needing a real `gpg` or `git` detect absence and `t.Skip` with an
   explicit message. CI installs both on all three platforms *and*
   sets `GGS_TEST_REQUIRE_TOOLS=1`, under which absence is a test
   failure, not a skip — "CI has the tools" must be enforced, not
   assumed: a silently broken runner install would otherwise shrink
   coverage while staying green.

---

## Stage 0 — Skeleton and CI

Scope: repository layout from §Internal Packages, empty but
compiling; CI that every later stage must keep green.

- `go.mod` (module path, Go floor), package directories with doc.go
  stubs, `cmd/git-gpg-sendmail/main.go` printing usage and exiting 1.
- GitHub Actions: matrix {ubuntu, macos, windows} × {gofmt diff check,
  `go vet ./...`, `go build ./...`, `go test -race -count=1 ./...`},
  plus one ubuntu job on the exact `go.mod` floor version (decision
  1). Runners get GnuPG and git-email installed where missing and set
  `GGS_TEST_REQUIRE_TOOLS=1` (decision 8).
- Zero-dependency gate: CI fails if `go.mod` contains `require`.
- Coverage gate: `go test -coverprofile` + `go tool cover -func`,
  threshold checked by a short script (no tooling deps). Threshold
  starts at 0 and is raised as stages land; final policy in Stage 8.

Done when: pipeline green on all three platforms.

## Stage 1 — `internal/message`: the pure core

Scope: §Message Processing, §Transport Robustness, and the
envelope-address rules of §Command-line Interface. Everything here is
pure functions over `[]byte` — no I/O, no processes — which is why it
goes first: it has the largest correctness surface and the cheapest
tests. Budget ~450 LOC.

- Reader-to-EOF ingestion (takes `io.Reader`; `os.Stdin` is wired in
  Stage 7).
- Header/body split on the first empty line (LF and CRLF), before
  canonicalization; hand-rolled, folded-header-aware; verbatim
  `Content-*` relocation (all of them, case-insensitive);
  `Bcc:`/`Resent-Bcc:` hard error; `MIME-Version: 1.0` added to the
  outer block when absent; no-separator and empty-input hard errors.
- CRLF canonicalization: exact, idempotent, bare-CR hard error.
- Transport-safety preconditions, in design order: composite inner
  `Content-Type` first (attach-specific error, no transferEncoding
  remedy), then declared CTE ∈ {quoted-printable, base64} (unfold,
  strip comment, case-insensitive; duplicate field is an error; the
  error carries the `git config` remedy), then the QP `From `-line
  scan (error carries the resend recipe and the `--dry-run`
  pre-flight tip), then the byte checks: no ≥ 0x80 / NUL / C0 except
  TAB, no trailing SP/TAB (final-byte case included), encoded lines
  ≤ 76, all lines ≤ 998 (outer header block included).
- Envelope validation: `net/mail.ParseAddress`, exact round-trip,
  printable 7-bit ASCII only; envelope-sender resolution (`-f` value
  else unfolded single-mailbox `From`; multi-mailbox/group/unparsable
  → hard error naming the remedy).

Tests: the Design §Testing bullets for header/body split,
canonicalization, transfer-encoding enforcement, and envelope
addresses — table-driven throughout. Fixtures under `testdata/`:
captured `git send-email` output (QP and base64 variants) with the
capture procedure documented in the fixture directory. Fuzz targets
(stdlib fuzzing): canonicalization (idempotence; output contains no
bare CR or bare LF; error ⇔ input has bare CR), splitter (no panics;
relocated + outer + body slices reassemble to the input), address
validator (accepted string never contains CR, LF, SP, `<`, `>`, or a
byte outside 0x21–0x7E). Seed corpus committed.

Done when: all assigned bullets pass; fuzz targets run clean for a
bounded local session (CI runs seeds only).

## Stage 2 — `internal/signer` + `internal/mime`: assembly

Scope: §MIME Assembly. Still pure: the assembler takes the outer
header block, the canonical signed content, the armored signature,
and the micalg string — the `Signer` interface (in `internal/signer`)
is defined here and faked in tests; the real implementation arrives
in Stage 3. Budget ~150 LOC + the interface file.

- `multipart/signed` framing: part-1 headers immediately after the
  boundary line; delimiter CRLF emitted by the assembler, never taken
  from the content; closing delimiter; `Content-Type` with protocol,
  micalg, boundary.
- Boundary: 16 bytes from the injected entropy reader → 32 hex chars;
  defensive rescan against both encapsulated parts, regenerate on hit.
- Outer canonicalization (same idempotent transform, bare-CR error
  included) applied to the outer block, all framing, and the armor.
- Produces `Message.Raw` (CRLF throughout by construction).

Tests: byte preservation including the no-final-newline body (the
design calls this the verification-breaking edge); boundary
regeneration via a scripted entropy reader whose first output
collides; generated boundary always satisfies RFC 2046 §5.1.1; no
bare LF anywhere in `Raw`; and a verification-side round-trip without
gpg — parse `Raw` with stdlib `mime/multipart` and require part 1 to
equal the signed input byte for byte. That last test is the cheap
stand-in for `gpg --verify` and runs on every change.

## Stage 3 — `internal/gpg` (+ `gpgtest`): signing

Scope: §OpenPGP Backend, signing half. Budget ~250 LOC.

- Exact invocation from the design (`--batch --status-fd 2
  --local-user <key> --armor --detach-sign`), data on stdin
  (`cmd.Stdin = bytes.NewReader` — no goroutines needed), full
  environment inherited.
- Status parsing: exactly the `[GNUPG:] `-prefixed lines off stderr,
  tolerant of interleaved diagnostics; `SIG_CREATED` third field →
  static ID→micalg table from the design (1,2,3,8,9,10,11,12,14).
- The three success-path hard errors: zero `SIG_CREATED`, unknown ID
  (error names the ID), multiple `SIG_CREATED` (error points at
  `local-user` in gpg.conf).
- Failure reporting: non-zero exit → error containing gpg's stderr
  with `[GNUPG:] ` lines filtered out; executable-not-found gets its
  own clear error (the Windows PATH trap from §Configuration is
  README material, but the error text mentions `openpgp.executable`).

`gpgtest` provides the re-exec fake gpg (decision 7) plus status
fixtures: clean sign, no-SIG_CREATED, double-SIG_CREATED, unknown
algorithm, interleaved noise, non-zero exit with noisy stderr.

Tests: the Design §Testing gpg-failure and micalg bullets against the
fake; plus one real-gpg smoke test (skip-if-absent): ephemeral
`GNUPGHOME` in `t.TempDir()`, batch-generated no-passphrase key,
sign, assert armor + micalg parse, `gpgconf --kill gpg-agent` in
cleanup. This pulls real-gpg interop risk forward from Stage 8.
(Unix socket-path length for the agent can exceed limits under deep
temp dirs; the helper uses a short dir when needed — that lesson goes
in `gpgtest`, not in every test.)

## Stage 4 — `internal/secret`: credential decryption

Scope: §Credential Storage, loader half. Small by design; budget
~80 LOC. Reuses the Stage 3 process runner and stderr filtering.

- `gpg --batch --quiet --status-fd 2 --decrypt <path>`; path as
  argument; plaintext from stdout; non-zero exit → hard error with
  filtered stderr.
- Exactly one trailing `\n` or `\r\n` stripped; all other bytes
  verbatim (interior newlines preserved).
- `SecretStore` interface; the returned `[]byte` has a `Wipe()`
  companion; the transport zeroes it after the session, and its own
  PLAIN/LOGIN keep the password as bytes end to end (the amendment
  removed the `net/smtp` string-copy residue the design once
  accepted).

Tests: trailing-newline variants (`\n`, `\r\n`, none, doubled — only
one stripped), verbatim bytes otherwise, missing file, gpg failure —
all against the fake gpg. Real-gpg round-trip lands in Stage 8's e2e.

## Stage 5 — `internal/config`

Scope: §Configuration. Independent of everything above; scheduled
here so the transport stage can consume validated config. Budget
~180 LOC.

- Strict decode: `DisallowUnknownFields`, explicit trailing-content
  rejection (second `Decode` must return `io.EOF`); duplicate keys
  accepted as the design's known limitation.
- Validation: required `smtp.host`/`tls`/`openpgp.key`; `tls` ∈
  {starttls, implicit}; `password_file` required iff `username`
  present; defaults port 587/465, executable `gpg`; optional
  `smtp.hello`.
- Path resolution: `GGS_CONFIG` override, else
  `os.UserConfigDir()/git-gpg-sendmail/config.json`; `~` expansion
  per decision 4, applied to the `GGS_CONFIG` value and to
  `password_file`.

Tests: every Config bullet from Design §Testing, table-driven: each
required field missing, each field misspelled (unknown-key error),
coupling both ways, both port defaults, hello default/override, `~`
in both places, `~user` rejected, trailing garbage rejected,
missing/unreadable file.

## Stage 6 — `internal/smtp` (+ `smtptest`): the transport

Scope: §SMTP Submission as amended per decision 6, §Error Handling's
all-or-nothing rule. The largest stage; budget ~500 LOC plus the test
sinks.

Implementation order inside the stage (the Design.md amendment per
decision 6 is already in place):

1. The deadline conn wrapper (refresh `SetDeadline` before every
   `Read`/`Write`), timeouts per decision 5.
2. Session establishment. Both modes end as dial → deadline wrapper →
   `*tls.Conn` → verbose tap → `textproto.Conn`. Implicit:
   `tls.Client` from the first byte, then the 220 greeting. STARTTLS:
   greeting and EHLO through a plaintext `textproto.Conn` (tapped
   verbatim too), then STARTTLS issued unconditionally — hard fail
   before `MAIL FROM` if refused or the handshake fails; after the
   220, a defensive check that the plaintext reader holds zero
   buffered bytes (a buffered byte there is pre-upgrade plaintext
   injection — the STARTTLS command-injection class; `net/smtp`
   silently discards it, this transport rejects), then `tls.Client`
   over the same deadline conn and a fresh `textproto.Conn`.
   `tls.Config{ServerName: smtp.host}` in both modes; root pool
   injectable per decision 5.
3. EHLO always, with the config `hello` value, else `os.Hostname()`,
   else the address literal from `conn.LocalAddr()` (IPv6 in
   `[IPv6:...]` form); the 250 multiline reply parsed into an
   uppercase-keyed extension map (`ReadResponse` does the line
   mechanics).
4. AUTH iff username set, only after the TLS upgrade (the transport's
   own TLS flag, true by construction, is the defense-in-depth
   guard): the advertised AUTH parameter split on spaces, whole-token
   ASCII-case-insensitive match; own PLAIN (RFC 4616 initial
   response) else own LOGIN (challenge loop) else a clear error
   naming what the server offered.
5. Envelope and data: `MAIL FROM:<addr-spec>` with **no
   parameters** — nothing volunteered (the design's former SMTPUTF8
   wart, removed by the amendment); parsed addr-specs only (Stage 1
   guarantees the bytes); any `RCPT TO` rejection aborts before
   `DATA` with `QUIT`; `DATA` via textproto's `DotWriter`, close,
   final reply; `QUIT` sent and its reply awaited on success and on
   every post-connect failure path.
6. `--verbose`: the tap writes both directions to stderr as they hit
   the wire (`C:`/`S:` prefixes); the transport arms redaction around
   the AUTH exchange so client credential lines never appear — no
   pattern-matching on content.

`smtptest` is a hand-rolled scriptable sink over `net.Listen` +
in-test certificates minted with `crypto/x509` (test CA, a leaf valid
for the sink's name, a wrong-host leaf, a self-signed leaf).
Scenarios as data, not subclasses: greeting/EHLO lines to send,
whether to advertise STARTTLS/AUTH variants, per-command scripted
replies, stall points, and a byte log of everything received.

Tests: the full SMTP-integration bullet list from Design §Testing —
STARTTLS and implicit; PLAIN/LOGIN selection incl. the
`PLAIN-CLIENTTOKEN` token-match trap; AUTH over implicit TLS through
the deadline wrapper; plaintext-auth refusal (unit-level); the
STARTTLS-downgrade sink in both AUTH and no-AUTH configs;
partial-RCPT abort before `DATA` with `QUIT` (sink's byte log proves
no `DATA`); `QUIT` awaited on success; hostname mismatch and
self-signed refused in both modes; no-greeting and mid-session-stall
sinks failing within the (test-scaled) per-op timeout; dot-stuffing
round-trip of a lone-`.` line. Specific to the textproto transport:
the sink's byte log shows `MAIL FROM:<addr-spec>` with no parameters
even when the sink advertises 8BITMIME and SMTPUTF8; multiline EHLO
replies parsed correctly; a sink that pipelines plaintext after the
STARTTLS 220 → hard error (the injection check); a `--verbose` golden
test — the log matches the sink's byte log verbatim except redacted
AUTH client lines.

## Stage 7 — `cmd/git-gpg-sendmail`: wiring and CLI

Scope: §Command-line Interface, §Error Handling, §Processing
Pipeline order. Budget ~200 LOC.

- Argv loop per decision 3: flags recognized only before the first
  non-flag argument; `-i` ignored; `-f <value>`; `--dry-run`;
  `--verbose` (+ `GGS_DEBUG=1`); `--help`/`--version`; `-t` and every
  unknown flag rejected with the `sendemail.smtpServerOption`
  message; empty recipient list is an error.
- Pipeline wiring in design order (config → read+validate → split →
  canonicalize → preconditions → sign → assemble → decrypt →
  submit); `--dry-run` runs everything except decrypt and submit and
  writes `Raw` to stdout.
- Stdin discipline: on every pre-read exit path — errors *and*
  `--help`/`--version` — drain stdin to EOF when it is not a
  character device (`os.Stdin.Stat()`); `main` is a thin wrapper over
  `run(args, stdin, stdout, stderr) error` so nearly everything is
  testable in-process.
- `--version` via ldflags-stamped variable with
  `runtime/debug.ReadBuildInfo` fallback.

Tests: in-process `run()` tests for flag handling, pipeline-order
errors, and `--dry-run` (output byte-checked: no bare LF, real
structure); the trailer-injection scenario from decision 3 — argv
shaped exactly as git builds it, with `--help`, `--dry-run`, and `-f`
in recipient positions, must fail envelope validation loudly
(non-zero exit, empty stdout, stdin drained), never act as flags;
plus black-box tests against the built binary (compiled once in
`TestMain` into `t.TempDir()`): stdin drained on
`--help`/`--version`/error paths (writer side observes no EPIPE and
full write), exit codes, stdout silence on error paths; the
SIGPIPE-kills-git scenario on POSIX (skipped on Windows, where the
failure mode doesn't exist).

## Stage 8 — End-to-end and hardening

Scope: the design's "most important test" plus the audit that makes
"full coverage" checkable.

- **E2E, in-process** (all platforms): ephemeral `GNUPGHOME` →
  generate key → encrypt an SMTP password to it → real config file →
  QP patch fixture → `run()` against an authenticating TLS sink
  (injected test CA) → captured wire bytes: `gpg --verify` passes,
  `git am` applies cleanly in a scratch repo, body bytes equal the
  fixture modulo CRLF, dot-unstuffing verified. Skip-if-absent per
  decision 8.
- **E2E, full loop** (Linux CI only): a scratch repo and real
  `git send-email --smtp-server=<abs path to built binary>` (and a
  second run via `sendemail.sendmailCmd`) sending a multi-patch
  series through the sink — exercises argv as git really passes it,
  the QP encoder as git really runs it, and per-message
  dial/AUTH behavior. Also the `--smtp-server-option=--dry-run`
  pre-flight route. Linux-only because the *built binary* must trust
  the sink's test CA without an injection seam: Go's `crypto/x509`
  honors `SSL_CERT_FILE` on Linux but not on macOS or Windows; those
  platforms stay covered by the in-process e2e through the injected
  root pool (decision 5).
- **Audit:** walk Design §Testing bullet by bullet, map each to
  test name(s), close any gap found. Fix the CI coverage threshold at
  the audited level (expected ≥ 90% per package; the only accepted
  uncovered lines are OS-failure paths a test cannot force, each
  listed in the PR that sets the threshold).
- README: install, the two-line git config, credential-file recipes
  from the design, the Windows gpg-path trap, troubleshooting
  pointers (`--verbose`, `--dry-run` pre-flight).

Done when: e2e green on all three platforms in CI, audit gap-free,
coverage gate locked.

## Stage 9 — Release

- Version stamping: release builds pass
  `-ldflags "-X main.version=vX.Y.Z"`; `go install module@version`
  stays accurate via `ReadBuildInfo`; a user's plain `go build`
  printing `(devel)` is documented as legitimate.
- `CGO_ENABLED=0` cross-builds for linux/amd64+arm64,
  darwin/amd64+arm64, windows/amd64 in a CI release job (plain
  `go build`, no release tooling); checksums published with the
  binaries.
- Tag `v1.0.0` once Stage 8's audit is clean.

---

## Stage → Design §Testing traceability

| Design §Testing group            | Stage |
| -------------------------------- | ----- |
| CLI                              | 7     |
| Header/body split                | 1     |
| CRLF canonicalization            | 1     |
| RFC 3156 compliance              | 2, 8  |
| SMTP integration                 | 6     |
| GnuPG interop (`micalg`)         | 3     |
| gpg failures                     | 3     |
| Byte preservation                | 2, 8  |
| Boundary                         | 2     |
| Transfer-encoding enforcement    | 1     |
| Password file                    | 4, 8  |
| Dry run                          | 7     |
| Config                           | 5     |
| End-to-end                       | 8     |

Each stage lands as one reviewable unit (branch → PR) with CI green;
no stage starts before the previous one's tests pass, except Stage 5
(config), which has no dependency and may proceed in parallel with
Stages 2–4.
