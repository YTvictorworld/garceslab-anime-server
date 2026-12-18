package httputil

import (
	"bytes"
	"context"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// slowSyncFile is a cache file whose Sync blocks until release is closed, like an fsync on a busy
// disk (seconds under load).
type slowSyncFile struct {
	*os.File
	syncing chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *slowSyncFile) Sync() error {
	f.once.Do(func() { close(f.syncing) })
	<-f.release
	return f.File.Sync()
}

func newTestFileStream(t *testing.T, size int64) *FileStream {
	t.Helper()
	logger := zerolog.Nop()
	fs, err := NewFileStream(context.Background(), &logger, size)
	require.NoError(t, err)
	t.Cleanup(func() { _ = fs.Close() })
	return fs
}

// Regression test for #199: under load, a seek in a direct stream (an open-ended Range request)
// waited seconds before the server sent the answer's headers. Each request opens a reader on the
// stream's file cache, and the request before it, once it had copied its part from the debrid
// service, flushed the cache file to disk (fsync) while holding the cache's lock; the new reader
// waited for that lock. A reader must open while a finished write is still being flushed.
func TestNewReaderDoesNotWaitForTheDiskFlushOfAFinishedWrite(t *testing.T) {
	payload := bytes.Repeat([]byte("seanime"), 8*1024)
	fs := newTestFileStream(t, int64(len(payload)))
	slow := &slowSyncFile{File: fs.file.(*os.File), syncing: make(chan struct{}), release: make(chan struct{})}
	fs.file = slow
	defer close(slow.release)

	written := make(chan error, 1)
	go func() { written <- fs.WriteAndFlush(bytes.NewReader(payload), io.Discard, 0) }()

	// Wait until the write is done copying: either it is flushing to disk now, or it returned.
	select {
	case <-slow.syncing:
	case err := <-written:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the write didn't finish copying")
	}

	opened := make(chan error, 1)
	go func() {
		r, err := fs.NewReader()
		if err == nil {
			defer r.Close()
			buf := make([]byte, 7)
			_, err = io.ReadFull(r, buf)
			if err == nil && string(buf) != "seanime" {
				err = io.ErrUnexpectedEOF
			}
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("opening a reader waited for the disk flush of a finished write (issue #199)")
	}
}

// BenchmarkFileStreamWriteAndRead measures what a direct-stream request does with the file
// cache: copy 4 MiB from the service into the cache (and to the client), then read it back
// through a new reader, as the next Range request does.
func BenchmarkFileStreamWriteAndRead(b *testing.B) {
	payload := bytes.Repeat([]byte{1, 2, 3, 4, 5, 6, 7, 8}, 512*1024)
	logger := zerolog.Nop()
	buf := make([]byte, 32*1024)
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fs, err := NewFileStream(context.Background(), &logger, int64(len(payload)))
		if err != nil {
			b.Fatal(err)
		}
		if err := fs.WriteAndFlush(bytes.NewReader(payload), io.Discard, 0); err != nil {
			b.Fatal(err)
		}
		r, err := fs.NewReader()
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.CopyBuffer(io.Discard, io.LimitReader(r, int64(len(payload))), buf); err != nil {
			b.Fatal(err)
		}
		_ = r.Close()
		_ = fs.Close()
	}
}
