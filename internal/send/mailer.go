package send

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/enrich"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

// UnsubscribeLine is the exact opt-out line required on every outgoing email.
const UnsubscribeLine = write.UnsubscribeLine

// MaxMessageBytes is the 60 KB ceiling for an outgoing cold email.
const MaxMessageBytes = 60 * 1024

// PreparedMessage holds the plain + HTML multipart message ready for dry-run display or SMTP.
type PreparedMessage struct {
	ProfileName        string
	FromName           string
	FromAddress        string
	ReplyTo            string
	ToName             string
	ToAddress          string
	RecipientDomain    string
	SiteHost           string
	CapCounted         bool
	Subject            string
	PlainBody          string
	HTMLBody           string
	ClipMP4URL         string
	ClipGIFURL         string
	UnsubscribeAddress string
	MessageID          string // includes angle brackets, e.g. <hex@domain>
	RawMessageID       string // without angle brackets for go-mail
	SizeBytes          int64
	Msg                *mail.Msg
}

// AppendUnsubscribeLine appends UnsubscribeLine once if not already present.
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
	domain := config.EmailDomain(fromAddress)
	if domain == "" {
		domain = "localhost"
	}
	rawID = hex.EncodeToString(buf) + "@" + domain
	return rawID, "<" + rawID + ">", nil
}

// BuildHTMLBody converts plainBody into minimal escaped HTML paragraphs.
// If clipGIFURL and clipMP4URL are both non-empty, inserts the linked GIF + play link
// block immediately before the unsubscribe paragraph. If no clip URLs exist, no clip
// HTML block is emitted.
func BuildHTMLBody(plainBody, clipGIFURL, clipMP4URL string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(plainBody), "\r\n", "\n")

	// Strip the plain-text "Clip: ..." / "Watch the 25 second clip: ..." lines from HTML
	// because the HTML part renders them as the linked image + play anchor when present.
	var keptLines []string
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "Clip: http") || strings.HasPrefix(trim, "Watch the 25 second clip: http") {
			continue
		}
		keptLines = append(keptLines, line)
	}
	cleaned := strings.TrimSpace(strings.Join(keptLines, "\n"))

	paras := strings.Split(cleaned, "\n\n")
	var b strings.Builder
	insertedClip := false
	hasClip := strings.TrimSpace(clipGIFURL) != "" && strings.TrimSpace(clipMP4URL) != ""

	writeClipBlock := func() {
		if !hasClip || insertedClip {
			return
		}
		insertedClip = true
		mp4 := html.EscapeString(strings.TrimSpace(clipMP4URL))
		gif := html.EscapeString(strings.TrimSpace(clipGIFURL))
		b.WriteString(fmt.Sprintf(
			`<p><a href="%s"><img src="%s" width="600" alt="A 25 second clip showing the question, the answer, and the page on your site"></a></p>`+"\n",
			mp4, gif,
		))
		b.WriteString(fmt.Sprintf(
			`<p><a href="%s">&#9654; Play the 25 second clip</a></p>`+"\n",
			mp4,
		))
	}

	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(strings.ToLower(p), strings.ToLower(UnsubscribeLine)) {
			writeClipBlock()
		}
		escaped := strings.ReplaceAll(html.EscapeString(p), "\n", "<br>\n")
		b.WriteString("<p>")
		b.WriteString(escaped)
		b.WriteString("</p>\n")
	}
	writeClipBlock()
	return strings.TrimSpace(b.String())
}

// PrepareMessage builds the go-mail Msg (multipart/alternative when clip URLs exist,
// plain-text first) and enforces the 60 KB message size limit.
func PrepareMessage(cfg *config.Config, prof config.Profile, toName, toAddr, websiteHost, subject, draftBody string, clip *store.Clip) (*PreparedMessage, error) {
	rawID, bracketed, err := GenerateMessageID(prof.FromAddress)
	if err != nil {
		return nil, err
	}

	plainBody := AppendUnsubscribeLine(draftBody, cfg.UnsubscribeAddress)
	var clipMP4URL, clipGIFURL string
	if clip != nil && clip.State == "rendered" && clip.MP4URL != "" && clip.GIFURL != "" {
		clipMP4URL = clip.MP4URL
		clipGIFURL = clip.GIFURL
	}

	replyTo := strings.TrimSpace(prof.ReplyTo)
	if replyTo == "" {
		replyTo = prof.FromAddress
	}

	m := mail.NewMsg(mail.WithCharset(mail.CharsetUTF8))
	if prof.FromName != "" {
		if err := m.FromFormat(prof.FromName, prof.FromAddress); err != nil {
			return nil, err
		}
	} else {
		if err := m.From(prof.FromAddress); err != nil {
			return nil, err
		}
	}
	if toName != "" {
		if err := m.AddToFormat(toName, toAddr); err != nil {
			return nil, err
		}
	} else {
		if err := m.To(toAddr); err != nil {
			return nil, err
		}
	}
	if err := m.ReplyTo(replyTo); err != nil {
		return nil, err
	}
	m.Subject(subject)
	m.SetDate()
	m.SetMessageIDWithValue(rawID)
	if strings.TrimSpace(cfg.UnsubscribeAddress) != "" {
		m.SetGenHeader(mail.HeaderListUnsubscribe, fmt.Sprintf("<mailto:%s?subject=unsubscribe>", strings.TrimSpace(cfg.UnsubscribeAddress)))
		m.SetGenHeader(mail.HeaderListUnsubscribePost, "List-Unsubscribe=One-Click")
	}

	// Plain part first, always.
	m.SetBodyString(mail.TypeTextPlain, plainBody)

	// HTML alternative part with linked GIF/MP4 only when clip URLs exist.
	htmlBody := ""
	if clipMP4URL != "" && clipGIFURL != "" {
		htmlBody = BuildHTMLBody(plainBody, clipGIFURL, clipMP4URL)
		m.AddAlternativeString(mail.TypeTextHTML, htmlBody)
	}

	var rendered bytes.Buffer
	sizeBytes, err := m.WriteTo(&rendered)
	if err != nil {
		return nil, fmt.Errorf("measure message: %w", err)
	}
	if sizeBytes > MaxMessageBytes {
		return nil, &config.RefusedError{
			Reason: fmt.Sprintf("the message is %d KB, which is past the size a cold email should be", (sizeBytes+1023)/1024),
		}
	}

	rcptDomain := config.EmailDomain(toAddr)
	siteHost := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(websiteHost), "www."))
	capCounted := !enrich.IsFreeMail(rcptDomain) && siteHost != ""

	return &PreparedMessage{
		ProfileName:        prof.Name,
		FromName:           prof.FromName,
		FromAddress:        prof.FromAddress,
		ReplyTo:            replyTo,
		ToName:             toName,
		ToAddress:          toAddr,
		RecipientDomain:    rcptDomain,
		SiteHost:           siteHost,
		CapCounted:         capCounted,
		Subject:            subject,
		PlainBody:          plainBody,
		HTMLBody:           htmlBody,
		ClipMP4URL:         clipMP4URL,
		ClipGIFURL:         clipGIFURL,
		UnsubscribeAddress: cfg.UnsubscribeAddress,
		MessageID:          bracketed,
		RawMessageID:       rawID,
		SizeBytes:          sizeBytes,
		Msg:                m,
	}, nil
}

// SendOne sends the prepared message via go-mail using the selected profile's SMTP settings.
func SendOne(ctx context.Context, prof config.Profile, pm *PreparedMessage) (string, error) {
	password := prof.SMTPPassword()
	if strings.TrimSpace(prof.SMTPHost) == "" {
		return "", &config.RefusedError{Reason: fmt.Sprintf("smtp_host is not configured for profile %s", prof.Name)}
	}
	if strings.TrimSpace(prof.SMTPUsername) == "" {
		return "", &config.RefusedError{Reason: fmt.Sprintf("smtp_username is not configured for profile %s", prof.Name)}
	}
	if password == "" {
		return "", &config.RefusedError{Reason: fmt.Sprintf("%s is not set", config.EnvSMTPPassword(prof.Name))}
	}

	opts := []mail.Option{
		mail.WithPort(prof.SMTPPort),
		mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(prof.SMTPUsername),
		mail.WithPassword(password),
		mail.WithTimeout(30 * time.Second),
	}
	switch strings.ToLower(prof.SMTPSecurity) {
	case "tls":
		opts = append(opts, mail.WithSSL())
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}

	client, err := mail.NewClient(prof.SMTPHost, opts...)
	if err != nil {
		return "", err
	}
	if err := client.DialAndSendWithContext(ctx, pm.Msg); err != nil {
		return "", err
	}

	actualID := pm.MessageID
	if hdrs := pm.Msg.GetGenHeader(mail.HeaderMessageID); len(hdrs) > 0 && strings.TrimSpace(hdrs[0]) != "" {
		actualID = strings.TrimSpace(hdrs[0])
	}
	return actualID, nil
}
