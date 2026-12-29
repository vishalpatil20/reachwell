package track

import (
	"bytes"
	"fmt"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// FetchUnseen connects to the IMAP server over TLS, selects mailbox read-only,
// searches unseen messages since `since`, and fetches envelopes, headers, and
// a body text prefix using BODY.PEEK so the \Seen flag is never modified.
func FetchUnseen(host string, port int, username, password, mailbox string, since time.Time, dryRun bool) (int, []Message, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	client, err := imapclient.DialTLS(addr, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("imap dial %s: %w", addr, err)
	}
	defer func() {
		_ = client.Logout().Wait()
		_ = client.Close()
	}()

	if err := client.Login(username, password).Wait(); err != nil {
		return 0, nil, fmt.Errorf("imap login: %w", err)
	}

	if mailbox == "" {
		mailbox = "INBOX"
	}
	if _, err := client.Select(mailbox, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return 0, nil, fmt.Errorf("imap select %s: %w", mailbox, err)
	}

	searchData, err := client.UIDSearch(&imap.SearchCriteria{
		NotFlag: []imap.Flag{imap.FlagSeen},
		Since:   since,
	}, nil).Wait()
	if err != nil {
		return 0, nil, fmt.Errorf("imap search: %w", err)
	}

	uids := searchData.AllUIDs()
	if dryRun || len(uids) == 0 {
		return len(uids), nil, nil
	}

	var uidSet imap.UIDSet
	for _, u := range uids {
		uidSet.AddNum(u)
	}

	headerSec := &imap.FetchItemBodySection{
		Specifier: imap.PartSpecifierHeader,
		Peek:      true,
	}
	textSec := &imap.FetchItemBodySection{
		Specifier: imap.PartSpecifierText,
		Partial:   &imap.SectionPartial{Offset: 0, Size: 2048},
		Peek:      true,
	}

	buffers, err := client.Fetch(uidSet, &imap.FetchOptions{
		Envelope:     true,
		InternalDate: true,
		UID:          true,
		BodySection:  []*imap.FetchItemBodySection{headerSec, textSec},
	}).Collect()
	if err != nil {
		return len(uids), nil, fmt.Errorf("imap fetch: %w", err)
	}

	var msgs []Message
	for _, buf := range buffers {
		rawHdr := buf.FindBodySection(headerSec)
		rawText := buf.FindBodySection(textSec)

		var hdr mail.Header
		if len(rawHdr) > 0 {
			if parsed, err := mail.ReadMessage(bytes.NewReader(append(rawHdr, []byte("\r\n")...))); err == nil {
				hdr = parsed.Header
			}
		}

		m := Message{
			ReceivedAt: buf.InternalDate,
			Headers:    hdr,
			Body:       string(rawText),
		}

		if buf.Envelope != nil {
			m.Subject = buf.Envelope.Subject
			m.MessageID = normalizeMsgID(buf.Envelope.MessageID)
			if len(buf.Envelope.InReplyTo) > 0 {
				m.InReplyTo = normalizeMsgID(buf.Envelope.InReplyTo[0])
			}
			if len(buf.Envelope.From) > 0 {
				m.FromAddress = strings.ToLower(strings.TrimSpace(buf.Envelope.From[0].Addr()))
			}
			if m.ReceivedAt.IsZero() && !buf.Envelope.Date.IsZero() {
				m.ReceivedAt = buf.Envelope.Date
			}
		}

		if hdr != nil {
			if m.MessageID == "" {
				m.MessageID = normalizeMsgID(hdr.Get("Message-ID"))
			}
			if m.InReplyTo == "" {
				m.InReplyTo = normalizeMsgID(hdr.Get("In-Reply-To"))
			}
			if m.Subject == "" {
				m.Subject = hdr.Get("Subject")
			}
			if m.FromAddress == "" {
				if addr, err := mail.ParseAddress(hdr.Get("From")); err == nil {
					m.FromAddress = strings.ToLower(strings.TrimSpace(addr.Address))
				}
			}
			if refs := strings.Fields(hdr.Get("References")); len(refs) > 0 {
				for _, r := range refs {
					if nr := normalizeMsgID(r); nr != "" {
						m.References = append(m.References, nr)
					}
				}
			}
		}

		if m.MessageID == "" {
			m.MessageID = fmt.Sprintf("<imap-uid-%d@local>", buf.UID)
		}
		msgs = append(msgs, m)
	}

	return len(uids), msgs, nil
}

func normalizeMsgID(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "<") {
		s = "<" + s
	}
	if !strings.HasSuffix(s, ">") {
		s = s + ">"
	}
	return s
}
