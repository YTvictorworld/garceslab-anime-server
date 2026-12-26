package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDefaultQualityPerNetwork(t *testing.T) {
	require.Equal(t, QualityOriginal, DefaultQuality(NetworkLAN))
	require.Equal(t, QualityAuto, DefaultQuality(NetworkTailnet))
	require.Equal(t, QualityAuto, DefaultQuality(NetworkInternet))

	require.Equal(t, NetworkLAN, ParseNetwork("lan"))
	require.Equal(t, NetworkTailnet, ParseNetwork("tailnet"))
	require.Equal(t, NetworkInternet, ParseNetwork("internet"))
	require.Equal(t, NetworkInternet, ParseNetwork(""))
	require.Equal(t, NetworkInternet, ParseNetwork("LAN"))

	for _, tc := range []struct {
		sent string
		n    Network
		want Quality
		ok   bool
	}{
		{"", NetworkLAN, QualityOriginal, true},
		{"", NetworkTailnet, QualityAuto, true},
		{"", NetworkInternet, QualityAuto, true},
		{"720p", NetworkLAN, Quality720p, true},
		{"original", NetworkTailnet, QualityOriginal, true},
		{"4k", NetworkLAN, "4k", false},
	} {
		q, ok := ParseQuality(tc.sent, tc.n)
		require.Equal(t, tc.want, q, tc.sent)
		require.Equal(t, tc.ok, ok, tc.sent)
	}
}
