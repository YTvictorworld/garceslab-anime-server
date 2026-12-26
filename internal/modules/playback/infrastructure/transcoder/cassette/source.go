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
