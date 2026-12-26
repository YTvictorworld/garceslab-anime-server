// Command make-pgs-fixtures writes the image subtitle files (dialogue.sup, signs.sup) and the
// font of the generated test videos into the folder given as its only argument. It is run by
// scripts/fixtures/make-transcode-fixtures.sh.
package main

import (
	"fmt"
	"os"

	"seanime/internal/testutil/pgsfixture"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: make-pgs-fixtures <output folder>")
		os.Exit(2)
	}
	if err := pgsfixture.WriteFiles(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "make-pgs-fixtures:", err)
		os.Exit(1)
	}
}
