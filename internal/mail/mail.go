// Package mail sends email over SMTP (Laravel's smtp mailer) and renders
// the IXP Manager mailable subjects/bodies.
package mail

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"ixpm/internal/config"
)

// Mailer sends messages.
type Mailer struct {
	cfg config.MailConfig
	// Identity for default From.
	FromName, FromEmail string
	// SiteName prefixes subjects.
	SiteName string
	// URL is the site URL (config identity.url) used in emails.
	URL string
}

// New builds a Mailer.
func New(cfg *config.Config) *Mailer {
	return &Mailer{cfg: cfg.Mail, FromName: cfg.Identity.Name, FromEmail: cfg.Identity.Email, SiteName: cfg.Identity.Sitename, URL: cfg.App.URL}
}

// Message is an email.
type Message struct {
	To      []string
	CC      []string
	BCC     []string
	Subject string
	Body    string // plain text
	IsHTML  bool
	// FromOverride uses a custom sender (Mail\Raw).
	FromOverride string
	// Attachments are embedded as base64 parts (LoA PDFs, port files).
	Attachments []Attachment
	fromEmail   string
}

// Attachment is a file attached to a Message.
type Attachment struct {
	Name string
	Data []byte
	MIME string
}

// Send delivers a message.
func (m *Mailer) Send(msg Message) error {
	if m.cfg.Mailer == "array" || m.cfg.Mailer == "log" {
		return nil
	}
	msg.fromEmail = m.FromEmail
	if m.cfg.Mailer == "sendmail" {
		return fmt.Errorf("mail: sendmail driver not supported; use smtp")
	}
	host := m.cfg.Host
	port := m.cfg.Port
	if port == 0 {
		port = 25
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var auth smtp.Auth
	if m.cfg.Username != "" {
		auth = smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, host)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "From: %s <%s>\r\n", m.FromName, msg.From())
	fmt.Fprintf(&sb, "To: %s\r\n", strings.Join(msg.To, ", "))
	if len(msg.CC) > 0 {
		fmt.Fprintf(&sb, "Cc: %s\r\n", strings.Join(msg.CC, ", "))
	}
	fmt.Fprintf(&sb, "Subject: %s\r\n", msg.Subject)
	fmt.Fprintf(&sb, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&sb, "MIME-Version: 1.0\r\n")
	ct := "text/plain"
	if msg.IsHTML {
		ct = "text/html"
	}
	if len(msg.Attachments) == 0 {
		fmt.Fprintf(&sb, "Content-Type: %s; charset=UTF-8\r\n", ct)
		fmt.Fprintf(&sb, "\r\n%s\r\n", msg.Body)
	} else {
		boundary := "ixpm-" + hex.EncodeToString(randomBytes(16))
		fmt.Fprintf(&sb, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n--%s\r\nContent-Type: %s; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, boundary, ct, msg.Body)
		for _, a := range msg.Attachments {
			mime := a.MIME
			if mime == "" {
				mime = "application/octet-stream"
			}
			fmt.Fprintf(&sb, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=\"%s\"\r\n\r\n", boundary, mime, a.Name, a.Name)
			enc := base64.StdEncoding.EncodeToString(a.Data)
			for i := 0; i < len(enc); i += 76 {
				end := i + 76
				if end > len(enc) {
					end = len(enc)
				}
				sb.WriteString(enc[i:end])
				sb.WriteString("\r\n")
			}
			sb.WriteString("\r\n")
		}
		fmt.Fprintf(&sb, "--%s--\r\n", boundary)
	}
	recipients := append(append([]string{}, msg.To...), msg.CC...)
	recipients = append(recipients, msg.BCC...)
	tlsEnabled := strings.EqualFold(m.cfg.Encryption, "tls") || strings.EqualFold(m.cfg.Encryption, "ssl")
	if tlsEnabled && port == 465 {
		return m.sendSSL(addr, auth, msg.From(), recipients, sb.String())
	}
	c, err := smtp.Dial(addr)
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	defer c.Close()
	if tlsEnabled {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("mail: starttls: %w", err)
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}
	if err := c.Mail(msg.From()); err != nil {
		return err
	}
	for _, r := range recipients {
		if err := c.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(sb.String())); err != nil {
		return err
	}
	return w.Close()
}

// From returns the envelope sender (set by Mailer.Send).
func (m Message) From() string {
	if m.FromOverride != "" {
		return m.FromOverride
	}
	return m.fromEmail
}

func (m *Mailer) sendSSL(addr string, auth smtp.Auth, from string, to []string, body string) error {
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: m.cfg.Host})
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	defer conn.Close()
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		return err
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(body)); err != nil {
		return err
	}
	return w.Close()
}

// Subject prefixes a subject with the site name (Laravel mailables).
func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func (m *Mailer) Subject(s string) string { return m.SiteName + " - " + s }

// SendSMTPTest sends utils:smtp-mail-test.
func (m *Mailer) SendSMTPTest(to string) error {
	return m.Send(Message{To: []string{to}, Subject: "SMTP test email from IXP Manager",
		Body: "This is a test email from IXP Manager.\n\nIf you received this, your SMTP settings are working.\n"})
}

// WelcomeUser renders the new user welcome email (Mail\User\UserCreated,
// views/user/emails/welcome.blade.php): account details plus a password
// reset button.
func (m *Mailer) WelcomeUser(to, name, username, resetURL string, resend bool) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s - Your Access Details\n\nTo whom it may concern,\n\n", m.SiteName)
	if resend {
		sb.WriteString("**This email is being sent to you because either you requested a reminder of your account details or an administrator thought it appropriate to send you a reminder.**\n\n")
	} else {
		fmt.Fprintf(&sb, "A new user account has been created for you on the %s.\n\n", m.SiteName)
	}
	sb.WriteString("You can login to your account using the following details:\n\n")
	fmt.Fprintf(&sb, "URL:      %s\nUsername: %s\nPassword: (see below)\n\n", m.URL, username)
	sb.WriteString("Once logged in, you will have access to a number of features including:\n\n")
	sb.WriteString("* list of IXP members and peering contact details;\n* the peering manager tool;\n* your port and member to member traffic graphs;\n")
	sb.WriteString("* ability to view and edit your company details;\n* your port configuration details;\n* the peering matrix;\n* route server, AS112 and other service information.\n\n")
	fmt.Fprintf(&sb, "If you require any assistance, please contact %s on %s.\n\n## Getting Your Password\n\nTo set your password, please use following link:\n\n%s\n\n",
		m.FromName, m.FromEmail, resetURL)
	fmt.Fprintf(&sb, "Thanks and kind regards,\n\n%s\n%s\n", m.FromName, m.FromEmail)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Your Access Details"), Body: sb.String()})
}

// ForgotPassword renders Mail\Auth\ForgotPassword.
func (m *Mailer) ForgotPassword(to, name, resetURL string) error {
	body := fmt.Sprintf("Hello %s,\n\nYou are receiving this email because we received a password reset request for your account.\n\nReset your password:\n%s\n\nIf you did not request a password reset, no further action is required.\n\nRegards,\n%s\n", name, resetURL, m.SiteName)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Password Reset Information "), Body: body})
}

// ForgotUsername renders Mail\Auth\ForgotUsername.
func (m *Mailer) ForgotUsername(to string, usernames []string) error {
	body := fmt.Sprintf("Hello,\n\nYou requested your username(s) for %s:\n\n%s\n\nRegards,\n%s\n", m.SiteName, strings.Join(usernames, "\n"), m.SiteName)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Your Accounts "), Body: body})
}

// PasswordReset renders Mail\Auth\PasswordReset.
func (m *Mailer) PasswordReset(to, name string) error {
	body := fmt.Sprintf("Hello %s,\n\nYour password has been reset.\n\nRegards,\n%s\n", name, m.SiteName)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Your Password Has Been Reset"), Body: body})
}

// TwoFactorLocked renders Mail\Auth\TwoFactorLocked.
func (m *Mailer) TwoFactorLocked(to, name string) error {
	body := fmt.Sprintf("Hello %s,\n\nYour account has been temporarily restricted due to repeated two-factor authentication failures.\n\nPlease contact your administrator.\n\nRegards,\n%s\n", name, m.SiteName)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Account Restricted"), Body: body})
}

// LoginsThrottled renders Mail\Auth\LoginsThrottled.
func (m *Mailer) LoginsThrottled(to, name string) error {
	body := fmt.Sprintf("Hello %s,\n\nWe have detected multiple failed login attempts for your account and logins have been throttled.\n\nIf this was you, please wait before trying again. Otherwise, please contact your administrator.\n\nRegards,\n%s\n", name, m.SiteName)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Logins Throttled"), Body: body})
}

// APIKeyExpiringSoon renders Mail\ApiKey\ExpiringSoon.
func (m *Mailer) APIKeyExpiringSoon(to, name string, keys []string) error {
	body := fmt.Sprintf("Hello %s,\n\nThe following API keys will expire in 14 days:\n\n%s\n\nPlease rotate them if still required.\n\nRegards,\n%s\n", name, strings.Join(keys, "\n"), m.SiteName)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("API key expiry reminder"), Body: body})
}

// Alert renders Mail\Alert (operator alerts, e.g. IRRDB update failures).
func (m *Mailer) Alert(to, alert string, exception error) error {
	body := fmt.Sprintf("IXP Manager Alert\n\n%s\n\n%s\n", alert, exception)
	return m.Send(Message{To: []string{to}, Subject: m.Subject("Alert"), Body: body})
}

// Raw sends arbitrary content (Mail\Raw).
func (m *Mailer) Raw(to, from, subject, content string) error {
	return m.Send(Message{To: []string{to}, Subject: subject, Body: content, FromOverride: from})
}
