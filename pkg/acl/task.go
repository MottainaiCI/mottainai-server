/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package acl

// TaskCanRead returns true if the ACL grants at least the read access
// to the tasks of a project of the organization taskOrgID. It's used to
// deliver the secrets to the agents: the tasks aren't users, so only the
// rules that don't depend on a user apply:
//
//   - the resource must have an ACL bound to the organization of the task;
//   - the project of the task has an entry project:<id> >= read, or the
//     organization of the task has an entry org:<id> >= read, or the
//     visibility is internal/public.
//
// A resource without ACL (nil) is never accessible.
func TaskCanRead(a *ResourceACL, taskOrgID, projectID string) bool {
	if a == nil || taskOrgID == "" || projectID == "" || a.OrgID != taskOrgID {
		return false
	}
	if a.Visibility == VisibilityInternal || a.Visibility == VisibilityPublic {
		return true
	}
	for _, e := range a.Entries {
		p, err := NewPerm(e.Perm)
		if err != nil || p < PermRead {
			continue
		}
		switch e.Subject {
		case SubjectProject:
			if e.ID == projectID {
				return true
			}
		case SubjectOrg:
			if e.ID == taskOrgID {
				return true
			}
		}
	}
	return false
}
