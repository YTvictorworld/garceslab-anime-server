package cassette

import "seanime/internal/modules/playback/infrastructure/transcoder/videofile"

// SessionKey names a transcode session. Several people can each have their own session at once
// (plan #100, step 5): a session is found by its key, not by the one file being played, and
// ending one doesn't touch the others.
type SessionKey string

// Source is what a session transcodes.
type Source struct {
	// Key names the session: the same key reaches the same session.
	Key SessionKey
	// Input is what ffmpeg reads (-i): a local file's path, or a URL.
	Input string
	// Hash names the session's segment folder and its keyframe cache entry. Two live sessions
	// must not share it (a session's end removes its folder): a local file's content hash is
	// unique per file key, and a remote stream's session uses its own random id.
	Hash      string
	MediaInfo *videofile.MediaInfo
	// Remote is true when Input is a URL read over HTTP (the server's loopback source of a
	// debrid stream, plan #100 step 6): ffmpeg then reconnects after a dropped connection and
	// may only use HTTP over TCP and the video container formats.
	Remote bool
}

// fileKey is the session key of a local file: one session per file path, as before sessions had
// keys.
func fileKey(path string) SessionKey {
	return SessionKey("file:" + path)
}

// FileSource is the source of a local file: the transcoder's routes for local files (one session
// per file path) use it.
func FileSource(path, hash string, info *videofile.MediaInfo) Source {
	return Source{Key: fileKey(path), Input: path, Hash: hash, MediaInfo: info}
}

// remoteInputArgs are ffmpeg's input options for a remote source: reconnect after a dropped
// connection (the loopback source answers ranged requests, so ffmpeg resumes where it was), and
// accept only HTTP over TCP and the video container formats, so a crafted file can't make ffmpeg
// open another protocol or a playlist.
func remoteInputArgs(remote bool) []string {
	if !remote {
		return nil
	}
	return []string{
		"-reconnect", "1",
		"-reconnect_on_network_error", "1",
		"-reconnect_delay_max", "5",
		"-protocol_whitelist", "http,tcp",
		"-format_whitelist", "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2",
	}
}
