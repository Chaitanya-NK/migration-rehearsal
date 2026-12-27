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

var _ app.TokenStore = Accounts{}

// AddToken saves a token.
func (a Accounts) AddToken(ctx context.Context, orgID, userID string, t account.Token, tokenHash []byte) error {
	id, org, err := parseIDs(orgID, t.ID)
	if err != nil {
		return err
	}
	user, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("read user ID: %w", err)
	}
	err = a.q.CreateToken(ctx, dbgen.CreateTokenParams{
		ID: id, OrgID: org, UserID: user, Name: t.Name, TokenHash: tokenHash, Hint: t.Hint, CanRun: t.CanRun, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
	})
	if err != nil {
		return fmt.Errorf("save the token: %w", err)
	}
	return nil
}

// Tokens lists them, also those that have expired.
func (a Accounts) Tokens(ctx context.Context, orgID, userID string) ([]account.Token, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return nil, fmt.Errorf("read organization ID: %w", err)
	}
	user, err := optionalID(userID)
	if err != nil {
		return nil, err
	}
	rows, err := a.q.ListTokens(ctx, dbgen.ListTokensParams{OrgID: org, UserID: user})
	if err != nil {
		return nil, fmt.Errorf("list the tokens: %w", err)
	}
	out := make([]account.Token, 0, len(rows))
	for _, row := range rows {
		t := row.ApiToken
		out = append(out, account.Token{
			ID: t.ID.String(), Name: t.Name, Hint: t.Hint, CanRun: t.CanRun, User: row.UserName,
			CreatedAt: t.CreatedAt.UTC(), ExpiresAt: t.ExpiresAt.UTC(), UsedAt: utc(t.UsedAt),
		})
	}
	return out, nil
}

// DeleteToken returns the name of the token that is gone.
func (a Accounts) DeleteToken(ctx context.Context, orgID, userID, id string) (string, error) {
	key, org, err := parseIDs(orgID, id)
	if err != nil {
		return "", err
	}
	user, err := optionalID(userID)
	if err != nil {
		return "", err
	}
	name, err := a.q.DeleteToken(ctx, dbgen.DeleteTokenParams{ID: key, OrgID: org, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("delete the token: %w", err)
	}
	return name, nil
}

// FindToken returns the person behind a token, or nil.
func (a Accounts) FindToken(ctx context.Context, tokenHash []byte, now time.Time) (*account.Identity, error) {
	row, err := a.q.FindToken(ctx, dbgen.FindTokenParams{TokenHash: tokenHash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read the token: %w", err)
	}
	if used := row.ApiToken.UsedAt; used == nil || now.Sub(*used) > activityEvery {
		if err := a.q.SaveTokenUse(ctx, dbgen.SaveTokenUseParams{ID: row.ApiToken.ID, Now: now}); err != nil {
			return nil, fmt.Errorf("save the use of the token: %w", err)
		}
	}
	return &account.Identity{
		User: toUser(row.User), Organization: account.Organization{ID: row.Organization.ID.String(), Name: row.Organization.Name},
		Role: account.Role(row.Role).ForToken(row.ApiToken.CanRun), Token: row.ApiToken.Name,
	}, nil
}
