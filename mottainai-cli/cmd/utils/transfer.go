/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"regexp"
	"strings"

	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
)

// redundantLines are the messages of the client already represented by
// the progress bars.
var redundantLines = []*regexp.Regexp{
	regexp.MustCompile(`^\[Download\]\s+\S+ to `),
	regexp.MustCompile(`^\[Download\] succeeded`),
	regexp.MustCompile(`^\[\d+/\d+\] Uploading .* OK$`),
}

func redundant(line string) bool {
	line = strings.TrimSpace(line)
	for _, r := range redundantLines {
		if r.MatchString(line) {
			return true
		}
	}
	return false
}

// StartTransfers starts the progress bars of the transfers of the
// client. Call Close on the result before exiting.
func StartTransfers(c client.HttpClient, title string) *ui.Transfers {
	t := ui.NewTransfers(title)
	t.Filter = redundant
	t.Attach(c)
	return t
}
