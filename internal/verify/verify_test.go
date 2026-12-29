package verify

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
)

type fakeResolver struct {
	mx   map[string][]*net.MX
	host map[string][]string
}

func (f *fakeResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if mxs, ok := f.mx[name]; ok {
		return mxs, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if hs, ok := f.host[host]; ok {
		return hs, nil
	}
	return nil, errors.New("not found")
}

func TestCheckSyntax(t *testing.T) {
	if _, _, ok := CheckSyntax("info@example.com"); !ok {
		t.Fatal("expected valid syntax")
	}
	bad := []string{
		"",
		"not-an-email",
		".leading@example.com",
		"trailing.@example.com",
		"two..dots@example.com",
		"no-dot@localhost",
		"Name <info@example.com>",
	}
	for _, b := range bad {
		if _, _, ok := CheckSyntax(b); ok {
			t.Errorf("expected %q to fail syntax check", b)
		}
	}
}

func TestMXCache(t *testing.T) {
	r := &fakeResolver{
		mx: map[string][]*net.MX{
			"fake-ok.example.com": {
				{Host: "mx2.example.com.", Pref: 20},
				{Host: "mx1.example.com.", Pref: 10},
			},
			"fake-null.example.com": {
				{Host: ".", Pref: 0},
			},
		},
		host: map[string][]string{},
	}
	cache := NewMXCache(r)

	res := cache.Lookup(context.Background(), "fake-ok.example.com")
	if res.Status != "" || res.Host != "mx1.example.com" {
		t.Fatalf("unexpected MX lookup: %+v", res)
	}

	nullRes := cache.Lookup(context.Background(), "fake-null.example.com")
	if nullRes.Status != "invalid" || nullRes.Note != "null_mx" {
		t.Fatalf("expected null_mx invalid, got %+v", nullRes)
	}

	noneRes := cache.Lookup(context.Background(), "fake-none.example.com")
	if noneRes.Status != "invalid" || noneRes.Note != "no_mx" {
		t.Fatalf("expected no_mx invalid, got %+v", noneRes)
	}
}

func startFakeSMTP(t *testing.T, rcptReply string, dropAfterGreeting bool) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 fake.example.com ESMTP\r\n"))
		if dropAfterGreeting {
			return
		}
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			line := strings.ToUpper(sc.Text())
			switch {
			case strings.HasPrefix(line, "EHLO"):
				_, _ = conn.Write([]byte("250-fake.example.com\r\n250 OK\r\n"))
			case strings.HasPrefix(line, "MAIL FROM:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(line, "RCPT TO:"):
				_, _ = conn.Write([]byte(rcptReply + "\r\n"))
			case strings.HasPrefix(line, "QUIT"):
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			}
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestProbeSMTPResponses(t *testing.T) {
	cases := []struct {
		name       string
		rcptReply  string
		drop       bool
		wantStatus string
	}{
		{"valid 250", "250 2.1.5 OK", false, "valid"},
		{"invalid 550", "550 5.1.1 User unknown", false, "invalid"},
		{"unknown 450", "450 4.2.0 Try again later", false, "unknown"},
		{"dropped connection", "", true, "blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr, cleanup := startFakeSMTP(t, tc.rcptReply, tc.drop)
			defer cleanup()

			res := ProbeSMTP(context.Background(), addr, nil, "probe@example.com", "target@example.com")
			if res.Status != tc.wantStatus {
				t.Fatalf("got status %q (note=%q), want %q", res.Status, res.Note, tc.wantStatus)
			}
		})
	}
}
