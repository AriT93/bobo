package fuzzy

import (
	"slices"
	"testing"
)

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		query, candidate string
		positions        []int
		ok               bool
	}{
		{"gdr", "Guide for Readers", []int{0, 3, 10}, true},
		{"notes roam", "org/Roam_Notes.org", []int{4, 5, 6, 7, 9, 10, 11, 12, 13}, true},
		{"AB", "a---x/ab", []int{6, 7}, true},
		{"É猫", "a/é黒猫", []int{2, 4}, true},
		{"kσ", "K/ς", []int{0, 2}, true},
		{"cat missing", "cat", nil, false},
		{"tac", "cat", nil, false},
		{"a ab", "ab", []int{0, 1}, true},
		{" ", "any", nil, true},
	} {
		q := Compile(tc.query)
		got, ok := q.Match(tc.candidate)
		if ok != tc.ok || !slices.Equal(got.Positions, tc.positions) {
			t.Errorf("%q in %q = %+v, %t; want %v, %t", tc.query, tc.candidate, got, ok, tc.positions, tc.ok)
		}
		score, scored := q.Score(tc.candidate)
		if scored != ok || score.Score != got.Score || score.Length != got.Length {
			t.Errorf("Score and Match disagree for %q in %q", tc.query, tc.candidate)
		}
	}
}

func TestRanking(t *testing.T) {
	q := Compile("ab")
	for _, pair := range [][2]string{{"xxab", "xxaxb"}, {"x/ab", "xxab"}, {"a-b", "axb"}, {"ab", "abc"}} {
		first, _ := q.Score(pair[0])
		second, _ := q.Score(pair[1])
		if first.Score < second.Score || first.Score == second.Score && first.Length >= second.Length {
			t.Errorf("%q (%+v) should rank before %q (%+v)", pair[0], first, pair[1], second)
		}
	}
}
