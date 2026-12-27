package project

import (
	"errors"
	"path"
	"strings"
	"time"
)

// Repository is a place at GitHub that our app may see.
type Repository struct {
	ID             int64 // it never changes, unlike the name
	InstallationID int64
	Name           string // with its owner, such as asha/storefront
	Private        bool
}

// Connection is the repository of a project.
type Connection struct {
	Repository
	Folder string // where the migrations are; empty for the whole repository
	// FailDangerous makes the check fail if a migration is dangerous.
	FailDangerous bool
	ConnectedBy   string     // the ID of a user
	LookedAt      *time.Time // nil before the first look
	Problem       string     // why the last look failed; empty if it worked
}

// CleanFolder accepts a folder as people write it.
func CleanFolder(folder string) (string, error) {
	folder = strings.TrimSpace(strings.ReplaceAll(folder, `\`, "/"))
	clean := strings.Trim(path.Clean("/"+folder), "/")
	if strings.Contains("/"+folder+"/", "/../") || strings.ContainsAny(folder, "\x00\n") || len(folder) > 500 {
		return "", errors.New("Write the folder as in the repository, such as db/migrations.") //nolint:staticcheck // people read this
	}
	return clean, nil
}
