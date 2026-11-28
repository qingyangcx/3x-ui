// Package emailtest runs an in-process SMTP server that records every message
// a sender delivers, so tests exercise the real net/smtp path with no network.
package emailtest

import (
	"bufio"
	"fmt"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
)

// Message is one delivered envelope: the raw RFC 5322 data is dot-unstuffed.
type Message struct {
	From string
	To   []string
	Data string
}

// StartServer listens on a loopback port until the test ends. It speaks plain
// SMTP without STARTTLS and accepts any AUTH PLAIN credentials.
func StartServer(t testing.TB) (addr string, messages func() []Message) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var mu sync.Mutex
	var delivered []Message
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				serveSession(conn, func(m Message) {
					mu.Lock()
					delivered = append(delivered, m)
					mu.Unlock()
				})
			}()
		}
	}()

	return ln.Addr().String(), func() []Message {
		mu.Lock()
		defer mu.Unlock()
		return append([]Message(nil), delivered...)
	}
}

// serveSession records each message before answering its DATA, so a sender
// that has seen "250 queued" can read it from messages() at once.
func serveSession(conn net.Conn, record func(Message)) {
	tp := textproto.NewReader(bufio.NewReader(conn))
	reply := func(s string) { _, _ = fmt.Fprint(conn, s+"\r\n") }
	reply("220 emailtest ready")
	cur := Message{}
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(verb, "EHLO"), strings.HasPrefix(verb, "HELO"):
			reply("250-emailtest")
			reply("250 AUTH PLAIN")
		case strings.HasPrefix(verb, "AUTH"):
			reply("235 ok")
		case strings.HasPrefix(verb, "MAIL FROM:"):
			cur = Message{From: strings.Trim(line[len("MAIL FROM:"):], "<> ")}
			reply("250 ok")
		case strings.HasPrefix(verb, "RCPT TO:"):
			cur.To = append(cur.To, strings.Trim(line[len("RCPT TO:"):], "<> "))
			reply("250 ok")
		case verb == "DATA":
			reply("354 send")
			data, err := tp.ReadDotBytes()
			if err != nil {
				return
			}
			cur.Data = string(data)
			record(cur)
			cur = Message{}
			reply("250 queued")
		case verb == "RSET":
			cur = Message{}
			reply("250 ok")
		case verb == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}
