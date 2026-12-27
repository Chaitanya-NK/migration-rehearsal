package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// What a TeamStore returns when a change is not possible.
var (
	ErrNoMember = apperr.New(apperr.KindNotFound, "member_not_found", "This person is not in the team.")
	// ErrManyInvitations keeps a team from sending emails to strangers without end.
	ErrManyInvitations = apperr.New(apperr.KindConflict, "many_invitations", "There are 50 open invitations already. Revoke some first.")
	ErrLastOwner       = apperr.New(apperr.KindConflict, "last_owner", "A team needs an owner. Make somebody else an owner first.")
)

// TeamStore keeps the people of an organization, and the invitations.
type TeamStore interface {
	Members(ctx context.Context, orgID string) ([]account.TeamMember, error)
	// Invitations returns those that still work, newest first.
	Invitations(ctx context.Context, orgID string, now time.Time) ([]account.Invitation, error)
	// SetRole returns ErrNoMember or ErrLastOwner if it is not possible. So does Remove.
	SetRole(ctx context.Context, orgID, userID string, role account.Role) error
	Remove(ctx context.Context, orgID, userID string) error
	// Invite also saves the email, if there is one. It returns ErrManyInvitations when
	// too many links are open.
	Invite(ctx context.Context, in account.Invitation, createdBy string, tokenHash []byte, email *message.Email) error
	Notifications(ctx context.Context, orgID, userID string) (account.Notifications, error)
	SetNotifications(ctx context.Context, orgID, userID string, n account.Notifications) error
	// Revoke reports whether there was such an invitation.
	Revoke(ctx context.Context, orgID, id string) (bool, error)
	// FindInvitation is the same as in AccountStore.
	FindInvitation(ctx context.Context, tokenHash []byte, now time.Time) (*account.Invitation, error)
	// Accept uses up the invitation and moves the session to that team. Somebody who
	// is in the team already keeps their role, and the invitation stays. It returns
	// ErrInvitation if somebody was quicker.
	Accept(ctx context.Context, tokenHash, sessionHash []byte, userID string, now time.Time) error
	Settings(ctx context.Context, orgID string) (account.TeamSettings, error)
	SetSettings(ctx context.Context, orgID string, s account.TeamSettings) error
	// Delete removes the organization with everything in it.
	Delete(ctx context.Context, orgID string) error
	// Teams returns all organizations of somebody.
	Teams(ctx context.Context, userID string) ([]account.Team, error)
	// Switch reports whether the owner of the session belongs to that organization.
	Switch(ctx context.Context, sessionHash []byte, orgID string) (bool, error)
}

// Teams manages who works together.
type Teams struct {
	Store TeamStore
	Now   Clock
	NewID func() string
	Site  string // the address of the console
	Audit Audit
	// Mail says whether this server can send emails.
	Mail bool
}

// People is everybody in a team, and everybody who may still join.
type People struct {
	Members     []account.TeamMember
	Invitations []account.Invitation // only for owners
}

// People returns the team of somebody.
func (t Teams) People(ctx context.Context, who account.Identity) (People, error) {
	members, err := t.Store.Members(ctx, who.Organization.ID)
	if err != nil || !who.Owns() {
		return People{Members: members}, err
	}
	invitations, err := t.Store.Invitations(ctx, who.Organization.ID, t.Now())
	return People{Members: members, Invitations: invitations}, err
}

// SetRole changes what somebody may do.
func (t Teams) SetRole(ctx context.Context, who account.Identity, userID string, role account.Role) error {
	if !who.Owns() {
		return errNotOwner()
	}
	if !role.Valid() {
		return errRole()
	}
	name := t.name(ctx, who, userID)
	if err := t.Store.SetRole(ctx, who.Organization.ID, userID, role); err != nil {
		return err
	}
	t.Audit.Record(ctx, who, audit.ChangedRole, name+" is now "+string(role))
	return nil
}

// Remove takes somebody out of the team. Everybody can remove themselves.
func (t Teams) Remove(ctx context.Context, who account.Identity, userID string) error {
	if !who.Owns() && userID != who.User.ID {
		return errNotOwner()
	}
	name := t.name(ctx, who, userID)
	if err := t.Store.Remove(ctx, who.Organization.ID, userID); err != nil {
		return err
	}
	if userID == who.User.ID {
		t.Audit.Record(ctx, who, audit.Left, name)
	} else {
		t.Audit.Record(ctx, who, audit.RemovedMember, name)
	}
	return nil
}

// name finds somebody for the audit log.
func (t Teams) name(ctx context.Context, who account.Identity, userID string) string {
	members, err := t.Store.Members(ctx, who.Organization.ID)
	for _, m := range members {
		if err == nil && m.User.ID == userID {
			return m.User.DisplayName()
		}
	}
	return "somebody"
}

var gitHubLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,98}$`)

// Invite creates a link for one person. We store only a hash of its secret, so
// nobody can see the link again.
func (t Teams) Invite(ctx context.Context, who account.Identity, role account.Role, login, address string) (account.Invitation, string, error) {
	if !who.Owns() {
		return account.Invitation{}, "", errNotOwner()
	}
	if !role.Valid() {
		return account.Invitation{}, "", errRole()
	}
	login = strings.TrimPrefix(strings.TrimSpace(login), "@")
	if login != "" && !gitHubLogin.MatchString(login) {
		return account.Invitation{}, "", apperr.New(apperr.KindInvalid, "invalid_login", "Write the GitHub username only, such as asha-rao.")
	}
	address, err := t.address(address)
	if err != nil {
		return account.Invitation{}, "", err
	}
	token, now := rand.Text(), t.Now().UTC()
	url := strings.TrimSuffix(t.Site, "/") + InvitationPath + token
	in := account.Invitation{
		ID: t.NewID(), Organization: who.Organization, Role: role, Login: login, Email: address, InvitedBy: who.User.DisplayName(),
		CreatedAt: now, ExpiresAt: now.Add(account.InvitationLength),
	}
	var email *message.Email
	if address != "" {
		written, err := message.Invitation(in, url)
		if err != nil {
			return account.Invitation{}, "", err
		}
		email = &written
	}
	if err := t.Store.Invite(ctx, in, who.User.ID, hash(token), email); err != nil {
		return account.Invitation{}, "", err
	}
	t.Audit.Record(ctx, who, audit.Invited, forWhom(in))
	return in, url, nil
}

// address accepts an email address, or nothing.
func (t Teams) address(text string) (string, error) {
	if text = strings.TrimSpace(text); text == "" {
		return "", nil
	}
	if !t.Mail {
		return "", apperr.New(apperr.KindConflict, "no_email", "This server cannot send emails. Copy the link and send it yourself.")
	}
	parsed, err := mail.ParseAddress(text)
	if err != nil || parsed.Address != text || len(text) > 254 { // a name in front could hide who gets the link
		return "", apperr.New(apperr.KindInvalid, "invalid_email", "Write one email address, such as asha@example.com.")
	}
	return text, nil
}

func forWhom(in account.Invitation) string {
	if in.Login == "" && in.Email != "" {
		return in.Email + ", as " + string(in.Role)
	}
	if in.Login == "" {
		return "anybody with the link, as " + string(in.Role)
	}
	return in.Login + ", as " + string(in.Role)
}

// MaxInvitations is how many links of a team can be open at once.
const MaxInvitations = 50

// InvitationPath is where the console shows an invitation. Its secret follows.
const InvitationPath = "/invite/"

// Revoke makes a link useless.
func (t Teams) Revoke(ctx context.Context, who account.Identity, id string) error {
	if !who.Owns() {
		return errNotOwner()
	}
	target := "a link"
	open, err := t.Store.Invitations(ctx, who.Organization.ID, t.Now())
	if err != nil {
		return err
	}
	for _, in := range open {
		if in.ID == id {
			target = forWhom(in)
		}
	}
	ok, err := t.Store.Revoke(ctx, who.Organization.ID, id)
	if err == nil && !ok {
		return apperr.New(apperr.KindNotFound, "invitation_not_found", "There is no such invitation. Somebody may have used it.")
	}
	if err == nil {
		t.Audit.Record(ctx, who, audit.RevokedInvitation, target)
	}
	return err
}

// Look shows an invitation to anybody who has the link.
func (t Teams) Look(ctx context.Context, token string) (account.Invitation, error) {
	in, err := t.Store.FindInvitation(ctx, hash(token), t.Now())
	if err != nil {
		return account.Invitation{}, err
	}
	if in == nil {
		return account.Invitation{}, ErrInvitation
	}
	return *in, nil
}

// Accept is for somebody who has signed in already.
func (t Teams) Accept(ctx context.Context, who account.Identity, session, token string) error {
	in, err := t.Look(ctx, token)
	if err != nil {
		return err
	}
	if !in.Fits(who.User.Profile) {
		return errOtherAccount(in.Login)
	}
	if err := t.Store.Accept(ctx, hash(token), hash(session), who.User.ID, t.Now()); err != nil {
		return err
	}
	who.Organization = in.Organization
	t.Audit.Record(ctx, who, audit.Joined, "as "+string(in.Role))
	return nil
}

// Settings returns what the owners have decided.
func (t Teams) Settings(ctx context.Context, who account.Identity) (account.TeamSettings, error) {
	return t.Store.Settings(ctx, who.Organization.ID)
}

// SetSettings changes the settings. The change gets the old ones.
func (t Teams) SetSettings(ctx context.Context, who account.Identity, change func(*account.TeamSettings)) (account.TeamSettings, error) {
	if !who.Owns() {
		return account.TeamSettings{}, errNotOwner()
	}
	before, err := t.Store.Settings(ctx, who.Organization.ID)
	if err != nil {
		return account.TeamSettings{}, err
	}
	after := before
	change(&after)
	after.Name = strings.TrimSpace(after.Name)
	if err := after.Validate(); err != nil {
		return account.TeamSettings{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_team", err.Error())
	}
	if after == before {
		return after, nil
	}
	if err := t.Store.SetSettings(ctx, who.Organization.ID, after); err != nil {
		return account.TeamSettings{}, err
	}
	what := fmt.Sprintf("keep reports for %d months", after.KeepMonths)
	if after.KeepMonths == before.KeepMonths {
		what = "was called " + before.Name
	} else if after.Name != before.Name {
		what += ", was called " + before.Name
	}
	t.Audit.Record(ctx, who, audit.ChangedTeam, after.Name+": "+what)
	return after, nil
}

// Delete removes the whole team. The name proves that somebody means it.
func (t Teams) Delete(ctx context.Context, who account.Identity, name string) error {
	if !who.Owns() {
		return errNotOwner()
	}
	if strings.TrimSpace(name) != who.Organization.Name {
		return apperr.New(apperr.KindInvalid, "wrong_name", "This is not the name of the team.")
	}
	return t.Store.Delete(ctx, who.Organization.ID)
}

// Mine returns all teams of somebody.
func (t Teams) Mine(ctx context.Context, who account.Identity) ([]account.Team, error) {
	return t.Store.Teams(ctx, who.User.ID)
}

// Switch moves a session to another team.
func (t Teams) Switch(ctx context.Context, session, orgID string) error {
	ok, err := t.Store.Switch(ctx, hash(session), orgID)
	if err == nil && !ok {
		return apperr.New(apperr.KindNotFound, "team_not_found", "You are not in this team.")
	}
	return err
}

func errNotOwner() error {
	return apperr.New(apperr.KindForbidden, "not_owner", "Only an owner can manage the team.")
}

func errRole() error {
	return apperr.New(apperr.KindInvalid, "invalid_role", "Choose owner, member or viewer.")
}
