package logging

import "testing"

// #100: the server's loopback source URL carries a per-session secret ("k=") and the playback
// URLs a token ("token="); neither may reach a log line, inside a URL or on its own (an ffmpeg
// message, a logged argument list).
func TestRedactTextPlaybackSecrets(t *testing.T) {
	checkRedacted(t, []struct{ in, want string }{
		{`http://127.0.0.1:41234/source/abc?k=FAKEsecret0123`, `http://127.0.0.1:41234/…`},
		{`[http @ 0x55] HTTP error 410 Gone: http://127.0.0.1:41234/source/abc?k=FAKEsecret0123: Server returned 4XX`,
			`[http @ 0x55] HTTP error 410 Gone: http://127.0.0.1:41234/…: Server returned 4XX`},
		{`-i /source/abc?k=FAKEsecret0123 -map 0:V:0`, `-i /source/abc?k=<hidden> -map 0:V:0`},
		{`/source/abc?x=1&k=FAKEsecret0123&y=2`, `/source/abc?x=1&k=<hidden>&y=2`},
		{`/api/v1/playback/hls/abc/master.m3u8?token=FAKEtoken0123`, `/api/v1/playback/hls/abc/master.m3u8?token=<hidden>`},
		{`k=3 and kk=4 stay`, `k=3 and kk=4 stay`},
	})
}
