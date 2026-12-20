package webapi

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseMediaIDList(t *testing.T) {
	for in, want := range map[string][]int{
		"":             {},
		",":            {},
		"1":            {1},
		"3,1,2":        {3, 1, 2},
		" 4 , 4,5,,":   {4, 5},
		"2147483647,7": {2147483647, 7},
	} {
		got, err := parseMediaIDList(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"x", "1,x", "0", "-1", "1.5", "2147483648", "1;2"} {
		_, err := parseMediaIDList(in)
		assert.Error(t, err, in)
	}

	ids := make([]string, 0, 101)
	for i := 1; i <= 101; i++ {
		ids = append(ids, strconv.Itoa(i))
	}
	got, err := parseMediaIDList(strings.Join(ids[:100], ",") + ",100,1")
	require.NoError(t, err, "100 different IDs, repeats don't count")
	assert.Len(t, got, 100)
	_, err = parseMediaIDList(strings.Join(ids, ","))
	assert.ErrorContains(t, err, "at most 100")
}
