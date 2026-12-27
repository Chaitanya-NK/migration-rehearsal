package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Mail implements app.MailStore.
type Mail struct {
	db beginner
	q  *dbgen.Queries
}

// NewMail returns a store that uses db.
func NewMail(db beginner) Mail { return Mail{db: db, q: dbgen.New(db)} }

func addEmail(ctx context.Context, q *dbgen.Queries, m message.Email, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("make an ID: %w", err)
	}
	err = q.AddEmail(ctx, dbgen.AddEmailParams{ID: id, Recipient: m.To, Subject: m.Subject, BodyText: m.Text, BodyHtml: m.HTML, CreatedAt: now})
	if err != nil {
		return fmt.Errorf("save the email: %w", err)
	}
	return nil
}

// ClaimEmail takes an email that is due.
func (s Mail) ClaimEmail(ctx context.Context, now time.Time) (*message.Email, error) {
	row, err := s.q.ClaimEmail(ctx, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("claim an email: %w", err)
	}
	return &message.Email{ID: row.ID.String(), To: row.Recipient, Subject: row.Subject, Text: row.BodyText, HTML: row.BodyHtml, Attempts: int(row.Attempts)}, nil
}

// DeleteEmail forgets an email.
func (s Mail) DeleteEmail(ctx context.Context, id string) error {
	key, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("read email ID: %w", err)
	}
	if err := s.q.DeleteEmail(ctx, key); err != nil {
		return fmt.Errorf("delete the email: %w", err)
	}
	return nil
}

// SpreadNews writes to everybody who wants to know about one rehearsal.
func (s Mail) SpreadNews(ctx context.Context, now time.Time, write func(message.News, string) (message.Email, error)) (found bool, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		id, err := q.TakeNews(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("take the news: %w", err)
		}
		found = true
		readers, err := q.ListNewsReaders(ctx, id)
		if err != nil {
			return fmt.Errorf("list the readers: %w", err)
		}
		if len(readers) == 0 {
			return nil
		}
		news, err := readNews(ctx, q, id)
		if err != nil {
			return err
		}
		for _, to := range readers {
			m, err := write(news, to)
			if err != nil {
				return err
			}
			if m.To == "" {
				continue
			}
			if err := addEmail(ctx, q, m, now); err != nil {
				return err
			}
		}
		return nil
	})
	return found, err //nolint:wrapcheck // the errors inside say what happened
}

func readNews(ctx context.Context, q *dbgen.Queries, id uuid.UUID) (message.News, error) {
	row, err := q.GetNews(ctx, id)
	if err != nil {
		return message.News{}, fmt.Errorf("read the rehearsal: %w", err)
	}
	news := message.News{
		Team: row.Team, StartedBy: row.StartedBy,
		Rehearsal: rehearsal.Rehearsal{
			ID: row.ID.String(), Spec: rehearsal.Spec{Name: row.Name}, Project: row.Project, Status: rehearsal.Status(row.Status),
			Verdict: rehearsal.Verdict(row.Verdict), Problem: row.Problem, LongestWaitMs: row.LongestWaitMs,
			PullRequest: pullRequest(row.Repository, row.PullNumber, ""),
		},
	}
	if err := json.Unmarshal(row.Report, &news.Report); err != nil { // null leaves it nil
		return news, fmt.Errorf("understand the report: %w", err)
	}
	return news, nil
}

// Notifications reads what somebody wants to hear about.
func (a Accounts) Notifications(ctx context.Context, orgID, userID string) (account.Notifications, error) {
	user, org, err := parseIDs(orgID, userID)
	if err != nil {
		return account.Notifications{}, err
	}
	row, err := a.q.GetNotifications(ctx, dbgen.GetNotificationsParams{OrgID: org, UserID: user})
	if err != nil {
		return account.Notifications{}, fmt.Errorf("read the notifications: %w", err)
	}
	return account.Notifications{Email: row.Email, Dangerous: row.TellDangerous, Mine: row.TellMine, Failed: row.TellFailed}, nil
}

// SetNotifications saves it.
func (a Accounts) SetNotifications(ctx context.Context, orgID, userID string, n account.Notifications) error {
	user, org, err := parseIDs(orgID, userID)
	if err != nil {
		return err
	}
	err = a.q.SetNotifications(ctx, dbgen.SetNotificationsParams{OrgID: org, UserID: user, TellDangerous: n.Dangerous, TellMine: n.Mine, TellFailed: n.Failed})
	if err != nil {
		return fmt.Errorf("save the notifications: %w", err)
	}
	return nil
}
