/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"testing"
)

func TestStrictStrip(t *testing.T) {

	test1 := "Github.com/My/Repo/"

	t1, e := StrictStrip(test1)

	if t1 != "githubcom/my/repo" || e != nil {
		t.Fatal("String is not matching: " + t1)
	}

	test1 = "Sabayon/builder-amd64/my/repo/is/awesome//"

	t1, e = StrictStrip(test1)

	if t1 != "sabayon/builder-amd64/my/repo/is/awesome/" || e != nil {
		t.Fatal("String is not matching: " + t1)
	}
}
