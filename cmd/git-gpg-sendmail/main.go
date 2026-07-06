// Command git-gpg-sendmail is a sendmail-compatible mailer for git send-email.
// It wraps each message in an RFC 3156 multipart/signed body using GnuPG, then
// submits it to the configured SMTP relay. The original message is preserved
// (line endings are canonicalized to CRLF per RFC 3156).
package main

import (
	"bytes"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"strings"

	"github.com/mfilippov/git-gpg-sendmail/internal/config"
	"github.com/mfilippov/git-gpg-sendmail/internal/message"
	"github.com/mfilippov/git-gpg-sendmail/internal/micalg"
	"github.com/mfilippov/git-gpg-sendmail/internal/mime"
	"github.com/mfilippov/git-gpg-sendmail/internal/secret"
	"github.com/mfilippov/git-gpg-sendmail/internal/signer"
	"github.com/mfilippov/git-gpg-sendmail/internal/smtp"
)

// version is set via -ldflags at build time.
var version = "(devel)"

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "git-gpg-sendmail:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	showVersion, sendmailRaw := splitArgs(args)
	if showVersion {
		fmt.Fprintln(stdout, version)
		return nil
	}
	smArgs := parseSendmailArgs(sendmailRaw)

	// Resolve the config path: GGS_CONFIG env var, else the default location.
	// An env var (not a flag) because git invokes the sendmail program with its
	// own arguments and cannot pass custom flags.
	configPath := os.Getenv("GGS_CONFIG")
	if configPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("locate default config: %w", err)
		}
		configPath = filepath.Join(home, ".config", "git-gpg-sendmail", "config.json")
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	if err := cfg.Expand(); err != nil {
		return err
	}

	raw, err := io.ReadAll(stdin)
	if err != nil {
		return fmt.Errorf("read message from stdin: %w", err)
	}
	msg, err := message.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return err
	}

	// Recipients and envelope sender.
	recipients := smArgs.recipients
	if len(recipients) == 0 {
		return fmt.Errorf("no recipients")
	}
	envFrom := smArgs.from
	if envFrom == "" {
		envFrom = firstAddress(msg, "From")
	}

	// Sign BEFORE decrypting the password, so gpg-agent is already unlocked.
	signed, err := assembleSigned(cfg, msg)
	if err != nil {
		return err
	}

	// Resolve the password (reuses the warm gpg-agent) only when authenticating.
	var password []byte
	if cfg.SMTP.Username != "" {
		store, err := secret.New(secret.Options{
			Executable:   cfg.OpenPGP.Executable,
			Homedir:      cfg.OpenPGP.Homedir,
			PasswordFile: cfg.SMTP.PasswordFile,
		})
		if err != nil {
			return err
		}
		password, err = store.Get()
		if err != nil {
			return fmt.Errorf("read smtp password: %w", err)
		}
	}

	t := smtp.New(smtp.Options{
		Host:     cfg.SMTP.Host,
		Port:     cfg.SMTP.Port,
		Username: cfg.SMTP.Username,
		Password: password,
		StartTLS: cfg.SMTP.StartTLS,
	})
	return t.Send(&smtp.Message{From: envFrom, To: recipients, Data: signed})
}

// assembleSigned splits the message, signs its content, detects the micalg,
// and returns the assembled multipart/signed message.
func assembleSigned(cfg *config.Config, msg *message.Message) ([]byte, error) {
	envelope, content := mime.Split(msg)
	s := signer.New(signer.Options{
		Executable: cfg.OpenPGP.Executable,
		Homedir:    cfg.OpenPGP.Homedir,
		Key:        cfg.OpenPGP.Key,
	})
	signature, err := s.Sign(content)
	if err != nil {
		return nil, fmt.Errorf("sign message: %w", err)
	}
	alg, err := micalg.Detect(cfg.OpenPGP.Executable, cfg.OpenPGP.Homedir, signature)
	if err != nil {
		return nil, fmt.Errorf("detect micalg: %w", err)
	}
	return mime.AssembleSigned(envelope, content, signature, alg)
}

// sendmailArgs holds the sendmail-style arguments we care about.
type sendmailArgs struct {
	recipients []string
	from       string // envelope sender (-f)
}

// splitArgs separates our own -version flag from sendmail-style args. git
// invokes the sendmail program with its own arguments and cannot pass custom
// flags, so -version is the only flag we recognize.
func splitArgs(args []string) (version bool, sendmail []string) {
	for _, a := range args {
		if a == "-version" || a == "--version" {
			version = true
			continue
		}
		sendmail = append(sendmail, a)
	}
	return version, sendmail
}

// parseSendmailArgs parses sendmail-style options and recipient addresses. It
// recognizes -f (envelope sender) and ignores other options such as -i
// (assumed to take no argument). Recipients for git send-email always come as
// positional arguments.
func parseSendmailArgs(args []string) sendmailArgs {
	var r sendmailArgs
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			r.recipients = append(r.recipients, args[i+1:]...)
			return r
		case a == "-f":
			if i+1 < len(args) {
				r.from = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "-f") && a != "-f":
			r.from = a[2:]
		case strings.HasPrefix(a, "-"):
			// Ignore unknown options (e.g. -i). Assumes no argument follows.
		default:
			r.recipients = append(r.recipients, a)
		}
	}
	return r
}

// firstAddress returns the first address from a header, or "".
func firstAddress(msg *message.Message, name string) string {
	v := msg.Header().Get(name)
	if v == "" {
		return ""
	}
	addrs, err := mail.ParseAddressList(v)
	if err != nil || len(addrs) == 0 {
		return ""
	}
	return addrs[0].Address
}
