package mrunners

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/yankeguo/minit/internal/menv"
	"github.com/yankeguo/minit/internal/mtmpl"
	"github.com/yankeguo/minit/internal/munit"
	"github.com/yankeguo/rg"
)

func init() {
	Register(munit.KindRender, func(opts RunnerOptions) (runner Runner, err error) {
		defer rg.Guard(&err)
		rg.Must0(opts.Unit.RequireFiles())

		runner.Action = &actionRender{RunnerOptions: opts}
		return
	})
}

type actionRender struct {
	RunnerOptions
}

func (r *actionRender) doFile(_ context.Context, src string, dst string, env map[string]string) (err error) {
	var buf []byte
	if buf, err = os.ReadFile(src); err != nil {
		err = fmt.Errorf("failed reading %s: %s", src, err.Error())
		return
	}

	var content []byte
	if content, err = mtmpl.Execute(string(buf), map[string]any{
		"Env": env,
	}); err != nil {
		err = fmt.Errorf("failed rendering %s: %s", src, err.Error())
		return
	}

	if !r.Unit.Raw {
		content = sanitizeLines(content)
	}

	var dstPerm os.FileMode = 0644

	if src != dst {
		var srcFileInfo os.FileInfo
		if srcFileInfo, err = os.Stat(src); err != nil {
			err = fmt.Errorf("failed stating %s: %s", src, err.Error())
			return
		}
		dstPerm = srcFileInfo.Mode().Perm()

		srcDir := filepath.Dir(src)

		var srcDirInfo os.FileInfo
		if srcDirInfo, err = os.Stat(srcDir); err != nil {
			err = fmt.Errorf("failed stating %s: %s", srcDir, err.Error())
			return
		}

		if err = os.MkdirAll(filepath.Dir(dst), srcDirInfo.Mode().Perm()); err != nil {
			err = fmt.Errorf("failed mkdir %s: %s", filepath.Dir(dst), err.Error())
			return
		}
	}

	if err = os.WriteFile(dst, content, dstPerm); err != nil {
		err = fmt.Errorf("failed writing %s: %s", dst, err.Error())
		return
	}
	return
}

type renderTask struct {
	src string
	dst string
}

type renderTaskList struct {
	seen  map[renderTask]struct{}
	items []renderTask
}

func newRenderTaskList() *renderTaskList {
	return &renderTaskList{
		seen: map[renderTask]struct{}{},
	}
}

func (l *renderTaskList) add(src, dst string) {
	t := renderTask{src: src, dst: dst}
	if _, ok := l.seen[t]; ok {
		return
	}
	l.seen[t] = struct{}{}
	l.items = append(l.items, t)
}

func (r *actionRender) addTask3(tasks *renderTaskList, dirSrc, match, dirDst string) error {
	if dirSrc == "" || match == "" || dirDst == "" {
		return fmt.Errorf("invalid file pattern: %s:%s:%s", dirSrc, match, dirDst)
	}

	names, err := filepath.Glob(filepath.Join(dirSrc, match))
	if err != nil {
		return err
	}

	for _, name := range names {
		info, statErr := os.Stat(name)
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			continue
		}
		relPath, relErr := filepath.Rel(dirSrc, name)
		if relErr != nil {
			return relErr
		}
		tasks.add(name, filepath.Join(dirDst, relPath))
	}
	return nil
}

func (r *actionRender) addTask2(tasks *renderTaskList, fileSrc, fileDst string) error {
	if fileSrc == "" || fileDst == "" {
		return fmt.Errorf("invalid file pattern: %s:%s", fileSrc, fileDst)
	}

	infoSrc, err := os.Stat(fileSrc)
	if err != nil {
		return err
	}

	infoDst, err := os.Stat(fileDst)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		infoDst = nil
	}

	if infoSrc.IsDir() && (infoDst == nil || infoDst.IsDir()) {
		return r.addTask3(tasks, fileSrc, "*", fileDst)
	}
	if !infoSrc.IsDir() && (infoDst == nil || !infoDst.IsDir()) {
		tasks.add(fileSrc, fileDst)
		return nil
	}
	return errors.New("source and destination must be both file or directory")
}

func (r *actionRender) addTask1(tasks *renderTaskList, filePattern string) error {
	names, err := filepath.Glob(filePattern)
	if err != nil {
		return err
	}

	for _, name := range names {
		info, statErr := os.Stat(name)
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			continue
		}
		tasks.add(name, name)
	}
	return nil
}

func (r *actionRender) Do(ctx context.Context) (err error) {
	r.Print("controller started")
	defer r.Print("controller exited")
	defer rg.Guard(&err)

	var env map[string]string

	if env, err = menv.Construct(menv.Environ(), r.Unit.Env); err != nil {
		err = r.PanicOnCritical("failed constructing environments variables", err)
		return
	}

	tasks := newRenderTaskList()

	for _, filePattern := range r.Unit.Files {
		segments := strings.Split(filePattern, ":")

		switch len(segments) {
		case 3:
			err = r.addTask3(
				tasks,
				strings.TrimSpace(segments[0]),
				strings.TrimSpace(segments[1]),
				strings.TrimSpace(segments[2]),
			)
		case 2:
			err = r.addTask2(
				tasks,
				strings.TrimSpace(segments[0]),
				strings.TrimSpace(segments[1]),
			)
		case 1:
			err = r.addTask1(tasks, filePattern)
		default:
			err = errors.New("invalid file pattern: " + filePattern)
		}

		if err != nil {
			err = r.PanicOnCritical("failed parsing file pattern", err)
		}
	}

	for _, task := range tasks.items {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = r.doFile(ctx, task.src, task.dst, env); err != nil {
			err = r.PanicOnCritical("failed rendering", err)
			continue
		}
		r.Print("done rendering: " + task.dst)
	}

	return
}

// sanitizeLines removes empty lines and trailing spaces
func sanitizeLines(s []byte) []byte {
	var out [][]byte
	for _, line := range bytes.Split(s, []byte("\n")) {
		line = bytes.TrimRightFunc(line, unicode.IsSpace)
		if len(line) == 0 {
			continue
		}
		out = append(out, line)
	}
	return bytes.Join(out, []byte("\n"))
}
