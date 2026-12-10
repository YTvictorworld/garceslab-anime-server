package host

import (
	"seanime/internal/modules/episodetags"
	"strconv"
	"strings"
)

// The modules' configuration comes from here: host reads the environment variables and passes
// each module a typed Config in its Deps, so no module reads the environment itself.

// episodeTagsConfig reads SEANIME_EPISODE_TAGS_DISABLED ("true", "1", ... turn the feature off;
// anything else, or unset, leaves it on) and SEANIME_EPISODE_TAGS_PROVIDERS (a comma-separated
// list; items are trimmed and empty ones dropped). getenv is os.Getenv outside tests.
func episodeTagsConfig(getenv func(string) string) episodetags.Config {
	disabled, _ := strconv.ParseBool(getenv(episodetags.DisableEnvVar))
	var providers []string
	for _, item := range strings.Split(getenv(episodetags.ProvidersEnvVar), ",") {
		if item = strings.TrimSpace(item); item != "" {
			providers = append(providers, item)
		}
	}
	return episodetags.Config{Disabled: disabled, Providers: providers}
}
