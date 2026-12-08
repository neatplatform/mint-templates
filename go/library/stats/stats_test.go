package stats

import "testing"

func TestMean(t *testing.T) {
	tests := []struct {
		name     string
		nums     []int
		expected float64
	}{
		{"Empty", nil, 0},
		{"Single", []int{4}, 4},
		{"Multiple", []int{1, 2, 3, 4}, 2.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Mean(tc.nums); got != tc.expected {
				t.Errorf("Mean(%v): expected %g, got %g", tc.nums, tc.expected, got)
			}
		})
	}
}
