// Package sum provides helpers for summing numbers.
// Being under internal/, it can only be imported by packages within this module.
package sum

// Ints returns the sum of nums.
func Ints(nums []int) int {
	total := 0
	for _, n := range nums {
		total += n
	}

	return total
}
