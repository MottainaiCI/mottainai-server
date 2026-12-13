/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"testing"
)

func TestLogisticMap(t *testing.T) {
	// Check yourself! http://www.wolframalpha.com/widgets/view.jsp?id=c731077c04035ac9e92a3706288db18f
	if LogisticMap(3.9, 0.2) != 0.6240000000000001 {
		t.Error("Logmap fails :(")
	}
	if LogisticMapSteps(4, 3.9, 0.2) != 0.8239731430433209 {
		t.Error("Unexpected 4 step result")
	}
	if FeatureScaling(20, 40, 1, 4) != 2.4615384615384617 {
		t.Error("Feature Scaling error ")
	}
}
