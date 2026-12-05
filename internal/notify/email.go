// Package notify sends the digest email and push alerts.
package notify

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTP holds mail settings. All of it comes from environment secrets.
type SMTP struct {
	Host, Port         string
	Username, Password string
	From               string   // sender address; also the visible "To"
	Recipients         []string // everyone else, sent as BCC
}

// ParseRecipients splits a comma/newline separated list, dropping blanks.
func ParseRecipients(s string) []string {
	var out []string
	for _, r := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// Send mails one message to every recipient. Recipients go only in the SMTP
// envelope, never in a header, so nobody sees anyone else's address.
// Errors never include addresses, because CI logs are public.
func (c SMTP) Send(subject, textBody, htmlBody string) error {
	if c.Host == "" || c.From == "" || len(c.Recipients) == 0 {
		return errors.New("email not configured (need SMTP_HOST, MAIL_FROM, RECIPIENTS)")
	}
	msg, err := buildMessage(c.From, subject, textBody, htmlBody)
	if err != nil {
		return err
	}
	if err := c.deliver(msg); err != nil {
		return fmt.Errorf("sending email: %s", scrub(err.Error(), c.Recipients))
	}
	return nil
}

func (c SMTP) deliver(msg []byte) error {
	port := c.Port
	if port == "" {
		port = "587"
	}
	addr := net.JoinHostPort(c.Host, port)
	tlsCfg := &tls.Config{ServerName: c.Host}

	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	if port == "465" { // implicit TLS
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer cl.Close()
	if port != "465" {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return errors.New("server does not offer STARTTLS; refusing to send password in clear")
		}
		if err := cl.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if c.Username != "" {
		if err := cl.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return err
		}
	}
	if err := cl.Mail(c.From); err != nil {
		return err
	}
	for _, r := range c.Recipients {
		if err := cl.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

func buildMessage(from, subject, text, html string) ([]byte, error) {
	boundary := randomHex(12)
	var b bytes.Buffer
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", from)
	h("To", from)
	h("Subject", mime.QEncoding.Encode("utf-8", subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", fmt.Sprintf("<%s@showtimes>", randomHex(16)))
	h("MIME-Version", "1.0")
	h("Content-Type", fmt.Sprintf(`multipart/alternative; boundary="%s"`, boundary))
	b.WriteString("\r\n")
	for _, part := range []struct{ ctype, body string }{
		{"text/plain", text},
		{"text/html", html},
	} {
		fmt.Fprintf(&b, "--%s\r\n", boundary)
		fmt.Fprintf(&b, "Content-Type: %s; charset=utf-8\r\n", part.ctype)
		b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
		qp := quotedprintable.NewWriter(&b)
		if _, err := qp.Write([]byte(part.body)); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes(), nil
}

// scrub removes any recipient address an SMTP server echoed into an error.
func scrub(s string, addrs []string) string {
	for _, a := range addrs {
		s = strings.ReplaceAll(s, a, "[recipient]")
	}
	return s
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
