package send

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/vishalpatil20/reachwell/internal/config"
)

// UnsubscribeLine is appended to every outgoing message if not already present.
const UnsubscribeLine = `If you would rather not hear from me, reply "stop" and I will not write again.`

// PreparedMessage holds the exact plain-text message ready for dry-run display or SMTP delivery.
type PreparedMessage struct {
	FromName           string
	FromAddress        string
	ToName             string
	ToAddress          string
	RecipientDomain    string
	Subject            string
	Body               string
	UnsubscribeAddress string
	MessageID          string // includes angle brackets, e.g. <hex@domain>
	RawMessageID       string // without angle brackets for go-mail
}

// AppendUnsubscribeLine appends UnsubscribeLine once if the body does not
// already contain unsubscribeAddress or the unsubscribe line (case-insensitively).
func AppendUnsubscribeLine(body, unsubscribeAddress string) string {
	trimmed := strings.TrimRight(body, " \t\r\n")
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, strings.ToLower(UnsubscribeLine)) {
		return trimmed
	}
	if unsub := strings.ToLower(strings.TrimSpace(unsubscribeAddress)); unsub != "" && strings.Contains(lower, unsub) {
		return trimmed
	}
	return trimmed + "\n\n" + UnsubscribeLine
}

// GenerateMessageID generates <32 hex chars>@<domain> using crypto/rand.
func GenerateMessageID(fromAddress string) (rawID, bracketed string, err error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate message-id: %w", err)
	}
	domain := emailDomain(fromAddress)
	if domain == "" {
		domain = "localhost"
	}
	rawID = hex.EncodeToString(buf) + "@" + domain
	return rawID, "<" + rawID + ">", nil
}

// PrepareMessage builds the PreparedMessage for one recipient.
func PrepareMessage(cfg *config.Config, toName, toAddr, websiteHost, subject, draftBody string) (*PreparedMessage, error) {
	rawID, bracketed, err := GenerateMessageID(cfg.FromAddress)
	if err != nil {
		return nil, err
	}
	finalBody := AppendUnsubscribeLine(draftBody, cfg.UnsubscribeAddress)
	rcptDom := CapDomain(toAddr, websiteHost)
	if rcptDom == "" {
		rcptDom = emailDomain(toAddr)
	}
	return &PreparedMessage{
		FromName:           cfg.FromName,
		FromAddress:        cfg.FromAddress,
		ToName:             toName,
		ToAddress:          toAddr,
		RecipientDomain:    rcptDom,
		Subject:            subject,
		Body:               finalBody,
		UnsubscribeAddress: cfg.UnsubscribeAddress,
		MessageID:          bracketed,
		RawMessageID:       rawID,
	}, nil
}

// SendOne sends a single plain-text message to a single recipient via go-mail.
// Returns the actual Message-ID header value sent.
func SendOne(ctx context.Context, cfg *config.Config, pm *PreparedMessage) (string, error) {
	password := cfg.SMTPPassword()
	if strings.TrimSpace(cfg.SMTPHost) == "" {
		return "", &config.RefusedError{Reason: "smtp_host is not configured"}
	}
	if strings.TrimSpace(cfg.SMTPUsername) == "" {
		return "", &config.RefusedError{Reason: "smtp_username is not configured"}
	}
	if password == "" {
		return "", &config.RefusedError{Reason: fmt.Sprintf("%s is not set", config.EnvSMTPPassword())}
	}

	m := mail.NewMsg(mail.WithCharset(mail.CharsetUTF8))
	if pm.FromName != "" {
		if err := m.FromFormat(pm.FromName, pm.FromAddress); err != nil {
			return "", err
		}
	} else {
		if err := m.From(pm.FromAddress); err != nil {
			return "", err
		}
	}
	if pm.ToName != "" {
		if err := m.AddToFormat(pm.ToName, pm.ToAddress); err != nil {
			return "", err
		}
	} else {
		if err := m.To(pm.ToAddress); err != nil {
			return "", err
		}
	}
	if err := m.ReplyTo(pm.FromAddress); err != nil {
		return "", err
	}
	m.Subject(pm.Subject)
	m.SetDate()
	m.SetMessageIDWithValue(pm.RawMessageID)
	if strings.TrimSpace(pm.UnsubscribeAddress) != "" {
		m.SetGenHeader(mail.HeaderListUnsubscribe, fmt.Sprintf("<mailto:%s?subject=unsubscribe>", strings.TrimSpace(pm.UnsubscribeAddress)))
	}
	m.SetBodyString(mail.TypeTextPlain, pm.Body)

	opts := []mail.Option{
		mail.WithPort(cfg.SMTPPort),
		mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(cfg.SMTPUsername),
		mail.WithPassword(password),
		mail.WithTimeout(30 * time.Second),
	}
	switch strings.ToLower(cfg.SMTPSecurity) {
	case "tls":
		opts = append(opts, mail.WithSSL())
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}

	client, err := mail.NewClient(cfg.SMTPHost, opts...)
	if err != nil {
		return "", err
	}
	if err := client.DialAndSendWithContext(ctx, m); err != nil {
		return "", err
	}

	// Read back the actual Message-ID header value sent.
	actualID := pm.MessageID
	if hdrs := m.GetGenHeader(mail.HeaderMessageID); len(hdrs) > 0 && strings.TrimSpace(hdrs[0]) != "" {
		actualID = strings.TrimSpace(hdrs[0])
	}
	return actualID, nil
}
