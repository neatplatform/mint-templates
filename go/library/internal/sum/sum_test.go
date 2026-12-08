package sum

import "testing"

func TestInts(t *testing.T) {
	tests := []struct {
		name     string
		nums     []int
		expected int
	}{
		{"Empty", nil, 0},
		{"Single", []int{7}, 7},
		{"Multiple", []int{1, 2, 3, 4}, 10},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Ints(tc.nums); got != tc.expected {
				t.Errorf("Ints(%v): expected %d, got %d", tc.nums, tc.expected, got)
			}
		})
	}
}
