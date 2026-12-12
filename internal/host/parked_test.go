package host

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Offline mode is parked, but the profile importer still reads the "no account" anime collection
// from local.db (owner's decision, #155).
func TestServerLocalAccountCollectionReadsTheParkedOfflineDatabase(t *testing.T) {
	dir := t.TempDir()
	if c, ok := serverLocalAccountCollection(dir); ok || c != nil {
		t.Fatalf("empty folder: %v, %v", c, ok)
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "local.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	value := `{"MediaListCollection":{"lists":[{"name":"Watching","entries":[{"id":7,"media":{"id":21}}]}]}}`
	if err := db.Exec("INSERT INTO simulated_collections (type, value) VALUES ('anime', ?)", []byte(value)).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()

	c, ok := serverLocalAccountCollection(dir)
	if !ok || c == nil {
		t.Fatalf("collection not read: %v, %v", c, ok)
	}
	if got := c.GetMediaListCollection().GetLists()[0].GetEntries()[0].GetMedia().GetID(); got != 21 {
		t.Fatalf("media id %d, want 21", got)
	}
}
