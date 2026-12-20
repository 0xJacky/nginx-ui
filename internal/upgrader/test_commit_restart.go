package upgrader

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"code.pfad.fr/risefront"
	"github.com/minio/selfupdate"
)

func (u *Upgrader) TestCommitAndRestart() error {
	// Get the directory of the current executable
	exDir := filepath.Dir(u.ExPath)
	testBinaryPath := filepath.Join(exDir, "nginx-ui.test")

	// Create temporary old file path
	oldExe := ""
	if runtime.GOOS == "windows" {
		oldExe = filepath.Join(exDir, ".nginx-ui.old."+strconv.FormatInt(time.Now().Unix(), 10))
	}

	// Setup update options
	opts := selfupdate.Options{
		OldSavePath: oldExe,
	}

	// Check permissions
	if err := opts.CheckPermissions(); err != nil {
		return err
	}

	// Copy current executable to test file
	srcFile, err := os.Open(u.ExPath)
	if err != nil {
		return fmt.Errorf("failed to open source executable: %w", err)
	}
	defer srcFile.Close()

	// Create destination file
	destFile, err := os.Create(testBinaryPath)
	if err != nil {
		return fmt.Errorf("failed to create test executable: %w", err)
	}
	defer destFile.Close()

	// Copy file content
	_, err = io.Copy(destFile, srcFile)
	if err != nil {
		return fmt.Errorf("failed to copy executable content: %w", err)
	}

	// Set executable permissions
	if err = destFile.Chmod(0755); err != nil {
		return fmt.Errorf("failed to set executable permission: %w", err)
	}

	// Reopen file for selfupdate
	srcFile.Close()
	srcFile, err = os.Open(testBinaryPath)
	if err != nil {
		return fmt.Errorf("failed to open test executable for update: %w", err)
	}
	defer srcFile.Close()

	// Prepare and check binary
	if err = selfupdate.PrepareAndCheckBinary(srcFile, opts); err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			return pathErr.Err
		}
		return err
	}

	// Commit binary update
	if err = selfupdate.CommitBinary(opts); err != nil {
		if rerr := selfupdate.RollbackError(err); rerr != nil {
			return rerr
		}
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			return pathErr.Err
		}
		return err
	}

	_ = os.Remove(testBinaryPath)

	// Wait for file to be written
	time.Sleep(1 * time.Second)

	// Gracefully restart
	risefront.Restart()
	return nil
}
