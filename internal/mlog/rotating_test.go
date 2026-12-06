package mlog

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNewRotatingFile(t *testing.T) {
	_ = os.RemoveAll(filepath.Join("testdata", "logs"))
	_ = os.MkdirAll(filepath.Join("testdata", "logs"), 0755)
	_ = os.WriteFile(filepath.Join("testdata", "logs", ".gitignore"), []byte("*.log"), 0644)
	f, err := NewRotatingFile(RotatingFileOptions{
		Dir:         filepath.Join("testdata", "logs"),
		Filename:    "test",
		MaxFileSize: 10,
	})
	require.NoError(t, err)
	_, err = f.Write([]byte("hello, world, hello, world, hello, world"))
	require.NoError(t, err)
	_, err = f.Write([]byte("hello, world, hello, world, hello, world"))
	require.NoError(t, err)
	_, err = f.Write([]byte("hello, world, hello, world, hello, world"))
	require.NoError(t, err)
	err = f.Close()
	require.NoError(t, err)
	f, err = NewRotatingFile(RotatingFileOptions{
		Dir:          filepath.Join("testdata", "logs"),
		Filename:     "test-maxcount",
		MaxFileSize:  10,
		MaxFileCount: 2,
	})
	require.NoError(t, err)
	_, err = f.Write([]byte("hello, world, hello, world, hello, world"))
	require.NoError(t, err)
	_, err = f.Write([]byte("hello, world, hello, world, hello, world"))
	require.NoError(t, err)
	_, err = f.Write([]byte("hello, world, hello, world, hello, world"))
	require.NoError(t, err)
	err = f.Close()
	require.NoError(t, err)
}

func TestRotatingFileWrapAroundAndConcurrency(t *testing.T) {
	dir := t.TempDir()

	f, err := NewRotatingFile(RotatingFileOptions{
		Dir:          dir,
		Filename:     "app",
		MaxFileSize:  5,
		MaxFileCount: 2,
	})
	require.NoError(t, err)

	// 4 rotations: should alternate 1 -> 2 -> 1 -> 2
	for _, msg := range []string{"aaaaaa", "bbbbbb", "cccccc", "dddddd"} {
		_, err = f.Write([]byte(msg))
		require.NoError(t, err)
	}
	require.NoError(t, f.Close())

	b1, err := os.ReadFile(filepath.Join(dir, "app.1.log"))
	require.NoError(t, err)
	b2, err := os.ReadFile(filepath.Join(dir, "app.2.log"))
	require.NoError(t, err)
	require.Equal(t, "cccccc", string(b1))
	require.Equal(t, "dddddd", string(b2))

	// Reopen when 1.log is newer than 2.log: next rotation should pick 2.log
	now := time.Now()
	require.NoError(t, os.Chtimes(filepath.Join(dir, "app.1.log"), now, now.Add(time.Second)))
	require.NoError(t, os.Chtimes(filepath.Join(dir, "app.2.log"), now, now))

	f, err = NewRotatingFile(RotatingFileOptions{
		Dir:          dir,
		Filename:     "app",
		MaxFileSize:  5,
		MaxFileCount: 2,
	})
	require.NoError(t, err)
	_, err = f.Write([]byte("eeeeee"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	b2, err = os.ReadFile(filepath.Join(dir, "app.2.log"))
	require.NoError(t, err)
	require.Equal(t, "eeeeee", string(b2))

	// Concurrent writes under race detector
	f, err = NewRotatingFile(RotatingFileOptions{
		Dir:          dir,
		Filename:     "conc",
		MaxFileSize:  20,
		MaxFileCount: 3,
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _ = f.Write([]byte("0123456789\n"))
			}
		}()
	}
	wg.Wait()
	require.NoError(t, f.Close())
}
