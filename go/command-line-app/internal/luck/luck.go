// Package luck provides helpers for generating random values.
package luck

import (
	"errors"
	"math/rand/v2"
)

// Between returns a uniformly distributed random integer in the closed interval [min, max].
func Between(min, max int) (int, error) {
	if min > max {
		return 0, errors.New("luck: Between called with min > max")
	}

	return min + rand.IntN(max-min), nil
}
