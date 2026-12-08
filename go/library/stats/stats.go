// Package stats is a nested package demonstrating the use of an internal package.
package stats

import "library/internal/sum"

// Mean returns the arithmetic mean of nums, or 0 if nums is empty.
func Mean(nums []int) float64 {
	if len(nums) == 0 {
		return 0
	}

	return float64(sum.Ints(nums)) / float64(len(nums))
}
