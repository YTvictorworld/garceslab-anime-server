package core

import (
	"seanime/internal/modules/system/contracts/features"

	"github.com/rs/zerolog"
)

// The features that can be switched off, their manager and the feature flags' type are in
// internal/modules/system/contracts/features (refactor step S-19 (b)); the flags come from the
// configuration here.

// NewFeatureFlags initializes the feature flags
func NewFeatureFlags(cfg *Config, logger *zerolog.Logger) features.FeatureFlags {
	ff := features.FeatureFlags{
		BuiltinTorrentClient: cfg.Experimental.BuiltinTorrentClient,
		DummyDebrid:          cfg.Experimental.DummyDebrid,
	}

	checkExperimentalFeatureFlags(&ff, cfg, logger)

	return ff
}

func checkExperimentalFeatureFlags(ff *features.FeatureFlags, cfg *Config, logger *zerolog.Logger) {

	if ff.BuiltinTorrentClient {
		logger.Warn().Msg("app: [Feature flag] 'Built-in Torrent Client' experimental feature is enabled")
	}
	if ff.DummyDebrid {
		logger.Warn().Msg("app: [Feature flag] 'Dummy Debrid' experimental feature is enabled")
	}
}
