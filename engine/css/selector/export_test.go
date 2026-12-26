package selector

// SetMemoAfter changes when results are remembered and returns the old value.
func SetMemoAfter(n int) int {
	old := memoAfter
	memoAfter = n
	return old
}
