package nginx

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// readWithin fails the test when read does not return promptly, which is
// what an unbounded or blocking read looks like.
func readWithin(t *testing.T, read func() ([]byte, error)) ([]byte, error) {
	t.Helper()
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := read()
		done <- result{data, err}
	}()
	select {
	case r := <-done:
		return r.data, r.err
	case <-time.After(10 * time.Second):
		t.Fatal("read did not return")
		return nil, nil
	}
}

func TestReadRegularFileReadsRegularFileWithinLimit(t *testing.T) {
	useLocalTargetFilesystem(t)
	path := filepath.Join(t.TempDir(), "mime.types")
	if err := os.WriteFile(path, []byte("types { text/html html; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := ReadRegularFile(path, 1024)
	if err != nil || string(data) != "types { text/html html; }\n" {
		t.Fatalf("got %q, %v", data, err)
	}
	if _, err := ReadRegularFile(path, 4); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("file above the limit: got %v, want ErrFileTooLarge", err)
	}
}

func TestReadRegularFileRefusesDirectory(t *testing.T) {
	useLocalTargetFilesystem(t)
	if _, err := ReadRegularFile(t.TempDir(), 1024); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("got %v, want ErrNotRegularFile", err)
	}
}

func TestReadRegularFileRefusesDevZero(t *testing.T) {
	if info, err := os.Stat("/dev/zero"); err != nil || info.Mode().IsRegular() {
		t.Skip("/dev/zero is not available")
	}
	useLocalTargetFilesystem(t)
	if _, err := readWithin(t, func() ([]byte, error) { return ReadRegularFile("/dev/zero", 1024) }); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("got %v, want ErrNotRegularFile", err)
	}
}

// fakeStatFile is an open file whose own Stat and contents can disagree with
// the stat taken before it was opened, as when the file is swapped or grows
// in between.
type fakeStatFile struct {
	io.Reader
	info os.FileInfo
}

func (f fakeStatFile) Close() error               { return nil }
func (f fakeStatFile) Stat() (os.FileInfo, error) { return f.info, nil }

type fakeFileInfo struct {
	mode os.FileMode
	size int64
}

func (i fakeFileInfo) Name() string       { return "f" }
func (i fakeFileInfo) Size() int64        { return i.size }
func (i fakeFileInfo) Mode() os.FileMode  { return i.mode }
func (i fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (i fakeFileInfo) IsDir() bool        { return i.mode.IsDir() }
func (i fakeFileInfo) Sys() any           { return nil }

type endlessReader struct{}

func (endlessReader) Read(p []byte) (int, error) { return len(p), nil }

func statAs(info os.FileInfo) func(string) (os.FileInfo, error) {
	return func(string) (os.FileInfo, error) { return info, nil }
}

// A file that reports a small size but reads on and on is cut at the limit.
func TestReadRegularFileBoundsTheReadItself(t *testing.T) {
	small := fakeFileInfo{size: 10}
	_, err := readWithin(t, func() ([]byte, error) {
		return readRegularFile("grows", 64, statAs(small), func(string) (statFile, error) {
			return fakeStatFile{Reader: endlessReader{}, info: small}, nil
		})
	})
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("got %v, want ErrFileTooLarge", err)
	}
}

// A path that was a regular file at the stat but is a FIFO once open is not
// read.
func TestReadRegularFileRechecksTheOpenFile(t *testing.T) {
	_, err := readRegularFile("swapped", 64, statAs(fakeFileInfo{size: 1}), func(string) (statFile, error) {
		return fakeStatFile{Reader: strings.NewReader("x"), info: fakeFileInfo{mode: os.ModeNamedPipe}}, nil
	})
	if !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("got %v, want ErrNotRegularFile", err)
	}
}

// An open that blocks, as an SFTP server opening a FIFO does, times out.
func TestReadRegularFileTimesOutABlockingOpen(t *testing.T) {
	previous := regularFileReadTimeout
	regularFileReadTimeout = 50 * time.Millisecond
	t.Cleanup(func() { regularFileReadTimeout = previous })

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	_, err := readWithin(t, func() ([]byte, error) {
		return readRegularFile("blocks", 64, statAs(fakeFileInfo{size: 1}), func(string) (statFile, error) {
			<-release
			return nil, errors.New("released")
		})
	})
	if !errors.Is(err, ErrFileReadTimeout) {
		t.Fatalf("got %v, want ErrFileReadTimeout", err)
	}
}
