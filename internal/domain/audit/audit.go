// Package audit describes who changed what.
package audit

import "time"

// Action is what somebody did, in words that people read and search.
type Action string

// The actions that we record. Reading is not one of them.
const (
	StartedRehearsal   Action = "Started a rehearsal"
	CancelledRehearsal Action = "Cancelled a rehearsal"
	CreatedProject     Action = "Created a project"
	ChangedProject     Action = "Changed a project"
	DeletedProject     Action = "Deleted a project"
	UploadedSchema     Action = "Uploaded a schema"
	ConnectedRepo      Action = "Connected a repository"
	DisconnectedRepo   Action = "Disconnected a repository"
	Invited            Action = "Invited a person"
	RevokedInvitation  Action = "Revoked an invitation"
	Joined             Action = "Joined the team"
	ChangedRole        Action = "Changed a role"
	RemovedMember      Action = "Removed a person"
	Left               Action = "Left the team"
	ChangedTeam        Action = "Changed the team settings"
	CreatedToken       Action = "Created an API token" //nolint:gosec // not a secret
	RevokedToken       Action = "Revoked an API token" //nolint:gosec // not a secret
)

// KeepFor is how long we remember.
const KeepFor = 365 * 24 * time.Hour

// Event is one entry.
type Event struct {
	ID     string // later ones sort after earlier ones
	OrgID  string
	Person string // their name at that time
	Token  string // the name of the token that they used; empty in the console
	Action Action
	Target string
	At     time.Time
}
