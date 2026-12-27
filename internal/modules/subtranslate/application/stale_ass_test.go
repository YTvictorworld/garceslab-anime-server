package application

import (
	"testing"

	"seanime/internal/modules/subtranslate/domain"

	"github.com/stretchr/testify/require"
)

func TestStaleASSLines(t *testing.T) {
	raw := []domain.Line{{Text: "1,0,Default,C-Call an ambulance!"}, {Text: "2,0,Default,Wait, what?"}, {Text: "Clean, odd one"}}
	require.True(t, staleASSLines(raw))
	require.True(t, staleASSLines([]domain.Line{{Text: "3,Marked=0,Default,Hi"}}))
	clean := []domain.Line{{Text: "C-Call an ambulance!"}, {Text: "1,000 yen, please"}, {Text: "Wait, what?"}}
	require.False(t, staleASSLines(clean))
	require.False(t, staleASSLines(nil))
}
