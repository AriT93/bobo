// Package fuzzy scores case-insensitive subsequences and locates their runes.
package fuzzy

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Query is a set of whitespace-separated terms, all of which must match.
type Query struct {
	words [][]rune
}

func Compile(query string) Query {
	var q Query
	for _, word := range strings.Fields(query) {
		q.words = append(q.words, []rune(strings.Map(fold, word)))
	}
	return q
}

// Result contains the match score, the candidate's rune length (shorter wins
// ties), and the sorted, distinct rune indexes for highlighting.
type Result struct {
	Score, Length int
	Positions     []int
}

func (q Query) Match(candidate string) (Result, bool) { return q.match(candidate, true) }

// Score skips position tracking when ranking many candidates.
func (q Query) Score(candidate string) (Result, bool) { return q.match(candidate, false) }

func (q Query) match(candidate string, positions bool) (Result, bool) {
	if len(q.words) == 0 {
		return Result{Length: utf8.RuneCountInString(candidate)}, true
	}
	// Reject non-matches before allocating the scoring table.
	for _, word := range q.words {
		n := 0
		for _, r := range candidate {
			if fold(r) == word[n] {
				n++
				if n == len(word) {
					break
				}
			}
		}
		if n != len(word) {
			return Result{}, false
		}
	}
	rs := []rune(candidate)
	result := Result{Length: len(rs)}
	for _, word := range q.words {
		score, indexes := bestMatch(rs, word, positions)
		result.Score += score
		result.Positions = append(result.Positions, indexes...)
	}
	slices.Sort(result.Positions)
	result.Positions = slices.Compact(result.Positions)
	return result, true
}

func fold(r rune) rune {
	if r < utf8.RuneSelf {
		return unicode.ToLower(r)
	}
	// Use the smallest rune in the simple fold cycle, lowercased to
	// agree with the ASCII fast path (e.g. Kelvin sign and K).
	minimum := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		minimum = min(minimum, next)
	}
	return unicode.ToLower(minimum)
}

func boundary(rs []rune, i int) int {
	if i == 0 || rs[i-1] == '/' || rs[i-1] == '\\' {
		return 8
	}
	prev := rs[i-1]
	if !unicode.IsLetter(prev) && !unicode.IsDigit(prev) || unicode.IsLower(prev) && unicode.IsUpper(rs[i]) {
		return 5
	}
	return 0
}

// bestMatch computes the best alignment ending at each candidate rune.
// Running maxima for non-adjacent matches keep it linear per query rune.
func bestMatch(rs, word []rune, positions bool) (int, []int) {
	const impossible = -1 << 30
	n := len(rs)
	var scratch [256]int
	table := scratch[:]
	if n > len(table)/2 {
		table = make([]int, 2*n)
	}
	prev, curr := table[:n], table[n:2*n]
	var from []int
	if positions {
		from = make([]int, n*len(word))
	}
	for row, letter := range word {
		gapScore, gapIndex := impossible, -1
		for i, r := range rs {
			if row > 0 && i >= 2 && prev[i-2] != impossible && prev[i-2]+i-2 > gapScore {
				gapScore, gapIndex = prev[i-2]+i-2, i-2
			}
			curr[i] = impossible
			if fold(r) != letter {
				continue
			}
			score, index := 0, -1
			if row > 0 {
				score, index = gapScore-i+1, gapIndex
				if i > 0 && prev[i-1] != impossible && prev[i-1]+10 >= score {
					score, index = prev[i-1]+10, i-1
				}
				if index < 0 {
					continue
				}
			}
			curr[i] = score + 1 + boundary(rs, i)
			if positions {
				from[row*n+i] = index
			}
		}
		prev, curr = curr, prev
	}
	end := 0
	for i, score := range prev {
		if score > prev[end] {
			end = i
		}
	}
	score := prev[end]
	if !positions {
		return score, nil
	}
	indexes := make([]int, len(word))
	for row := len(word) - 1; row >= 0; row-- {
		indexes[row], end = end, from[row*n+end]
	}
	return score, indexes
}
