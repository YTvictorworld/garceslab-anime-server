package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Clients never learn which debrid service the server uses: no service name and no link (its
// host names the service) in what they read.
func TestClientText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"the release's files were not found within 2h0m0s", "the release's files were not found within 2h0m0s"},
		{"torbox: Failed to add torrent: code 500", "debrid service: Failed to add torrent: code 500"},
		{"TorBox did not answer", "debrid service did not answer"},
		{"realdebrid: Failed to select files", "debrid service: Failed to select files"},
		{"Real-Debrid is down", "debrid service is down"},
		{"alldebrid: bad magnet; AllDebrid said no", "debrid service: bad magnet; debrid service said no"},
		{"premiumize: transfer failed", "debrid service: transfer failed"},
		{`torbox: Failed to get torrent: Get "https://api.torbox.app/…": EOF`, `debrid service: Failed to get torrent: Get "(link)": EOF`},
		{"failed to load playback info: read https://store-031.weur.tb-cdn.st/dl/x.mkv: reset", "failed to load playback info: read (link): reset"},
		{"host store-031.weur.tb-cdn.st refused", "host debrid service refused"},
		{"a debrid service error", "a debrid service error"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, ClientText(tt.in), tt.in)
	}
}
