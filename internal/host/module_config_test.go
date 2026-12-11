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
