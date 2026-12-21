// Package files keeps a translation job's files in the data folder:
//
//	<data>/subtranslate/results/<id[0:2]>/<id>.source.json   the extracted source track
//	<data>/subtranslate/results/<id[0:2]>/<id>.parts.jsonl   translated lines, appended per chunk
//	<data>/subtranslate/results/<id[0:2]>/<id>.ass|.srt      the finished file
//
// Paths come from the job id (random hex): no release or file name ever reaches the disk.
package files

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
)

// Files implements application.Files.
type Files struct {
	root string
	mu   sync.Mutex // serializes appends and writes of one process
}

var _ application.Files = (*Files)(nil)

// New keeps the files under <dataDir>/subtranslate/results.
func New(dataDir string) *Files {
	return &Files{root: filepath.Join(dataDir, "subtranslate", "results")}
}

func validID(id string) bool {
	return regexp.MustCompile(`^[a-f0-9]{8,64}$`).MatchString(id)
}

func (f *Files) dir(id string) (string, error) {
	if !validID(id) {
		return "", fmt.Errorf("subtranslate files: bad job id")
	}
	d := filepath.Join(f.root, id[:2])
	return d, os.MkdirAll(d, 0o700)
}

func (f *Files) path(id, suffix string) (string, error) {
	d, err := f.dir(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, id+suffix), nil
}

type lineFile struct {
	ReadOrder int    `json:"o"`
	StartMS   int64  `json:"s"`
	EndMS     int64  `json:"e"`
	Layer     int    `json:"l,omitempty"`
	Style     string `json:"st,omitempty"`
	Name      string `json:"n,omitempty"`
	MarginL   int    `json:"ml,omitempty"`
	MarginR   int    `json:"mr,omitempty"`
	MarginV   int    `json:"mv,omitempty"`
	Effect    string `json:"ef,omitempty"`
	Text      string `json:"t"`
}

type chapterFile struct {
	StartMS int64  `json:"s"`
	EndMS   int64  `json:"e"`
	Title   string `json:"t"`
}

type sourceFile struct {
	Codec      string        `json:"codec"`
	Header     string        `json:"header"`
	DurationMS int64         `json:"durationMs"`
	Complete   bool          `json:"complete"`
	Lines      []lineFile    `json:"lines"`
	Chapters   []chapterFile `json:"chapters,omitempty"`
}

type partFile struct {
	Seq       int64  `json:"q"`
	ReadOrder int    `json:"o"`
	Text      string `json:"t"`
	Fallback  bool   `json:"f,omitempty"`
}

// writeAtomic writes a file through a temporary file and a rename.
func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SaveSource implements application.Files.
func (f *Files) SaveSource(id string, src application.SourceData) error {
	p, err := f.path(id, ".source.json")
	if err != nil {
		return err
	}
	sf := sourceFile{Codec: src.Codec, Header: src.Header, DurationMS: src.Duration.Milliseconds(), Complete: src.Complete}
	for _, l := range src.Lines {
		sf.Lines = append(sf.Lines, lineFile{ReadOrder: l.ReadOrder, StartMS: l.Start.Milliseconds(), EndMS: l.End.Milliseconds(), Layer: l.Layer,
			Style: l.Style, Name: l.Name, MarginL: l.MarginL, MarginR: l.MarginR, MarginV: l.MarginV, Effect: l.Effect, Text: l.Text})
	}
	for _, c := range src.Chapters {
		sf.Chapters = append(sf.Chapters, chapterFile{StartMS: c.Start.Milliseconds(), EndMS: c.End.Milliseconds(), Title: c.Title})
	}
	data, err := json.Marshal(sf)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return writeAtomic(p, data)
}

// LoadSource implements application.Files.
func (f *Files) LoadSource(id string) (application.SourceData, bool, error) {
	p, err := f.path(id, ".source.json")
	if err != nil {
		return application.SourceData{}, false, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return application.SourceData{}, false, nil
	}
	if err != nil {
		return application.SourceData{}, false, err
	}
	var sf sourceFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return application.SourceData{}, false, fmt.Errorf("subtranslate files: source: %w", err)
	}
	out := application.SourceData{Codec: sf.Codec, Header: sf.Header, Duration: time.Duration(sf.DurationMS) * time.Millisecond, Complete: sf.Complete}
	for _, l := range sf.Lines {
		out.Lines = append(out.Lines, domain.Line{ReadOrder: l.ReadOrder, Start: time.Duration(l.StartMS) * time.Millisecond, End: time.Duration(l.EndMS) * time.Millisecond,
			Layer: l.Layer, Style: l.Style, Name: l.Name, MarginL: l.MarginL, MarginR: l.MarginR, MarginV: l.MarginV, Effect: l.Effect, Text: l.Text})
	}
	for _, c := range sf.Chapters {
		out.Chapters = append(out.Chapters, application.Chapter{Start: time.Duration(c.StartMS) * time.Millisecond, End: time.Duration(c.EndMS) * time.Millisecond, Title: c.Title})
	}
	return out, true, nil
}

// AppendParts implements application.Files: one JSON line per translated line, synced to disk,
// so a restart keeps every validated chunk.
func (f *Files) AppendParts(id string, parts []application.PartLine) error {
	if len(parts) == 0 {
		return nil
	}
	p, err := f.path(id, ".parts.jsonl")
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// A crash in the middle of a line leaves it torn: start on a new line so the next chunk's
	// first line isn't glued to it (LoadParts skips the torn one).
	torn := false
	if st, err := os.Stat(p); err == nil && st.Size() > 0 {
		if rf, err := os.Open(p); err == nil {
			last := make([]byte, 1)
			if _, err := rf.ReadAt(last, st.Size()-1); err == nil && last[0] != '\n' {
				torn = true
			}
			rf.Close()
		}
	}
	fh, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(fh)
	if torn {
		w.WriteByte('\n')
	}
	enc := json.NewEncoder(w)
	for _, pl := range parts {
		if err := enc.Encode(partFile{Seq: pl.Seq, ReadOrder: pl.ReadOrder, Text: pl.Text, Fallback: pl.Fallback}); err != nil {
			fh.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		fh.Close()
		return err
	}
	if err := fh.Sync(); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

// LoadParts implements application.Files. A torn last line (a crash while writing) is skipped.
func (f *Files) LoadParts(id string) ([]application.PartLine, error) {
	p, err := f.path(id, ".parts.jsonl")
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fh, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	var out []application.PartLine
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		var pf partFile
		if json.Unmarshal(sc.Bytes(), &pf) != nil {
			continue
		}
		out = append(out, application.PartLine{Seq: pf.Seq, ReadOrder: pf.ReadOrder, Text: pf.Text, Fallback: pf.Fallback})
	}
	return out, sc.Err()
}

// SaveResult implements application.Files (ext "ass" or "srt").
func (f *Files) SaveResult(id string, ext string, data []byte) error {
	if ext != "ass" && ext != "srt" {
		return fmt.Errorf("subtranslate files: bad extension")
	}
	p, err := f.path(id, "."+ext)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return writeAtomic(p, data)
}

// Result implements application.Files.
func (f *Files) Result(id string) ([]byte, string, bool, error) {
	for _, ext := range []string{"ass", "srt"} {
		p, err := f.path(id, "."+ext)
		if err != nil {
			return nil, "", false, err
		}
		data, err := os.ReadFile(p)
		if err == nil {
			return data, ext, true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, "", false, err
		}
	}
	return nil, "", false, nil
}

// Size implements application.Files: the bytes of every file of the job.
func (f *Files) Size(id string) int64 {
	var total int64
	for _, s := range []string{".source.json", ".parts.jsonl", ".ass", ".srt"} {
		p, err := f.path(id, s)
		if err != nil {
			return 0
		}
		if st, err := os.Stat(p); err == nil {
			total += st.Size()
		}
	}
	return total
}

// Delete implements application.Files.
func (f *Files) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range []string{".source.json", ".parts.jsonl", ".ass", ".srt", ".source.json.tmp", ".ass.tmp", ".srt.tmp"} {
		p, err := f.path(id, s)
		if err != nil {
			return err
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
