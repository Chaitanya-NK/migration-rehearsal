// Package project describes the production databases that a team works on.
package project

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Project is one production database, with the conditions that suit it.
type Project struct {
	ID        string
	OrgID     string
	Name      string
	Settings  rehearsal.Settings // where a new rehearsal starts
	CreatedBy string             // the ID of a user
	CreatedAt time.Time
	Schemas   []Schema // newest first; the first one is in use
	// Repository is nil if none is connected.
	Repository *Connection
}

// Schema is one version of the schema, without its SQL.
type Schema struct {
	Number     int // counts up in each project
	Size       int // in bytes
	Tables     int
	UploadedBy string // the name of a user; empty if the account is gone
	CreatedAt  time.Time
}

// Upload is a schema that somebody has just sent us.
type Upload struct {
	ID        string
	SQL       string
	Tables    int
	UserID    string
	CreatedAt time.Time
}

// Checksum tells whether two uploads are the same.
func (u Upload) Checksum() []byte {
	sum := sha256.Sum256([]byte(u.SQL))
	return sum[:]
}

// Overview is a project in a list.
type Overview struct {
	Project
	Rehearsals int
	Last       *rehearsal.Rehearsal // the latest one, without its SQL; nil if there is none
}

// KeepSchemas is how many versions of a schema we keep.
const KeepSchemas = 10

const maxName = 60

// Validate reports every problem at once, in words that suit the user.
func (p Project) Validate() error {
	var errs []error
	if strings.TrimSpace(p.Name) == "" {
		errs = append(errs, errors.New("Give the project a name.")) //nolint:staticcheck // people read this
	}
	if utf8.RuneCountInString(p.Name) > maxName {
		errs = append(errs, fmt.Errorf("The name can have at most %d characters.", maxName)) //nolint:staticcheck // people read this
	}
	if strings.Contains(p.Name, "\x00") {
		errs = append(errs, errors.New("The name contains a zero byte.")) //nolint:staticcheck // people read this
	}
	return errors.Join(append(errs, p.Settings.Validate())...)
}
