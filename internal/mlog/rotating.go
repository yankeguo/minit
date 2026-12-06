package mlog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// rotatingFile implements io.WriteCloser with thread-safe log rotation.
// All access to fd, size, and rotatedID is serialized by lock.
type rotatingFile struct {
	opts RotatingFileOptions

	fd        *os.File
	size      int64
	rotatedID int64
	lock      sync.Mutex
}

// RotatingFileOptions options for creating a RotatingFile
type RotatingFileOptions struct {
	// Dir directory
	Dir string
	// Filename filename prefix
	Filename string
	// MaxFileSize max size of a single file, default to 128mb
	MaxFileSize int64
	// MaxFileCount max count of rotated files
	MaxFileCount int64
}

// NewRotatingFile create a new io.WriteCloser as a rotating log file
func NewRotatingFile(opts RotatingFileOptions) (w io.WriteCloser, err error) {
	if opts.MaxFileSize == 0 {
		opts.MaxFileSize = 128 * 1000 * 1000
	}
	rf := &rotatingFile{opts: opts}
	if err = rf.open(); err != nil {
		return
	}
	w = rf
	return
}

func (rf *rotatingFile) currentPath() string {
	return filepath.Join(rf.opts.Dir, rf.opts.Filename+".log")
}

func (rf *rotatingFile) rotatedPath(id int64) string {
	return filepath.Join(rf.opts.Dir, fmt.Sprintf("%s.%d.log", rf.opts.Filename, id))
}

func (rf *rotatingFile) nextRotatedID() (id int64, err error) {
	if rf.rotatedID == 0 {
		var entries []os.DirEntry
		if entries, err = os.ReadDir(rf.opts.Dir); err != nil {
			return
		}

		prefix := rf.opts.Filename + "."
		var latestID int64
		var latestTime time.Time

		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".log") {
				continue
			}
			eIDStr := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".log")
			eID, parseErr := strconv.ParseInt(eIDStr, 10, 64)
			if parseErr != nil || eID <= 0 {
				continue
			}
			if rf.opts.MaxFileCount <= 0 {
				if eID > latestID {
					latestID = eID
				}
				continue
			}
			if eID > rf.opts.MaxFileCount {
				continue
			}
			info, infoErr := entry.Info()
			if infoErr != nil {
				continue
			}
			modTime := info.ModTime()
			if latestID == 0 || modTime.After(latestTime) || (modTime.Equal(latestTime) && eID > latestID) {
				latestID = eID
				latestTime = modTime
			}
		}

		rf.rotatedID = latestID
	}

	id = rf.rotatedID + 1
	if rf.opts.MaxFileCount > 0 && id > rf.opts.MaxFileCount {
		id = 1
	}
	return
}

func (rf *rotatingFile) open() (err error) {
	var fd *os.File
	if fd, err = os.OpenFile(
		rf.currentPath(),
		os.O_WRONLY|os.O_CREATE|os.O_APPEND,
		0644,
	); err != nil {
		return
	}

	var info os.FileInfo
	if info, err = fd.Stat(); err != nil {
		// Ensure fd is closed on error to prevent leak
		_ = fd.Close()
		return
	}

	// Store reference to existing fd before replacing
	existed := rf.fd

	// Update file descriptor and size atomically
	rf.fd = fd
	rf.size = info.Size()

	// Close previous fd if it exists
	if existed != nil {
		_ = existed.Close()
	}

	return
}

// reallocate rotates the current log file under rf.lock.
func (rf *rotatingFile) reallocate() (err error) {
	if rf.size <= rf.opts.MaxFileSize {
		return
	}

	// Find next rotated id
	var id int64
	if id, err = rf.nextRotatedID(); err != nil {
		return
	}

	// Try remove existing rotated file, in case id looped due to maxCount
	_ = os.Remove(rf.rotatedPath(id))

	// Rename current file to rotated path
	// If this fails, the current fd is still valid
	if err = os.Rename(rf.currentPath(), rf.rotatedPath(id)); err != nil {
		return
	}

	rf.rotatedID = id

	// Open new current file, which will close the existing fd
	// If this fails after rename, we've lost the old file handle but
	// the data is preserved in the rotated file
	if err = rf.open(); err != nil {
		return
	}

	return nil
}

func (rf *rotatingFile) Write(p []byte) (n int, err error) {
	rf.lock.Lock()
	defer rf.lock.Unlock()

	if rf.fd == nil {
		err = fmt.Errorf("rotating file: file descriptor is nil")
		return
	}

	if n, err = rf.fd.Write(p); err != nil {
		return
	}

	rf.size += int64(n)
	if rf.size > rf.opts.MaxFileSize {
		if err = rf.reallocate(); err != nil {
			return
		}
	}

	return
}

func (rf *rotatingFile) Close() (err error) {
	rf.lock.Lock()
	defer rf.lock.Unlock()

	if rf.fd != nil {
		err = rf.fd.Close()
		rf.fd = nil
	}
	return
}
