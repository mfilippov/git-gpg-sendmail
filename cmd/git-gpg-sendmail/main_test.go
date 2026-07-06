package main

import (
	"testing"

	"bytes"
	"github.com/mfilippov/git-gpg-sendmail/internal/message"
)

func TestSplitArgs(t *testing.T) {
	ver, sm := splitArgs([]string{"-version", "-i", "a@b"})
	if !ver {
		t.Error("version flag not detected")
	}
	if len(sm) != 2 || sm[0] != "-i" || sm[1] != "a@b" {
		t.Errorf("sendmail args = %v", sm)
	}
}

func TestParseSendmailArgs(t *testing.T) {
	a := parseSendmailArgs([]string{"-i", "-f", "from@x", "a@b", "c@d"})
	if a.from != "from@x" {
		t.Errorf("from = %q", a.from)
	}
	if len(a.recipients) != 2 || a.recipients[0] != "a@b" || a.recipients[1] != "c@d" {
		t.Errorf("recipients = %v", a.recipients)
	}
}

func TestParseSendmailArgs_FAttached(t *testing.T) {
	a := parseSendmailArgs([]string{"-ffrom@x", "a@b"})
	if a.from != "from@x" {
		t.Errorf("from = %q", a.from)
	}
	if len(a.recipients) != 1 || a.recipients[0] != "a@b" {
		t.Errorf("recipients = %v", a.recipients)
	}
}

func TestParseSendmailArgs_DoubleDash(t *testing.T) {
	a := parseSendmailArgs([]string{"-i", "--", "-weird@addr", "b@c"})
	if len(a.recipients) != 2 || a.recipients[0] != "-weird@addr" {
		t.Errorf("recipients = %v", a.recipients)
	}
}

func TestFirstAddress(t *testing.T) {
	msg, _ := message.ReadMessage(bytes.NewReader([]byte("From: Alice <a@x>\r\n\r\nbody\r\n")))
	if got := firstAddress(msg, "From"); got != "a@x" {
		t.Errorf("firstAddress = %q; want a@x", got)
	}
}
