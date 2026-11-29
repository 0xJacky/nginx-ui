package nginx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

var (
	// ErrNotRegularFile refuses a read of a path that is not a regular file,
	// such as a directory, a FIFO or a character device, whose read could
	// block or never end.
	ErrNotRegularFile = errors.New("not a regular file")
	// ErrFileTooLarge refuses a read of a file larger than the caller's
	// limit.
	ErrFileTooLarge = errors.New("file exceeds the read limit")
	// ErrFileReadTimeout fails a read that did not finish in time, as an
	// SFTP server opening a FIFO swapped in after the stat would.
	ErrFileReadTimeout = errors.New("reading the file timed out")
)

// regularFileReadTimeout bounds one ReadRegularFile call. A regular file
// within the limit is read far sooner; it only matters when the open or the
// read blocks anyway.
var regularFileReadTimeout = 30 * time.Second

// statFile is a target file that can report on itself once open, which
// *os.File and *sftp.File both do.
type statFile interface {
	io.Reader
	io.Closer
	Stat() (os.FileInfo, error)
}

// ReadRegularFile reads path from the nginx target filesystem only when it
// is a regular file of at most limit bytes. The path is checked before it is
// opened, so a FIFO or a device is never opened, and checked again on the
// open handle, so one swapped in between is not read either. The read
// itself stops after limit+1 bytes, which catches a file that grew after the
// check, and gives up after regularFileReadTimeout.
func ReadRegularFile(path string, limit int64) ([]byte, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.ReadRegularFile(path, limit)
}

func (localTargetFilesystem) ReadRegularFile(path string, limit int64) ([]byte, error) {
	return readRegularFile(path, limit, os.Stat, func(path string) (statFile, error) {
		// O_NONBLOCK keeps the open of a FIFO swapped in after the stat from
		// waiting for a writer; it changes nothing for a regular file.
		return os.OpenFile(path, os.O_RDONLY|openNonblockFlag, 0)
	})
}

func (fs sftpTargetFilesystem) ReadRegularFile(path string, limit int64) ([]byte, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	return readRegularFile(path, limit, client.Stat, func(path string) (statFile, error) {
		return client.Open(path)
	})
}

func readRegularFile(path string, limit int64, stat func(string) (os.FileInfo, error), open func(string) (statFile, error)) ([]byte, error) {
	limit = max(limit, 0)
	info, err := stat(path)
	if err != nil {
		return nil, err
	}
	if err := checkRegularFile(path, info, limit); err != nil {
		return nil, err
	}

	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := readOpenedRegularFile(path, limit, open)
		done <- result{data: data, err: err}
	}()

	timer := time.NewTimer(regularFileReadTimeout)
	defer timer.Stop()
	select {
	case read := <-done:
		return read.data, read.err
	case <-timer.C:
		return nil, fmt.Errorf("%s: %w", path, ErrFileReadTimeout)
	}
}

func readOpenedRegularFile(path string, limit int64, open func(string) (statFile, error)) ([]byte, error) {
	file, err := open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if err := checkRegularFile(path, info, limit); err != nil {
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: %w", path, ErrFileTooLarge)
	}
	return data, nil
}

func checkRegularFile(path string, info os.FileInfo, limit int64) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: %w", path, ErrNotRegularFile)
	}
	if info.Size() > limit {
		return fmt.Errorf("%s: %w", path, ErrFileTooLarge)
	}
	return nil
}
