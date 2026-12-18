package webapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestImportAuditSource(t *testing.T) {
	assert.Equal(t, "Public AniList list", importAuditSource("/api/v1/profiles/:id/import/anilist"))
	assert.Equal(t, "The server's AniList account", importAuditSource("/api/v1/profiles/:id/import/server-account"))
	assert.Equal(t, "JSON file", importAuditSource("/api/v1/profiles/:id/import/json"))
	assert.Equal(t, "", importAuditSource("/api/v1/other"))
}
