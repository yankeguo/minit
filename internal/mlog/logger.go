package mlog

import (
	"fmt"
	"io"
	"os"

	"github.com/yankeguo/minit/internal/merrs"
)

type ProcLoggerOptions struct {
	ConsoleOut    io.Writer
	ConsoleErr    io.Writer
	ConsolePrefix string

	FilePrefix  string
	FileOptions *RotatingFileOptions
}

type ProcLogger interface {
	Print(items ...interface{})
	Printf(layout string, items ...interface{})
	Error(items ...interface{})
	Errorf(layout string, items ...interface{})
	Close() error

	ProcOutput
}

type procLogger struct {
	out Output
	err Output
}

func NewProcLogger(opts ProcLoggerOptions) (pl ProcLogger, err error) {
	if opts.ConsoleOut == nil {
		opts.ConsoleOut = os.Stdout
	}
	if opts.ConsoleErr == nil {
		opts.ConsoleErr = os.Stderr
	}

	if opts.FileOptions == nil {
		pl = &procLogger{
			out: NewWriterOutput(opts.ConsoleOut, []byte(opts.ConsolePrefix), nil),
			err: NewWriterOutput(opts.ConsoleErr, []byte(opts.ConsolePrefix), nil),
		}
		return
	}

	maxFileSize := opts.FileOptions.MaxFileSize
	if maxFileSize == 0 {
		maxFileSize = 128 * 1024 * 1024
	}
	maxFileCount := opts.FileOptions.MaxFileCount
	if maxFileCount == 0 {
		maxFileCount = 5
	}

	var fileOut io.WriteCloser
	if fileOut, err = NewRotatingFile(RotatingFileOptions{
		Dir:          opts.FileOptions.Dir,
		Filename:     opts.FileOptions.Filename + ".out",
		MaxFileSize:  maxFileSize,
		MaxFileCount: maxFileCount,
	}); err != nil {
		return
	}

	var fileErr io.WriteCloser
	if fileErr, err = NewRotatingFile(RotatingFileOptions{
		Dir:          opts.FileOptions.Dir,
		Filename:     opts.FileOptions.Filename + ".err",
		MaxFileSize:  maxFileSize,
		MaxFileCount: maxFileCount,
	}); err != nil {
		_ = fileOut.Close()
		return
	}

	pl = &procLogger{
		out: MultiOutput(
			NewWriterOutput(fileOut, []byte(opts.FilePrefix), nil),
			NewWriterOutput(opts.ConsoleOut, []byte(opts.ConsolePrefix), nil),
		),
		err: MultiOutput(
			NewWriterOutput(fileErr, []byte(opts.FilePrefix), nil),
			NewWriterOutput(opts.ConsoleErr, []byte(opts.ConsolePrefix), nil),
		),
	}
	return
}

func (pl *procLogger) Close() error {
	eg := merrs.NewErrorGroup()
	eg.Add(pl.out.Close())
	eg.Add(pl.err.Close())
	return eg.Unwrap()
}

func (pl *procLogger) Print(items ...interface{}) {
	_, _ = pl.out.Write(append([]byte(fmt.Sprint(items...)), '\n'))
}

func (pl *procLogger) Error(items ...interface{}) {
	_, _ = pl.err.Write(append([]byte(fmt.Sprint(items...)), '\n'))
}

func (pl *procLogger) Printf(pattern string, items ...interface{}) {
	_, _ = pl.out.Write(append([]byte(fmt.Sprintf(pattern, items...)), '\n'))
}

func (pl *procLogger) Errorf(pattern string, items ...interface{}) {
	_, _ = pl.err.Write(append([]byte(fmt.Sprintf(pattern, items...)), '\n'))
}

func (pl *procLogger) Out() Output {
	return pl.out
}

func (pl *procLogger) Err() Output {
	return pl.err
}

const (
	dirNone = "none"
)

func CreateSimpleLogger(dir string, name string, pfx string) (ProcLogger, error) {
	var fo *RotatingFileOptions

	if dir != "" && dir != dirNone {
		if err := os.MkdirAll(dir, 0755); err == nil {
			fo = &RotatingFileOptions{
				Dir:      dir,
				Filename: name,
			}
		}
	}

	return NewProcLogger(ProcLoggerOptions{
		ConsolePrefix: pfx,
		FileOptions:   fo,
	})
}
