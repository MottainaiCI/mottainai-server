/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package quota

import (
	"errors"
	"syscall"
)

func isEDQUOT(err error) bool {
	return errors.Is(err, syscall.EDQUOT)
}
