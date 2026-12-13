/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"fmt"
	"strings"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// TaskRefContext returns the context of the references of the task:
// organization and project of the task, owner of the task.
func (m *Manager) TaskRefContext(t *tasks.Task) RefContext {
	rc := RefContext{ProjectID: t.ProjectID, UserID: t.Owner}
	if p := m.loadProject(t.ProjectID); p != nil {
		rc.OrgID = p.OrgID
	}
	return rc
}

// ValidateTaskSpecs checks the specfiles of tar-stream of the task
// (tarstream_input_spec, tarstream_output_spec).
func ValidateTaskSpecs(t *tasks.Task) error {
	if err := t.CheckTarStreamSpecs(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}

// ResolveTaskResources checks the namespaces and the storages of the
// task and replaces their references with the ids. The relative
// references are resolved in the project of the task.
//
//   - namespace (comma separated list of the namespaces downloaded by
//     the task): read permission of the actor;
//   - tag_namespace (where the artefacts are published): write
//     permission of the actor;
//   - storage (comma separated list): the storage must be usable by the
//     project and by the owner of the task (TaskStorageAccess).
func (m *Manager) ResolveTaskResources(a Actor, t *tasks.Task) error {
	if err := ValidateTaskSpecs(t); err != nil {
		return err
	}
	rc := m.TaskRefContext(t)

	if t.Namespace != "" {
		// Comma separated list of the namespaces downloaded by the task.
		ids := []string{}
		for _, ref := range strings.Split(t.Namespace, ",") {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			n, err := m.Namespace(a, ref, rc, acl.PermRead)
			if err != nil {
				return fmt.Errorf("namespace %s: %w", ref, err)
			}
			ids = append(ids, n.ID)
		}
		t.Namespace = strings.Join(ids, ",")
	}
	if t.TagNamespace != "" {
		n, err := m.Namespace(a, t.TagNamespace, rc, acl.PermWrite)
		if err != nil {
			return fmt.Errorf("tag namespace %s: %w", t.TagNamespace, err)
		}
		t.TagNamespace = n.ID
	}
	if t.Storage != "" {
		ids := []string{}
		for _, ref := range strings.Split(t.Storage, ",") {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			s, err := m.LookupStorage(ref, rc)
			if err != nil {
				return fmt.Errorf("storage %s: %w", ref, err)
			}
			if err := m.TaskStorageAccess(s, t.Owner, t.ProjectID, ""); err != nil {
				return err
			}
			ids = append(ids, s.ID)
		}
		t.Storage = strings.Join(ids, ",")
	}
	return nil
}
