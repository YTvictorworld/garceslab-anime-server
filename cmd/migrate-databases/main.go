// Command migrate-databases runs the server's versioned database migrations (seanime.db and
// profiles.db) on a data folder and exits, without starting the server (refactor step S-20). It
// is meant for a COPY of a real data folder: scripts/migrations-check.sh makes the copy, runs this
// on it and compares the schema, the row counts and the integrity checks before and after.
//
//	go run ./cmd/migrate-databases -datadir /path/to/copy -on-a-copy
package main

import (
	"flag"
	"fmt"
	"os"

	"seanime/internal/host"

	"github.com/rs/zerolog"
)

func main() {
	dataDir := flag.String("datadir", "", "the data folder (a copy) with seanime.db and profiles.db")
	onACopy := flag.Bool("on-a-copy", false, "confirm that -datadir is a copy, not a server's live folder")
	flag.Parse()
	if *dataDir == "" || !*onACopy {
		fmt.Fprintln(os.Stderr, "usage: migrate-databases -datadir <copy of a data folder> -on-a-copy")
		os.Exit(2)
	}
	if os.Getenv("TEST_ENV") == "true" {
		// With TEST_ENV the database package opens an in-memory seanime.db instead of the file.
		fmt.Fprintln(os.Stderr, "migrate-databases: unset TEST_ENV first")
		os.Exit(2)
	}
	logger := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr}).With().Timestamp().Logger()
	if err := host.MigrateDatabases(*dataDir, &logger); err != nil {
		fmt.Fprintln(os.Stderr, "migrate-databases:", err)
		os.Exit(1)
	}
	fmt.Println("migrations applied")
}
