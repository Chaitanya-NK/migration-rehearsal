// Package account knows who uses the product, and what they may do.
package account

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Role says what somebody may do in an organization.
type Role string

// The roles, from the strongest to the weakest.
const (
	Owner  Role = "owner"  // also manages people
	Member Role = "member" // can start rehearsals
	Viewer Role = "viewer" // can only look
)

// Valid reports whether there is such a role.
func (r Role) Valid() bool { return r == Owner || r == Member || r == Viewer }

// Profile is what another service, such as GitHub, tells us about somebody.
type Profile struct {
	GitHubID  int64 // it never changes, unlike the login
	Login     string
	Name      string
	Email     string // empty if we may not see it
	AvatarURL string
}

// DisplayName is the name, or the login of somebody without a name.
func (p Profile) DisplayName() string {
	if p.Name == "" {
		return p.Login
	}
	return p.Name
}

// Local is the account for development on your own machine.
func Local() Profile { return Profile{Login: "local", Name: "Local developer"} }

// User is somebody who has signed in.
type User struct {
	ID string
	Profile
}

// Organization owns the rehearsals. Its members share all of them.
type Organization struct {
	ID   string
	Name string
}

// TeamSettings are what the owners of a team decide.
type TeamSettings struct {
	Name       string
	KeepMonths int // older rehearsals are deleted
}

const maxTeamName = 60

// Validate reports a problem in words that suit the user.
func (s TeamSettings) Validate() error {
	if strings.TrimSpace(s.Name) == "" || utf8.RuneCountInString(s.Name) > maxTeamName || strings.ContainsRune(s.Name, 0) {
		return fmt.Errorf("Give the team a name of at most %d characters.", maxTeamName) //nolint:staticcheck // people read this
	}
	if s.KeepMonths < 3 || s.KeepMonths > 60 {
		return errors.New("Keep reports for 3 to 60 months.") //nolint:staticcheck // people read this
	}
	return nil
}

// Identity is somebody at work in one organization. Every use case takes one, and
// never looks beyond that organization.
type Identity struct {
	User         User
	Organization Organization
	Role         Role
	Token        string // the name of the API token; empty for a person at the console
}

// CanRun reports whether they may start and cancel rehearsals.
func (i Identity) CanRun() bool { return i.Role == Owner || i.Role == Member }

// Owns reports whether they may manage the people of the organization.
func (i Identity) Owns() bool { return i.Role == Owner }

// TeamMember is somebody in an organization.
type TeamMember struct {
	User       User
	Role       Role
	Rehearsals int // that they started here
	JoinedAt   time.Time
	ActiveAt   *time.Time // nil if they have not worked here yet
}

// Team is an organization of somebody, with their role in it.
type Team struct {
	Organization
	Role Role
}

// InvitationLength is how long a link works.
const InvitationLength = 7 * 24 * time.Hour

// Invitation is a link that lets one person join.
type Invitation struct {
	ID           string
	Organization Organization
	Role         Role
	Login        string // the only GitHub login that may use it; empty for anybody
	Email        string // where we send the link; empty if the owner sends it
	InvitedBy    string // the name of a user; empty if the account is gone
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// Fits reports whether somebody may use it. GitHub ignores the case of a login too.
func (i Invitation) Fits(who Profile) bool {
	return i.Login == "" || strings.EqualFold(i.Login, who.Login)
}

// TokenPrefix marks the secrets of tokens, so that scanners can find leaked ones.
const TokenPrefix = "rhl_"

// Token lets a program work for somebody.
type Token struct {
	ID        string
	Name      string
	Hint      string // the last characters of the secret
	CanRun    bool   // otherwise it can only read
	User      string // the name of the person it works for
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time // nil if nobody has used it; within a few minutes
}

// ForToken returns what a token of this person may do. It never manages people.
func (r Role) ForToken(canRun bool) Role {
	if canRun && r != Viewer {
		return Member
	}
	return Viewer
}

// Notifications is what somebody wants to get an email about, in one team.
type Notifications struct {
	Email     string // their address; empty if we do not know it
	Dangerous bool   // any rehearsal is dangerous
	Mine      bool   // one is over that they started
	Failed    bool   // any rehearsal has no result
}
