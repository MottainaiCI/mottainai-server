/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package namespace

import (
	"fmt"
	"regexp"
)

// Alias exposes a namespace at the global path <prefix>/direct/<alias>.
// The name of the alias is unique in the installation: it's the id of
// the document, so the database rejects the duplicates.
type Alias struct {
	// Name of the alias.
	ID          string `json:"id"`
	NamespaceID string `json:"namespace_id"`
	// Reference of the namespace (informative).
	Namespace   string `json:"namespace"`
	OrgID       string `json:"organization_id"`
	CreatedBy   string `json:"created_by"`
	CreatedTime string `json:"created_time"`
}

var aliasRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,62}$`)

// ValidateAlias checks the name of an alias.
func ValidateAlias(name string) error {
	if !aliasRegex.MatchString(name) {
		return fmt.Errorf("invalid alias %q: only lowercase alphanumeric chars, '.', '_' and '-' are admitted (max 63 chars)", name)
	}
	return nil
}
