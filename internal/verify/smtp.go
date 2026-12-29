// Package verify implements email verification following the in-process SMTP
// RCPT probing approach pioneered by reacherhq/check-if-email-exists
// (https://github.com/reacherhq/check-if-email-exists).
package verify

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/vishalpatil20/reachwell/internal/config"
)

// DialFunc dials a network address; defaults to (&net.Dialer{Timeout: 15*time.Second}).DialContext.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// ProbeResult is the outcome of an SMTP RCPT TO probe.
type ProbeResult struct {
	Status string // valid, invalid, unknown, blocked
	Note   string
}

// ProbeSMTP dials addr (host:port), sends EHLO, MAIL FROM, RCPT TO, and QUIT,
// and maps the RCPT TO response code to a verification status without sending mail.
func ProbeSMTP(ctx context.Context, addr string, dial DialFunc, probeFrom, targetEmail string) ProbeResult {
	if dial == nil {
		d := &net.Dialer{Timeout: 15 * time.Second}
		dial = d.DialContext
	}
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	r := bufio.NewReader(conn)

	// 1. Greeting must be 220.
	code, text, err := readSMTPResponse(r)
	if err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}
	if code != 220 {
		return ProbeResult{Status: "blocked", Note: fmt.Sprintf("%d %s", code, text)}
	}

	// 2. EHLO
	ehloHost := config.AppName() + ".local"
	if err := writeSMTPLine(conn, "EHLO "+ehloHost); err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}
	if _, _, err := readSMTPResponse(r); err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}

	// 3. MAIL FROM
	if err := writeSMTPLine(conn, fmt.Sprintf("MAIL FROM:<%s>", probeFrom)); err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}
	code, text, err = readSMTPResponse(r)
	if err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}
	if code < 200 || code >= 300 {
		_ = writeSMTPLine(conn, "QUIT")
		return ProbeResult{Status: "unknown", Note: fmt.Sprintf("mail_from %d %s", code, text)}
	}

	// 4. RCPT TO
	if err := writeSMTPLine(conn, fmt.Sprintf("RCPT TO:<%s>", targetEmail)); err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}
	rcptCode, rcptText, err := readSMTPResponse(r)
	if err != nil {
		return ProbeResult{Status: "blocked", Note: err.Error()}
	}

	// 5. QUIT
	_ = writeSMTPLine(conn, "QUIT")

	note := strings.TrimSpace(fmt.Sprintf("%d %s", rcptCode, rcptText))
	return ProbeResult{
		Status: mapRCPTCode(rcptCode),
		Note:   note,
	}
}

func mapRCPTCode(code int) string {
	switch code {
	case 250, 251:
		return "valid"
	case 550, 551, 553, 501, 521:
		return "invalid"
	case 450, 451, 452, 421:
		return "unknown"
	default:
		if code >= 500 && code <= 599 {
			return "invalid"
		}
		if code >= 400 && code <= 499 {
			return "unknown"
		}
		return "unknown"
	}
}

func writeSMTPLine(conn net.Conn, line string) error {
	_, err := conn.Write([]byte(line + "\r\n"))
	return err
}

// readSMTPResponse reads single-line or multi-line (NNN-... / NNN ...) SMTP replies.
func readSMTPResponse(r *bufio.Reader) (int, string, error) {
	var lastCode int
	var lines []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return 0, "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if len(line) < 3 {
			return 0, "", fmt.Errorf("short SMTP reply: %q", line)
		}
		code, err := strconv.Atoi(line[:3])
		if err != nil {
			return 0, "", fmt.Errorf("invalid SMTP reply code: %q", line)
		}
		lastCode = code
		if len(line) > 4 {
			lines = append(lines, line[4:])
		}
		// Continuation line has '-' at index 3; final line has ' ' or ends at len 3.
		if len(line) == 3 || line[3] == ' ' {
			break
		}
	}
	return lastCode, strings.Join(lines, " | "), nil
}
