package mailer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"strings"
	"testing"
	"time"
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

func TestSMTPSenderDeliversMessage(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()
	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("split address: %v", err)
	}
	serverDone := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		if _, err := fmt.Fprint(conn, "220 localhost ESMTP\r\n"); err != nil {
			serverDone <- err
			return
		}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				serverDone <- err
				return
			}
			command := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(command, "EHLO"), strings.HasPrefix(command, "HELO"):
				_, err = fmt.Fprint(conn, "250-localhost\r\n250 OK\r\n")
			case strings.HasPrefix(command, "MAIL FROM"), strings.HasPrefix(command, "RCPT TO"):
				_, err = fmt.Fprint(conn, "250 OK\r\n")
			case command == "DATA":
				_, err = fmt.Fprint(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")
				if err == nil {
					for {
						var dataLine string
						dataLine, err = reader.ReadString('\n')
						if err != nil || dataLine == ".\r\n" {
							break
						}
					}
				}
				if err == nil {
					_, err = fmt.Fprint(conn, "250 Accepted\r\n")
				}
			case command == "QUIT":
				_, err = fmt.Fprint(conn, "221 Bye\r\n")
				serverDone <- err
				return
			default:
				_, err = fmt.Fprint(conn, "250 OK\r\n")
			}
			if err != nil {
				serverDone <- err
				return
			}
		}
	}()

	sender := NewSMTP(SMTPConfig{Host: host, Port: port, From: "from@example.com"})
	sender.timeout = 2 * time.Second
	if err := sender.Send(context.Background(), "to@example.com", "subject", "body"); err != nil {
		t.Fatalf("send: %v", err)
	}
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatalf("smtp server: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("smtp server did not finish")
	}
}

func TestSMTPSenderTimesOutWhenServerStalls(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()
	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("split address: %v", err)
	}
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = fmt.Fprint(conn, "220 localhost ESMTP\r\n")
		// Read EHLO but intentionally never answer it.
		_, _ = bufio.NewReader(conn).ReadString('\n')
		time.Sleep(500 * time.Millisecond)
	}()

	sender := NewSMTP(SMTPConfig{Host: host, Port: port, From: "from@example.com"})
	sender.timeout = 100 * time.Millisecond
	start := time.Now()
	err = sender.Send(context.Background(), "to@example.com", "subject", "body")
	if err == nil {
		t.Fatal("send succeeded against a stalled SMTP server")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("send took %s, want bounded by timeout", elapsed)
	}
	<-serverDone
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
