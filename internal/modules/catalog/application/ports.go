package application

import "seanime/internal/modules/catalog/contracts/platform"

// The ports: what the use cases need from outside. internal/host passes them through module.go.

// ActivePlatform returns the AniList platform in use now. It is called on every request: the
// platform changes with the AniList login (today it is core.App's AnilistPlatformRef).
type ActivePlatform func() platform.Platform
