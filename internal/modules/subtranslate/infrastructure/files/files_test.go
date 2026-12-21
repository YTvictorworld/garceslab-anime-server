package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
)

func TestFilesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	f := New(dir)
	id := "0123456789abcdef"
	src := application.SourceData{Codec: domain.CodecASS, Header: "[Script Info]", Complete: true, Duration: time.Minute,
		Lines:    []domain.Line{{ReadOrder: 3, Start: time.Second, End: 2 * time.Second, Style: "Default", Text: "Hi, there"}},
		Chapters: []application.Chapter{{Start: 0, End: 90 * time.Second, Title: "Opening"}}}
	if err := f.SaveSource(id, src); err != nil {
		t.Fatal(err)
	}
	got, ok, err := f.LoadSource(id)
	if err != nil || !ok || got.Lines[0] != src.Lines[0] || got.Chapters[0] != src.Chapters[0] || !got.Complete {
		t.Fatalf("%+v %v", got, err)
	}
	f.AppendParts(id, []application.PartLine{{Seq: 1, ReadOrder: 3, Text: "Hola"}})
	f.AppendParts(id, []application.PartLine{{Seq: 2, ReadOrder: 4, Text: "x", Fallback: true}})
	// A torn last line (crash while writing) is skipped.
	p := filepath.Join(dir, "subtranslate", "results", "01", id+".parts.jsonl")
	fh, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	fh.WriteString(`{"q":3,"o":`)
	fh.Close()
	parts, err := f.LoadParts(id)
	if err != nil || len(parts) != 2 || parts[1].Seq != 2 || !parts[1].Fallback {
		t.Fatalf("%+v %v", parts, err)
	}
	if err := f.SaveResult(id, "ass", []byte("data")); err != nil {
		t.Fatal(err)
	}
	data, ext, ok, _ := f.Result(id)
	if !ok || ext != "ass" || string(data) != "data" || f.Size(id) == 0 {
		t.Fatal("result")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "subtranslate", "results", "01"))
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), id) {
			t.Fatalf("only the id names files: %s", e.Name())
		}
	}
	if err := f.Delete(id); err != nil || f.Size(id) != 0 {
		t.Fatal("delete")
	}
	if _, _, err := f.LoadSource("../etc"); err == nil {
		t.Fatal("a bad id is refused")
	}
}

// After a crash in the middle of a line, the next chunk's first line is not glued to the torn
// one (review round 1).
func TestAppendAfterATornLine(t *testing.T) {
	dir := t.TempDir()
	f := New(dir)
	id := "abcdef0123456789"
	f.AppendParts(id, []application.PartLine{{Seq: 1, ReadOrder: 1, Text: "uno"}})
	p := filepath.Join(dir, "subtranslate", "results", "ab", id+".parts.jsonl")
	fh, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	fh.WriteString(`{"q":2,"o":2,"t":"to`)
	fh.Close()
	f.AppendParts(id, []application.PartLine{{Seq: 3, ReadOrder: 3, Text: "tres"}, {Seq: 4, ReadOrder: 4, Text: "cuatro"}})
	parts, err := f.LoadParts(id)
	if err != nil || len(parts) != 3 || parts[1].ReadOrder != 3 || parts[2].ReadOrder != 4 {
		t.Fatalf("%+v %v", parts, err)
	}
}
