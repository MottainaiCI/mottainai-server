/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

func FeatureScaling(i, imax, min, max float64) float64 {
	return min + ((i-1)*(max-min))/(imax-1)
}

func LogisticMap(r, xn float64) float64 {
	return r * xn * (1 - xn)
}

func LogisticMapSteps(steps int, r, xn float64) float64 {

	if r < -2.0 {
		r = -2.0
	}

	if r > 4.0 {
		r = 4.0
	}

	if xn <= 0 {
		xn = 0.1
	}

	if xn > 1.0 { // Avoid -inf divergence
		xn = 1.0
	}

	for i := 0; i < steps; i++ {
		xn = LogisticMap(r, xn)
	}

	return xn
}
