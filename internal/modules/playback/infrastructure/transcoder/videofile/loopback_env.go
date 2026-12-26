package videofile

import (
	"os"
	"strings"
)

// IsLoopbackURL reports whether input is an http URL on this machine (the server's loopback
// source of a debrid stream, plan #100 step 6).
func IsLoopbackURL(input string) bool {
	return strings.HasPrefix(input, "http://127.0.0.1:") || strings.HasPrefix(input, "http://localhost:") ||
		strings.HasPrefix(input, "http://[::1]:")
}

// LoopbackSafeEnv is the environment of an ffmpeg or ffprobe that reads input: for a loopback
// URL it is this process's environment without any proxy setting, and with no_proxy naming the
// loopback addresses. ffmpeg sends an http input through the proxy http_proxy names, 127.0.0.1
// included, and the URL carries the session's secret: it must never leave the machine. Nil
// (inherit the environment) for any other input. Every ffmpeg and ffprobe the transcoder runs
// on an input sets its Env from here.
func LoopbackSafeEnv(input string) []string {
	if !IsLoopbackURL(input) {
		return nil
	}
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToLower(name) {
		case "http_proxy", "https_proxy", "all_proxy", "no_proxy":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "no_proxy=127.0.0.1,localhost,::1")
}
