package models

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// The schema of a local.db created by the old offline mode (internal/local, tag before-parking),
// as SQLite printed it.
var oldSchema = []string{
	"CREATE TABLE `settings` (`id` integer PRIMARY KEY AUTOINCREMENT,`created_at` datetime,`updated_at` datetime,`updated` numeric)",
	"CREATE TABLE `local_collections` (`id` integer PRIMARY KEY AUTOINCREMENT,`created_at` datetime,`updated_at` datetime,`type` text,`value` blob)",
	"CREATE TABLE `simulated_collections` (`id` integer PRIMARY KEY AUTOINCREMENT,`created_at` datetime,`updated_at` datetime,`type` text,`value` blob)",
	"CREATE TABLE `anime_snapshots` (`id` integer PRIMARY KEY AUTOINCREMENT,`created_at` datetime,`updated_at` datetime,`media_id` integer,`anime_metadata` blob,`banner_image_path` text,`cover_image_path` text,`episode_image_paths` blob,`reference_key` text)",
	"CREATE TABLE `manga_snapshots` (`id` integer PRIMARY KEY AUTOINCREMENT,`created_at` datetime,`updated_at` datetime,`media_id` integer,`chapter_Containers` blob,`banner_image_path` text,`cover_image_path` text,`reference_key` text)",
	"CREATE TABLE `tracked_media` (`id` integer PRIMARY KEY AUTOINCREMENT,`created_at` datetime,`updated_at` datetime,`media_id` integer,`type` text)",
}

func schemaOf(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Name, Sql string }
	if err := db.Raw("SELECT name, sql FROM sqlite_master WHERE type = 'table' AND name != 'sqlite_sequence'").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Name] = r.Sql
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	return out
}

// An existing local.db opens with the same tables and columns, keeps its data, and the
// "no account" anime collection can still be read for the profile importer.
func TestOpenKeepsAnExistingDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	old, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range oldSchema {
		if err := old.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	collection := `{"MediaListCollection":{"lists":[{"name":"Watching","entries":[{"id":7,"progress":3,"media":{"id":21}}]}]}}`
	if err := old.Exec("INSERT INTO simulated_collections (type, value) VALUES ('anime', ?), ('manga', ?)", []byte(collection), []byte(`{}`)).Error; err != nil {
		t.Fatal(err)
	}
	if err := old.Exec("INSERT INTO tracked_media (media_id, type) VALUES (21, 'anime')").Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := old.DB()
	_ = sqlDB.Close()
	before := schemaOf(t, path)

	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ac, ok, err := d.SimulatedAnimeCollection()
	if err != nil || !ok {
		t.Fatalf("SimulatedAnimeCollection = %v, %v, %v", ac, ok, err)
	}
	lists := ac.GetMediaListCollection().GetLists()
	if len(lists) != 1 || len(lists[0].GetEntries()) != 1 || lists[0].GetEntries()[0].GetMedia().GetID() != 21 {
		t.Fatalf("collection not read back: %+v", ac)
	}
	var tracked int64
	d.db.Model(&TrackedMedia{}).Count(&tracked)
	if tracked != 1 {
		t.Fatalf("tracked media rows = %d, want 1", tracked)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	after := schemaOf(t, path)
	if len(after) != len(before) {
		t.Fatalf("tables before %v, after %v", before, after)
	}
	for name, sql := range before {
		if after[name] != sql {
			t.Errorf("table %s changed:\n before %s\n after  %s", name, sql, after[name])
		}
	}
}

// A new folder gets the same tables, and no collection means ok == false, without an error.
func TestOpenCreatesTheTables(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "offline")
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ac, ok, err := d.SimulatedAnimeCollection()
	if ac != nil || ok || err != nil {
		t.Fatalf("empty database: %v, %v, %v", ac, ok, err)
	}
	_ = d.Close()
	got := schemaOf(t, filepath.Join(dir, FileName))
	for _, stmt := range oldSchema {
		found := false
		for _, sql := range got {
			if sql == stmt {
				found = true
			}
		}
		if !found {
			t.Errorf("missing or different table: %s\n got %v", stmt, got)
		}
	}
}
