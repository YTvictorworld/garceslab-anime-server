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

// The person's pick is remembered per place: at home ("home") and away ("away"). A pick of the
// original made at home doesn't follow the device to the tailnet, where it would stall.
func TestPickQualityPerNetwork(t *testing.T) {
	picks := map[string]string{"home": "original"}
	require.Equal(t, "original", PickQuality("", picks, NetworkLAN))
	require.Equal(t, "", PickQuality("", picks, NetworkTailnet), "away: the server's default (Auto)")
	require.Equal(t, "", PickQuality("", picks, NetworkInternet))
	picks["away"] = "480p"
	require.Equal(t, "480p", PickQuality("", picks, NetworkTailnet))
	require.Equal(t, "720p", PickQuality("720p", picks, NetworkLAN), "a quality named outright wins")
	require.Equal(t, "", PickQuality("", nil, NetworkLAN))
	require.Equal(t, "home", NetworkClass(NetworkLAN))
	require.Equal(t, "away", NetworkClass(NetworkTailnet))
}
