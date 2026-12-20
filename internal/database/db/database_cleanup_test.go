package db_test

import (
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/host/seanimedb"
	playbacksqlite "seanime/internal/modules/playback/infrastructure/sqlite"
	"seanime/internal/util"
	"sync"
	"testing"
	"time"

	"github.com/dustin/go-humanize"
)

func TestDatabaseCleanupManager(t *testing.T) {
	tempDir := t.TempDir()
	logger := util.NewLogger()

	database, err := seanimedb.OpenForTests(tempDir, "cleanup_test", logger)
	if err != nil {
		t.Fatalf("Failed to create test database: %v", err)
	}
	// Close the database before t.TempDir removes its directory. Without this the open handles
	// kept the deleted multi-GB file (and its WAL) alive, so every -count iteration leaked its
	// disk space and file descriptors until the process ended (#358).
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Failed to close test database: %v", err)
		}
	})

	// scan_summaries belongs to the parked scanner (internal/parked/scanner/models); the test
	// creates it with a row type of its own.
	if err := database.Handle().Gorm().AutoMigrate(&scanSummaryRow{}); err != nil {
		t.Fatal(err)
	}

	t.Log("Populating database with test data...")
	populateCleanupTestData(t, database)

	checkTableCounts(t, database, "before cleanup")

	dbPath := filepath.Join(tempDir, "cleanup_test.db")
	if stat, err := os.Stat(dbPath); err != nil {
		t.Errorf("Database file does not exist: %v", err)
	} else {
		t.Logf("Database file size: %s bytes", humanize.Bytes(uint64(stat.Size())))
	}

	t.Log("Running database cleanup...")
	database.RunDatabaseCleanup()

	// DEVNOTE: Locking issues occur when running this in parallel to many writes
	//go func() {
	//database.TrimLocalFileEntries()
	//database.TrimTorrentstreamHistory()
	//database.TrimScanSummaryEntries()
	//}()

	t.Log("Launching many write operations...")
	time.Sleep(100 * time.Millisecond)
	var writers sync.WaitGroup
	for i := 0; i < 1000; i++ {
		writers.Add(1)
		go func(i int) {
			defer writers.Done()
			database.Handle().Gorm().Create(&scanSummaryRow{Value: []byte(fmt.Sprintf("scan summary data %d - %s", i, generateCleanupTestData(500)))})
		}(i)
	}
	// Wait for every writer: none may outlive the test or touch a closed database.
	writers.Wait()

	checkTableCounts(t, database, "after cleanup")

	if stat, err := os.Stat(dbPath); err != nil {
		t.Errorf("Database file does not exist: %v", err)
	} else {
		t.Logf("Database file size: %s bytes", humanize.Bytes(uint64(stat.Size())))
	}

	t.Log("Cleanup manager test completed successfully")
}

// The rows are small on purpose: the trims count rows, not bytes, and a payload of 500 KB x 10000
// rows made every run write ~5.5 GB (#358).
func populateCleanupTestData(t *testing.T, database *db.Database) {
	for i := 0; i < 10000; i++ {
		scanSummary := &scanSummaryRow{
			Value: []byte(fmt.Sprintf("scan summary data %d - %s", i, generateCleanupTestData(500))),
		}
		err := database.Handle().Gorm().Create(scanSummary).Error
		if err != nil {
			t.Fatalf("Failed to create scan summary: %v", err)
		}
	}

	for i := 0; i < 10000; i++ {
		localFiles := &models.LocalFiles{
			Value: []byte(fmt.Sprintf("local files data %d - %s", i, generateCleanupTestData(1000))),
		}
		err := database.Handle().Gorm().Create(localFiles).Error
		if err != nil {
			t.Fatalf("Failed to create local files: %v", err)
		}
	}

	for i := 0; i < 1000; i++ {
		history := &playbacksqlite.TorrentstreamHistory{
			MediaId: i % 10,
			Torrent: []byte(fmt.Sprintf("torrent data %d - %s", i, generateCleanupTestData(500))),
		}
		err := database.Handle().Gorm().Create(history).Error
		if err != nil {
			t.Fatalf("Failed to create torrent stream history: %v", err)
		}
	}
}

func checkTableCounts(t *testing.T, database *db.Database, phase string) {
	var scanCount, localCount, torrentCount int64

	err := database.Handle().Gorm().Model(&scanSummaryRow{}).Count(&scanCount).Error
	if err != nil {
		t.Errorf("Failed to count scan summaries: %v", err)
	}

	err = database.Handle().Gorm().Model(&models.LocalFiles{}).Count(&localCount).Error
	if err != nil {
		t.Errorf("Failed to count local files: %v", err)
	}

	err = database.Handle().Gorm().Model(&playbacksqlite.TorrentstreamHistory{}).Count(&torrentCount).Error
	if err != nil {
		t.Errorf("Failed to count torrent stream history: %v", err)
	}

	t.Logf("Record counts %s: ScanSummary=%d, LocalFiles=%d, TorrentstreamHistory=%d",
		phase, scanCount, localCount, torrentCount)

	if phase == "after cleanup" {
		//if scanCount > 10 {
		//	t.Errorf("Expected scan summaries to be trimmed to ≤10, got %d", scanCount)
		//}
		if localCount > 10 {
			t.Errorf("Expected local files to be trimmed to ≤10, got %d", localCount)
		}
		if torrentCount > 50 {
			t.Errorf("Expected torrent stream history to be trimmed to ≤50, got %d", torrentCount)
		}

		//var minScanSummary scanSummaryRow
		//if err := database.Handle().Gorm().Order("id asc").First(&minScanSummary).Error; err != nil {
		//	t.Errorf("Failed to get min scan summary: %v", err)
		//} else if minScanSummary.ID != 996 {
		//	t.Errorf("Expected min scan summary ID to be 991, got %d", minScanSummary.ID)
		//}

		var minLocalFiles models.LocalFiles
		if err := database.Handle().Gorm().Order("id asc").First(&minLocalFiles).Error; err != nil {
			t.Errorf("Failed to get min local files: %v", err)
		} else if minLocalFiles.ID != 9996 {
			t.Errorf("Expected min local files ID to be 991, got %d", minLocalFiles.ID)
		}

		var minTorrentHistory playbacksqlite.TorrentstreamHistory
		if err := database.Handle().Gorm().Order("id asc").First(&minTorrentHistory).Error; err != nil {
			t.Errorf("Failed to get min torrent history: %v", err)
		} else if minTorrentHistory.ID != 961 {
			t.Errorf("Expected min torrent history ID to be 951, got %d", minTorrentHistory.ID)
		}
	}
}

func generateCleanupTestData(length int) string {
	data := make([]byte, length)
	for i := range data {
		data[i] = byte('A' + (i % 26))
	}
	return string(data)
}

// scanSummaryRow is a row of scan_summaries (the parked scanner's table, refactor step S-16b).
type scanSummaryRow struct {
	models.BaseModel
	Value []byte `gorm:"column:value"`
}

func (scanSummaryRow) TableName() string { return "scan_summaries" }
