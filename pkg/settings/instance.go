/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/uuid"
)

// DefaultInstanceIDFile is the default file of the id of the server
// instance (web.instance_id_file).
const DefaultInstanceIDFile = "/var/lib/mottainai/mottainai-server.id"

// GetInstanceIDFile returns the path of the file with the instance id.
func (c *WebConfig) GetInstanceIDFile() string {
	if c.InstanceIDFile != "" {
		return c.InstanceIDFile
	}
	return DefaultInstanceIDFile
}

// ResolveInstanceID returns the id of the server instance stored in
// web.instance_id_file. On the first start (file missing) a new UUID is
// generated and stored: created is true.
func (c *WebConfig) ResolveInstanceID() (id string, created bool, err error) {
	f := c.GetInstanceIDFile()
	data, err := os.ReadFile(f)
	if err == nil {
		id = strings.TrimSpace(string(data))
		if !nodeIDRegex.MatchString(id) {
			return "", false, fmt.Errorf("invalid instance id in %s", f)
		}
		return id, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", false, fmt.Errorf("error on read instance id file %s: %w", f, err)
	}

	u, err := uuid.NewV4()
	if err != nil {
		return "", false, err
	}
	id = u.String()
	if err := os.MkdirAll(filepath.Dir(f), 0755); err != nil {
		return "", false, fmt.Errorf("error on create directory of instance id file: %w", err)
	}
	// Atomic write: a partial file would change the id at the next start.
	tmp, err := os.CreateTemp(filepath.Dir(f), ".instance-id-*")
	if err != nil {
		return "", false, fmt.Errorf("error on write instance id file %s: %w", f, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(id + "\n"); err != nil {
		tmp.Close()
		return "", false, fmt.Errorf("error on write instance id file %s: %w", f, err)
	}
	if err := tmp.Close(); err != nil {
		return "", false, err
	}
	if err := os.Chmod(tmp.Name(), 0644); err != nil {
		return "", false, err
	}
	// Link fails if another process created the file meanwhile: its id
	// wins.
	if err := os.Link(tmp.Name(), f); err != nil {
		if errors.Is(err, os.ErrExist) {
			return c.ResolveInstanceID()
		}
		return "", false, fmt.Errorf("error on write instance id file %s: %w", f, err)
	}
	return id, true, nil
}
