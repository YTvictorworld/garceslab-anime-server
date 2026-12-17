package host

import (
	"seanime/internal/modules/episodetags"
	"seanime/internal/modules/titleindex"
	"seanime/internal/modules/tvupdates"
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

// titleIndexConfig reads SEANIME_TITLE_INDEX_DISABLED ("1" or "true" in any of its usual cases
// turn the title index off; titleindex.Disabled has the exact rule).
func titleIndexConfig(getenv func(string) string) titleindex.Config {
	return titleindex.Config{Disabled: titleindex.Disabled(getenv)}
}

// tvUpdatesConfig reads the TV updater set by the environment: SEANIME_TV_UPDATER_URL,
// SEANIME_TV_UPDATER_TOKEN and SEANIME_TV_UPDATER_TOKEN_FILE (the module trims and checks them).
func tvUpdatesConfig(getenv func(string) string) tvupdates.Config {
	return tvupdates.Config{
		URL:       getenv(tvupdates.EnvURL),
		Token:     getenv(tvupdates.EnvToken),
		TokenFile: getenv(tvupdates.EnvTokenFile),
	}
}
