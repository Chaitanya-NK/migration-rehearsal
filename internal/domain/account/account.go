// Package account knows who uses the product, and what they may do.
package account

// Role says what somebody may do in an organization.
type Role string

// The roles, from the strongest to the weakest.
const (
	Owner  Role = "owner"  // also manages people
	Member Role = "member" // can start rehearsals
	Viewer Role = "viewer" // can only look
)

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

// Identity is somebody at work in one organization. Every use case takes one, and
// never looks beyond that organization.
type Identity struct {
	User         User
	Organization Organization
	Role         Role
}

// CanRun reports whether they may start and cancel rehearsals.
func (i Identity) CanRun() bool { return i.Role == Owner || i.Role == Member }
