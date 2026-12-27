package mail

import (
	"context"
	"net"
	"net/smtp"
	"strings"
	"sync"
)

// Message is one transactional authentication email.
type Message struct {
	To      string
	Subject string
	Text    string
}

// Sender delivers one message. Implementations must not log message text.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// Memory captures messages for isolated tests.
type Memory struct {
	mu       sync.Mutex
	Messages []Message
}

func NewMemory() *Memory { return &Memory{} }

func (m *Memory) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Messages = append(m.Messages, msg)
	return nil
}

func (m *Memory) LastText() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.Messages) == 0 {
		return ""
	}
	return m.Messages[len(m.Messages)-1].Text
}

func (m *Memory) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.Messages)
}

// SMTP delivers through a local capture service such as Mailpit.
type SMTP struct {
	Host string
	Port string
	From string
}

func NewSMTP(host, port, from string) *SMTP {
	return &SMTP{Host: host, Port: port, From: from}
}

func (s *SMTP) Send(ctx context.Context, msg Message) error {
	addr := net.JoinHostPort(s.Host, s.Port)
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return errSMTP
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return errSMTP
	}
	defer client.Close()
	if err := client.Mail(s.From); err != nil {
		return errSMTP
	}
	if err := client.Rcpt(msg.To); err != nil {
		return errSMTP
	}
	writer, err := client.Data()
	if err != nil {
		return errSMTP
	}
	body := strings.Join([]string{
		"From: " + s.From,
		"To: " + msg.To,
		"Subject: " + msg.Subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		msg.Text,
	}, "\r\n")
	if _, err := writer.Write([]byte(body)); err != nil {
		return errSMTP
	}
	if err := writer.Close(); err != nil {
		return errSMTP
	}
	return client.Quit()
}

type smtpError struct{}

func (smtpError) Error() string { return "email delivery failed" }

var errSMTP = smtpError{}
