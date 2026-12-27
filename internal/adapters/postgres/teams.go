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
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
)

var _ app.TeamStore = Accounts{}

// Members returns everybody in an organization.
func (a Accounts) Members(ctx context.Context, orgID string) ([]account.TeamMember, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return nil, fmt.Errorf("read organization ID: %w", err)
	}
	rows, err := a.q.ListMembers(ctx, org)
	if err != nil {
		return nil, fmt.Errorf("list the members: %w", err)
	}
	out := make([]account.TeamMember, 0, len(rows))
	for _, row := range rows {
		out = append(out, account.TeamMember{
			User: toUser(row.User), Role: account.Role(row.Role), Rehearsals: int(row.Rehearsals), JoinedAt: row.JoinedAt.UTC(), ActiveAt: utc(row.ActiveAt),
		})
	}
	return out, nil
}

// Invitations returns the links that still work.
func (a Accounts) Invitations(ctx context.Context, orgID string, now time.Time) ([]account.Invitation, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return nil, fmt.Errorf("read organization ID: %w", err)
	}
	rows, err := a.q.ListInvitations(ctx, dbgen.ListInvitationsParams{OrgID: org, Now: now})
	if err != nil {
		return nil, fmt.Errorf("list the invitations: %w", err)
	}
	out := make([]account.Invitation, 0, len(rows))
	for _, row := range rows {
		out = append(out, toInvitation(row.Invitation, "", row.InvitedBy))
	}
	return out, nil
}

// SetRole changes a role, but never takes away the last owner.
func (a Accounts) SetRole(ctx context.Context, orgID, userID string, role account.Role) error {
	return a.changeMember(ctx, orgID, userID, role == account.Owner, func(q *dbgen.Queries, org, user uuid.UUID) error {
		return q.SetRole(ctx, dbgen.SetRoleParams{OrgID: org, UserID: user, Role: string(role)})
	})
}

// Remove takes somebody out, but never the last owner.
func (a Accounts) Remove(ctx context.Context, orgID, userID string) error {
	return a.changeMember(ctx, orgID, userID, false, func(q *dbgen.Queries, org, user uuid.UUID) error {
		return q.DeleteMember(ctx, dbgen.DeleteMemberParams{OrgID: org, UserID: user})
	})
}

func (a Accounts) changeMember(ctx context.Context, orgID, userID string, staysOwner bool, change func(*dbgen.Queries, uuid.UUID, uuid.UUID) error) error {
	user, org, err := parseIDs(orgID, userID)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		q := a.q.WithTx(tx)
		if _, err := q.LockOrganization(ctx, org); err != nil {
			return fmt.Errorf("lock the organization: %w", err)
		}
		role, err := q.GetRole(ctx, dbgen.GetRoleParams{OrgID: org, UserID: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrNoMember
		}
		if err != nil {
			return fmt.Errorf("read the role: %w", err)
		}
		if account.Role(role) == account.Owner && !staysOwner {
			owners, err := q.CountOwners(ctx, org)
			if err != nil {
				return fmt.Errorf("count the owners: %w", err)
			}
			if owners < 2 {
				return app.ErrLastOwner
			}
		}
		if err := change(q, org, user); err != nil {
			return fmt.Errorf("change the member: %w", err)
		}
		return nil
	})
}

// Invite saves an invitation, and forgets those that are too old.
func (a Accounts) Invite(ctx context.Context, in account.Invitation, createdBy string, tokenHash []byte, email *message.Email) error {
	id, org, err := parseIDs(in.Organization.ID, in.ID)
	if err != nil {
		return err
	}
	by, err := optionalID(createdBy)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		q := a.q.WithTx(tx)
		if err := q.DeleteOldInvitations(ctx, in.CreatedAt); err != nil {
			return fmt.Errorf("delete old invitations: %w", err)
		}
		if _, err := q.LockOrganization(ctx, org); err != nil {
			return fmt.Errorf("lock the organization: %w", err)
		}
		n, err := q.CountInvitations(ctx, org)
		if err != nil {
			return fmt.Errorf("count the invitations: %w", err)
		}
		if n >= app.MaxInvitations {
			return app.ErrManyInvitations
		}
		err = q.CreateInvitation(ctx, dbgen.CreateInvitationParams{
			ID: id, OrgID: org, TokenHash: tokenHash, Role: string(in.Role), Login: in.Login, Email: in.Email,
			CreatedBy: by, CreatedAt: in.CreatedAt, ExpiresAt: in.ExpiresAt,
		})
		if err != nil {
			return fmt.Errorf("save the invitation: %w", err)
		}
		if email == nil {
			return nil
		}
		return addEmail(ctx, q, *email, in.CreatedAt)
	})
}

// Revoke deletes an invitation.
func (a Accounts) Revoke(ctx context.Context, orgID, id string) (bool, error) {
	key, org, err := parseIDs(orgID, id)
	if err != nil {
		return false, err
	}
	n, err := a.q.DeleteInvitation(ctx, dbgen.DeleteInvitationParams{ID: key, OrgID: org})
	if err != nil {
		return false, fmt.Errorf("delete the invitation: %w", err)
	}
	return n > 0, nil
}

// FindInvitation returns nil when the link does not work.
func (a Accounts) FindInvitation(ctx context.Context, tokenHash []byte, now time.Time) (*account.Invitation, error) {
	row, err := a.q.FindInvitation(ctx, dbgen.FindInvitationParams{TokenHash: tokenHash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read the invitation: %w", err)
	}
	in := toInvitation(row.Invitation, row.Organization, row.InvitedBy)
	return &in, nil
}

// Accept lets a user join, and moves their session there.
func (a Accounts) Accept(ctx context.Context, tokenHash, sessionHash []byte, userID string, now time.Time) error {
	user, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("read user ID: %w", err)
	}
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		q := a.q.WithTx(tx)
		org, err := join(ctx, q, tokenHash, user, now)
		if err != nil {
			return err
		}
		if _, err := q.SetSessionOrganization(ctx, dbgen.SetSessionOrganizationParams{TokenHash: sessionHash, OrgID: org}); err != nil {
			return fmt.Errorf("move the session: %w", err)
		}
		return nil
	})
}

// join uses up an invitation, unless the user is in that organization already.
func join(ctx context.Context, q *dbgen.Queries, tokenHash []byte, user uuid.UUID, now time.Time) (uuid.UUID, error) {
	found, err := q.FindInvitation(ctx, dbgen.FindInvitationParams{TokenHash: tokenHash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, app.ErrInvitation
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("read the invitation: %w", err)
	}
	org := found.Invitation.OrgID
	_, err = q.GetRole(ctx, dbgen.GetRoleParams{OrgID: org, UserID: user})
	if err == nil {
		return org, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("read the role: %w", err)
	}
	used, err := q.UseInvitation(ctx, dbgen.UseInvitationParams{TokenHash: tokenHash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, app.ErrInvitation
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("use the invitation: %w", err)
	}
	if err := q.AddMember(ctx, dbgen.AddMemberParams{OrgID: org, UserID: user, Role: used.Role, Invited: true, CreatedAt: now}); err != nil {
		return uuid.Nil, fmt.Errorf("add the member: %w", err)
	}
	return org, nil
}

// Teams returns the organizations of a user.
func (a Accounts) Teams(ctx context.Context, userID string) ([]account.Team, error) {
	user, err := uuid.Parse(userID)
	if err != nil {
		return nil, fmt.Errorf("read user ID: %w", err)
	}
	rows, err := a.q.ListTeams(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("list the teams: %w", err)
	}
	out := make([]account.Team, 0, len(rows))
	for _, row := range rows {
		out = append(out, account.Team{Organization: account.Organization{ID: row.Organization.ID.String(), Name: row.Organization.Name}, Role: account.Role(row.Role)})
	}
	return out, nil
}

// Switch moves a session to another organization of the same user.
func (a Accounts) Switch(ctx context.Context, sessionHash []byte, orgID string) (bool, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return false, fmt.Errorf("read organization ID: %w", err)
	}
	n, err := a.q.SetSessionOrganization(ctx, dbgen.SetSessionOrganizationParams{TokenHash: sessionHash, OrgID: org})
	if err != nil {
		return false, fmt.Errorf("move the session: %w", err)
	}
	return n > 0, nil
}

func toInvitation(row dbgen.Invitation, organization, invitedBy string) account.Invitation {
	return account.Invitation{
		ID: row.ID.String(), Organization: account.Organization{ID: row.OrgID.String(), Name: organization}, Role: account.Role(row.Role),
		Login: row.Login, Email: row.Email, InvitedBy: invitedBy, CreatedAt: row.CreatedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC(),
	}
}

func toUser(row dbgen.User) account.User {
	return account.User{ID: row.ID.String(), Profile: account.Profile{
		GitHubID: row.GithubID, Login: row.Login, Name: row.Name, Email: row.Email, AvatarURL: row.AvatarUrl,
	}}
}

// Settings reads what the owners have decided.
func (a Accounts) Settings(ctx context.Context, orgID string) (account.TeamSettings, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return account.TeamSettings{}, fmt.Errorf("read organization ID: %w", err)
	}
	row, err := a.q.GetTeamSettings(ctx, org)
	if err != nil {
		return account.TeamSettings{}, fmt.Errorf("read the settings: %w", err)
	}
	return account.TeamSettings{Name: row.Name, KeepMonths: int(row.KeepMonths)}, nil
}

// SetSettings saves them.
func (a Accounts) SetSettings(ctx context.Context, orgID string, s account.TeamSettings) error {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return fmt.Errorf("read organization ID: %w", err)
	}
	err = a.q.SetTeamSettings(ctx, dbgen.SetTeamSettingsParams{ID: org, Name: s.Name, KeepMonths: int32(s.KeepMonths)}) //nolint:gosec // validated, so it is small
	if err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	return nil
}

// Delete removes an organization with everything in it.
func (a Accounts) Delete(ctx context.Context, orgID string) error {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return fmt.Errorf("read organization ID: %w", err)
	}
	if _, err := a.q.DeleteOrganization(ctx, org); err != nil {
		return fmt.Errorf("delete the organization: %w", err)
	}
	return nil
}
