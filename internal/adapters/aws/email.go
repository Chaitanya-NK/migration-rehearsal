package aws

import (
	"context"
	"fmt"
	"net/mail"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
)

// Mailer sends emails with SES. It implements app.Mailer.
type Mailer struct {
	settings Settings
	from     string
	mu       sync.Mutex
	client   *sesv2.Client // nil until the first email, and after a problem
}

// NewMailer does not sign in yet, so a worker can start without the network.
func NewMailer(s Settings, from string) *Mailer {
	return &Mailer{settings: s, from: (&mail.Address{Name: "Migration Rehearsal", Address: from}).String()}
}

// Send hands an email to SES.
func (m *Mailer) Send(ctx context.Context, email message.Email) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == nil {
		cfg, err := connect(ctx, m.settings)
		if err != nil {
			return err
		}
		m.client = sesv2.NewFromConfig(cfg)
	}
	content := func(text string) *types.Content {
		return &types.Content{Data: aws.String(text), Charset: aws.String("UTF-8")}
	}
	_, err := m.client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: &m.from, Destination: &types.Destination{ToAddresses: []string{email.To}},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: content(email.Subject), Body: &types.Body{Text: content(email.Text), Html: content(email.HTML)},
		}},
	})
	if err != nil {
		m.client = nil // somebody may sign in again before the next attempt
		return fmt.Errorf("send with SES: %w", err)
	}
	return nil
}
