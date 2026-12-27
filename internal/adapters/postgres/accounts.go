package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
)

// Accounts implements app.AccountStore.
type Accounts struct {
	db beginner
	q  *dbgen.Queries
}

// NewAccounts returns a store that uses db.
func NewAccounts(db beginner) Accounts { return Accounts{db: db, q: dbgen.New(db)} }

// SignIn saves the user, the organization if they have none, and the session.
func (a Accounts) SignIn(ctx context.Context, in app.SignIn) error {
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		q := a.q.WithTx(tx)
		u := in.User
		// This also locks the user, so two sign-ins at once cannot make two organizations.
		userID, err := q.SaveUser(ctx, dbgen.SaveUserParams{
			ID: uuid.MustParse(u.ID), GithubID: u.GitHubID, Login: u.Login, Name: u.DisplayName(),
			Email: u.Email, AvatarUrl: u.AvatarURL, CreatedAt: in.Now,
		})
		if err != nil {
			return fmt.Errorf("save the user: %w", err)
		}
		var org *uuid.UUID // nil for the one where they worked last
		if in.InvitationHash != nil {
			joined, err := join(ctx, q, in.InvitationHash, userID, in.Now)
			if err != nil {
				return err
			}
			org = &joined
		} else if err := ensureOrganization(ctx, q, userID, in); err != nil {
			return err
		}
		if err := q.DeleteOldSessions(ctx, in.Now); err != nil {
			return fmt.Errorf("delete old sessions: %w", err)
		}
		err = q.CreateSession(ctx, dbgen.CreateSessionParams{TokenHash: in.TokenHash, UserID: userID, OrgID: org, CreatedAt: in.Now, ExpiresAt: in.ExpiresAt})
		if err != nil {
			return fmt.Errorf("save the session: %w", err)
		}
		return nil
	})
}

func ensureOrganization(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, in app.SignIn) error {
	n, err := q.CountMemberships(ctx, userID)
	if err != nil {
		return fmt.Errorf("count the organizations of the user: %w", err)
	}
	if n > 0 {
		return nil
	}
	org, err := q.FindAbandonedOrganization(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		org = uuid.MustParse(in.NewOrganization.ID)
		err = q.CreateOrganization(ctx, dbgen.CreateOrganizationParams{ID: org, Name: in.NewOrganization.Name, CreatedAt: in.Now})
	}
	if err != nil {
		return fmt.Errorf("find or create an organization: %w", err)
	}
	err = q.AddMember(ctx, dbgen.AddMemberParams{OrgID: org, UserID: userID, Role: string(account.Owner), CreatedAt: in.Now})
	if err != nil {
		return fmt.Errorf("add the owner: %w", err)
	}
	return nil
}

// Find returns whoever has this session, or nil.
func (a Accounts) Find(ctx context.Context, tokenHash []byte, now time.Time) (*account.Identity, error) {
	row, err := a.q.GetSession(ctx, dbgen.GetSessionParams{TokenHash: tokenHash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read the session: %w", err)
	}
	if row.ActiveAt == nil || now.Sub(*row.ActiveAt) > activityEvery {
		err := a.q.SaveActivity(ctx, dbgen.SaveActivityParams{OrgID: row.Organization.ID, UserID: row.User.ID, Now: now})
		if err != nil {
			return nil, fmt.Errorf("save the activity: %w", err)
		}
	}
	return &account.Identity{
		User:         toUser(row.User),
		Organization: account.Organization{ID: row.Organization.ID.String(), Name: row.Organization.Name},
		Role:         account.Role(row.Role),
	}, nil
}

// activityEvery keeps us from writing something for every request.
const activityEvery = 5 * time.Minute

// Invited reports whether an invitation brought somebody to one of their teams.
func (a Accounts) Invited(ctx context.Context, gitHubID int64) (bool, error) {
	yes, err := a.q.IsInvited(ctx, gitHubID)
	if err != nil {
		return false, fmt.Errorf("look for an invitation: %w", err)
	}
	return yes, nil
}

// SignOut deletes a session.
func (a Accounts) SignOut(ctx context.Context, tokenHash []byte) error {
	if err := a.q.DeleteSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("delete the session: %w", err)
	}
	return nil
}
