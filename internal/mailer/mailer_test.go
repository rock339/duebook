package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"log"
	"strings"
	"testing"
)

func TestLogSenderWritesMessage(t *testing.T) {
	var buf bytes.Buffer
	sender := NewLog()
	sender.Logger = log.New(&buf, "", 0)
	if err := sender.Send(context.Background(), "to@example.com", "重置密码", "令牌 abc"); err != nil {
		t.Fatalf("send: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"to@example.com", "重置密码", "令牌 abc"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log output %q missing %q", out, want)
		}
	}
}

func TestBuildMessage(t *testing.T) {
	msg := string(BuildMessage("from@example.com", "to@example.com", "订阅提醒", "iCloud 即将扣费"))
	if !strings.Contains(msg, "To: to@example.com") {
		t.Fatal("missing To header")
	}
	if !strings.Contains(msg, "Subject: =?UTF-8?") {
		t.Fatal("subject must be RFC 2047 encoded")
	}
	if !strings.Contains(msg, "Content-Transfer-Encoding: base64") {
		t.Fatal("body must be base64 encoded")
	}
	if !strings.Contains(msg, base64.StdEncoding.EncodeToString([]byte("iCloud 即将扣费"))) {
		t.Fatal("missing encoded body")
	}
}
