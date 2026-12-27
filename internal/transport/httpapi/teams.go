package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// session returns the secret of the session that sent this request.
func session(ctx context.Context) string {
	token, _ := ctx.Value(tokenKey).(string)
	return token
}

// SwitchTeam implements PUT /api/v1/me/organization.
func (s server) SwitchTeam(ctx context.Context, req oas.SwitchTeamRequestObject) (oas.SwitchTeamResponseObject, error) {
	if err := s.deps.Teams.Switch(ctx, session(ctx), req.Body.Id.String()); err != nil {
		return nil, err
	}
	return oas.SwitchTeam204Response{}, nil
}

// GetTeam implements GET /api/v1/team.
func (s server) GetTeam(ctx context.Context, _ oas.GetTeamRequestObject) (oas.GetTeamResponseObject, error) {
	people, err := s.deps.Teams.People(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	out := oas.GetTeam200JSONResponse{
		Members: make([]oas.TeamMember, 0, len(people.Members)), Invitations: make([]oas.Invitation, 0, len(people.Invitations)),
	}
	for _, m := range people.Members {
		out.Members = append(out.Members, oas.TeamMember{
			User: toUser(m.User), Role: oas.Role(m.Role), Rehearsals: m.Rehearsals, JoinedAt: m.JoinedAt, ActiveAt: m.ActiveAt,
		})
	}
	for _, i := range people.Invitations {
		out.Invitations = append(out.Invitations, toInvitation(i))
	}
	return out, nil
}

// ChangeRole implements PATCH /api/v1/team/members/{id}.
func (s server) ChangeRole(ctx context.Context, req oas.ChangeRoleRequestObject) (oas.ChangeRoleResponseObject, error) {
	if err := s.deps.Teams.SetRole(ctx, who(ctx), req.Id.String(), account.Role(req.Body.Role)); err != nil {
		return nil, err
	}
	return oas.ChangeRole204Response{}, nil
}

// RemoveMember implements DELETE /api/v1/team/members/{id}.
func (s server) RemoveMember(ctx context.Context, req oas.RemoveMemberRequestObject) (oas.RemoveMemberResponseObject, error) {
	if err := s.deps.Teams.Remove(ctx, who(ctx), req.Id.String()); err != nil {
		return nil, err
	}
	return oas.RemoveMember204Response{}, nil
}

// Invite implements POST /api/v1/team/invitations.
func (s server) Invite(ctx context.Context, req oas.InviteRequestObject) (oas.InviteResponseObject, error) {
	login, email := "", ""
	set(&login, req.Body.Login)
	set(&email, req.Body.Email)
	invitation, url, err := s.deps.Teams.Invite(ctx, who(ctx), account.Role(req.Body.Role), login, email)
	if err != nil {
		return nil, err
	}
	return oas.Invite201JSONResponse{Url: url, Invitation: toInvitation(invitation)}, nil
}

// RevokeInvitation implements DELETE /api/v1/team/invitations/{id}.
func (s server) RevokeInvitation(ctx context.Context, req oas.RevokeInvitationRequestObject) (oas.RevokeInvitationResponseObject, error) {
	if err := s.deps.Teams.Revoke(ctx, who(ctx), req.Id.String()); err != nil {
		return nil, err
	}
	return oas.RevokeInvitation204Response{}, nil
}

// LookAtInvitation implements POST /api/v1/invitations/look.
func (s server) LookAtInvitation(ctx context.Context, req oas.LookAtInvitationRequestObject) (oas.LookAtInvitationResponseObject, error) {
	i, err := s.deps.Teams.Look(ctx, req.Body.Token)
	if err != nil {
		return nil, err
	}
	return oas.LookAtInvitation200JSONResponse{
		Team: i.Organization.Name, Role: oas.Role(i.Role), Login: optional(i.Login), InvitedBy: optional(i.InvitedBy), ExpiresAt: i.ExpiresAt,
	}, nil
}

// AcceptInvitation implements POST /api/v1/invitations/accept.
func (s server) AcceptInvitation(ctx context.Context, req oas.AcceptInvitationRequestObject) (oas.AcceptInvitationResponseObject, error) {
	if err := s.deps.Teams.Accept(ctx, who(ctx), session(ctx), req.Body.Token); err != nil {
		return nil, err
	}
	return oas.AcceptInvitation204Response{}, nil
}

func toUser(u account.User) oas.User {
	return oas.User{
		Id: uuid.MustParse(u.ID), Name: u.DisplayName(), Login: u.Login, Email: optional(u.Email), AvatarUrl: optional(u.AvatarURL),
	}
}

func toInvitation(i account.Invitation) oas.Invitation {
	return oas.Invitation{
		Id: uuid.MustParse(i.ID), Role: oas.Role(i.Role), Login: optional(i.Login), Email: optional(i.Email), InvitedBy: optional(i.InvitedBy),
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt,
	}
}

// GetTeamSettings implements GET /api/v1/team/settings.
func (s server) GetTeamSettings(ctx context.Context, _ oas.GetTeamSettingsRequestObject) (oas.GetTeamSettingsResponseObject, error) {
	settings, err := s.deps.Teams.Settings(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	return oas.GetTeamSettings200JSONResponse{Name: settings.Name, KeepMonths: settings.KeepMonths}, nil
}

// ChangeTeamSettings implements PATCH /api/v1/team/settings.
func (s server) ChangeTeamSettings(ctx context.Context, req oas.ChangeTeamSettingsRequestObject) (oas.ChangeTeamSettingsResponseObject, error) {
	settings, err := s.deps.Teams.SetSettings(ctx, who(ctx), func(t *account.TeamSettings) {
		set(&t.Name, req.Body.Name)
		set(&t.KeepMonths, req.Body.KeepMonths)
	})
	if err != nil {
		return nil, err
	}
	return oas.ChangeTeamSettings200JSONResponse{Name: settings.Name, KeepMonths: settings.KeepMonths}, nil
}

// DeleteTeam implements DELETE /api/v1/team.
func (s server) DeleteTeam(ctx context.Context, req oas.DeleteTeamRequestObject) (oas.DeleteTeamResponseObject, error) {
	me := who(ctx)
	if err := s.deps.Teams.Delete(ctx, me, req.Body.Name); err != nil {
		return nil, err
	}
	// Its audit log is gone too, so our own log has to remember this.
	s.deps.Log.WarnContext(ctx, "team deleted", "org_id", me.Organization.ID, "user_id", me.User.ID)
	return oas.DeleteTeam204Response{}, nil
}

// GetNotifications implements GET /api/v1/me/notifications.
func (s server) GetNotifications(ctx context.Context, _ oas.GetNotificationsRequestObject) (oas.GetNotificationsResponseObject, error) {
	n, err := s.deps.Teams.Notifications(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	return oas.GetNotifications200JSONResponse(s.toNotifications(n)), nil
}

// ChangeNotifications implements PATCH /api/v1/me/notifications.
func (s server) ChangeNotifications(ctx context.Context, req oas.ChangeNotificationsRequestObject) (oas.ChangeNotificationsResponseObject, error) {
	n, err := s.deps.Teams.SetNotifications(ctx, who(ctx), func(n *account.Notifications) {
		set(&n.Dangerous, req.Body.Dangerous)
		set(&n.Mine, req.Body.Mine)
		set(&n.Failed, req.Body.Failed)
	})
	if err != nil {
		return nil, err
	}
	return oas.ChangeNotifications200JSONResponse(s.toNotifications(n)), nil
}

func (s server) toNotifications(n account.Notifications) oas.Notifications {
	return oas.Notifications{Available: s.deps.Teams.Mail, Email: optional(n.Email), Dangerous: n.Dangerous, Mine: n.Mine, Failed: n.Failed}
}
