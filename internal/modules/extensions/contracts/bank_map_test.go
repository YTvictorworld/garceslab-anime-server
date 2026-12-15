package extension

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// Locks what the bank's map does, as util/result.Map did before the bank moved here: the zero
// value is usable, and Range can change the map while it runs. Range works on the keys there were
// when it started: it skips keys deleted meanwhile and doesn't visit keys added meanwhile.
func TestBankMap(t *testing.T) {
	m := newBankMap[string, int]()
	_, ok := m.Get("a")
	require.False(t, ok)
	m.Delete("missing") // no panic on an empty map

	m.Set("a", 1)
	m.Set("b", 2)
	m.Set("c", 3)
	m.Set("a", 10)
	v, ok := m.Get("a")
	require.True(t, ok)
	require.Equal(t, 10, v)

	var seen []string
	m.Range(func(k string, v int) bool {
		seen = append(seen, k)
		m.Delete("a")
		m.Delete("b")
		m.Delete("c")
		m.Set("d", 4) // added while ranging: not visited
		return true
	})
	require.Len(t, seen, 1, "the other two keys were deleted before Range reached them")
	_, ok = m.Get("d")
	require.True(t, ok)

	m.Set("e", 5)
	var count int
	m.Range(func(string, int) bool { count++; return false })
	require.Equal(t, 1, count, "Range stops when f returns false")

	var keys []string
	m.Range(func(k string, _ int) bool { keys = append(keys, k); return true })
	sort.Strings(keys)
	require.Equal(t, []string{"d", "e"}, keys)
}
