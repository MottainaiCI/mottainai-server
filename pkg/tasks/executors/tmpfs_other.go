//go:build !linux

/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

// isTmpfs isn't supported on this OS: the secret files can't be written.
func isTmpfs(dir string) bool { return false }
