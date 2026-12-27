package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
)

// Mailer sends one email.
type Mailer interface {
	Send(ctx context.Context, email message.Email) error
}

// MailStore keeps what we still have to send.
type MailStore interface {
	// ClaimEmail returns nil when there is nothing to do. Unless DeleteEmail follows,
	// somebody tries again later.
	ClaimEmail(ctx context.Context, now time.Time) (*message.Email, error)
	DeleteEmail(ctx context.Context, id string) error
	// SpreadNews takes a rehearsal that has just ended, and saves what write returns for
	// each address. It reports whether there was one. It does all of it or nothing.
	SpreadNews(ctx context.Context, now time.Time, write func(n message.News, to string) (message.Email, error)) (bool, error)
}

// Post sends emails in the background, so that nobody has to wait for them.
type Post struct {
	Store  MailStore
	Mailer Mailer // nil if this server sends no emails
	Site   string // the address of the console
	Now    Clock
	Log    *slog.Logger
	Poll   time.Duration
}

const maxMailAttempts = 8 // over about three hours

// Run works until ctx ends.
func (p Post) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		for _, step := range []func(context.Context) (bool, error){p.Spread, p.Send} {
			for more := true; more && ctx.Err() == nil; {
				var err error
				if more, err = step(ctx); err != nil {
					if ctx.Err() == nil {
						p.Log.WarnContext(ctx, "email", "error", err)
					}
					break
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(p.Poll):
		}
	}
	return nil
}

// Spread writes the emails about one rehearsal. Without a mailer it only forgets the
// news, so that nobody gets old ones when we have a mailer again.
func (p Post) Spread(ctx context.Context) (bool, error) {
	return p.Store.SpreadNews(ctx, p.Now(), func(n message.News, to string) (message.Email, error) {
		if p.Mailer == nil {
			return message.Email{}, nil
		}
		return message.RehearsalOver(n, to, p.Site)
	})
}

// Send sends one email. It reports whether there was one.
func (p Post) Send(ctx context.Context) (bool, error) {
	if p.Mailer == nil {
		return false, nil
	}
	email, err := p.Store.ClaimEmail(ctx, p.Now())
	if err != nil || email == nil {
		return false, err
	}
	// Our log gets the ID only. The address is private, and a link may be a secret.
	if err := p.Mailer.Send(ctx, *email); err != nil {
		if ctx.Err() != nil || email.Attempts < maxMailAttempts {
			p.Log.WarnContext(ctx, "could not send an email", "email_id", email.ID, "attempt", email.Attempts, "error", err)
			return true, nil
		}
		p.Log.ErrorContext(ctx, "gave up on an email", "email_id", email.ID, "error", err)
	} else {
		p.Log.InfoContext(ctx, "sent an email", "email_id", email.ID)
	}
	return true, p.Store.DeleteEmail(ctx, email.ID)
}

// Notifications returns what somebody wants to hear about.
func (t Teams) Notifications(ctx context.Context, who account.Identity) (account.Notifications, error) {
	return t.Store.Notifications(ctx, who.Organization.ID, who.User.ID)
}

// SetNotifications changes it. The change gets the old ones.
func (t Teams) SetNotifications(ctx context.Context, who account.Identity, change func(*account.Notifications)) (account.Notifications, error) {
	n, err := t.Store.Notifications(ctx, who.Organization.ID, who.User.ID)
	if err != nil {
		return n, err
	}
	change(&n)
	return n, t.Store.SetNotifications(ctx, who.Organization.ID, who.User.ID, n)
}
