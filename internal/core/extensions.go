package core

import (
	extension "seanime/internal/modules/extensions/contracts"

	"github.com/rs/zerolog"
)

func LoadCustomSourceExtensions(extensionRepository extension.Repository) {
	extensionRepository.LoadOnlyWrapper([]extension.Type{extension.TypeCustomSource}, func() {
		extensionRepository.ReloadExternalExtensions()
	})
}

func LoadExtensions(extensionRepository extension.Repository, logger *zerolog.Logger, config *Config) {
	// The built-in "Local" manga provider went with the manga reader (parked, internal/parked/manga).

	// Load external extensions
	//extensionRepository.ReloadExternalExtensions()
	extensionRepository.LoadOnlyWrapper([]extension.Type{extension.TypeMangaProvider, extension.TypeOnlinestreamProvider, extension.TypeAnimeTorrentProvider, extension.TypePlugin}, func() {
		extensionRepository.ReloadExternalExtensions()
	})
}
