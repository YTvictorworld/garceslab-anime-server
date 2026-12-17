package host

import (
	"reflect"
	"testing"
)

func TestEpisodeTagsConfigFromTheEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name               string
		disabled, provider string
		wantDisabled       bool
		wantProviders      []string
	}{
		{name: "unset", wantDisabled: false, wantProviders: nil},
		{name: "true", disabled: "true", wantDisabled: true},
		{name: "1", disabled: "1", wantDisabled: true},
		{name: "TRUE", disabled: "TRUE", wantDisabled: true},
		{name: "false", disabled: "false", wantDisabled: false},
		{name: "not a boolean", disabled: "yes", wantDisabled: false}, // strconv.ParseBool, as before
		{
			name:          "providers",
			provider:      " jikan , tenrai,,nope, jikan4=https://mirror.example/v4/ ",
			wantProviders: []string{"jikan", "tenrai", "nope", "jikan4=https://mirror.example/v4/"},
		},
		{name: "only commas", provider: " , ,", wantProviders: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{
				"SEANIME_EPISODE_TAGS_DISABLED":  tc.disabled,
				"SEANIME_EPISODE_TAGS_PROVIDERS": tc.provider,
			}
			cfg := episodeTagsConfig(func(k string) string { return env[k] })
			if cfg.Disabled != tc.wantDisabled {
				t.Errorf("Disabled = %v, want %v", cfg.Disabled, tc.wantDisabled)
			}
			if !reflect.DeepEqual(cfg.Providers, tc.wantProviders) {
				t.Errorf("Providers = %q, want %q", cfg.Providers, tc.wantProviders)
			}
		})
	}
}

// The title index's switch keeps the rule it had in internal/titleindex (refactor step S-09):
// "1" and "true", "TRUE", "True"; anything else leaves the index on.
func TestTitleIndexConfigFromTheEnvironment(t *testing.T) {
	for value, want := range map[string]bool{"": false, "1": true, "true": true, "TRUE": true, "True": true, "t": false, "yes": false, "0": false} {
		env := map[string]string{"SEANIME_TITLE_INDEX_DISABLED": value}
		if got := titleIndexConfig(func(k string) string { return env[k] }).Disabled; got != want {
			t.Errorf("SEANIME_TITLE_INDEX_DISABLED=%q: Disabled = %v, want %v", value, got, want)
		}
	}
}

// The TV updater's variables reach the module as they are; the module trims and checks them.
func TestTVUpdatesConfigFromTheEnvironment(t *testing.T) {
	env := map[string]string{
		"SEANIME_TV_UPDATER_URL":        " http://192.0.2.10:8095 ",
		"SEANIME_TV_UPDATER_TOKEN":      "made-up-token",
		"SEANIME_TV_UPDATER_TOKEN_FILE": "/run/secrets/tv",
	}
	cfg := tvUpdatesConfig(func(k string) string { return env[k] })
	if cfg.URL != " http://192.0.2.10:8095 " || cfg.Token != "made-up-token" || cfg.TokenFile != "/run/secrets/tv" {
		t.Errorf("config = %+v", cfg)
	}
}
