package msetups

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	"mime"

	"github.com/yankeguo/minit/internal/mlog"
	"golang.org/x/net/webdav"
	"html/template"
	"net/url"
)

func init() {
	Register(50, setupWebDAV)
}

var dirTemplate = template.Must(template.New("dir").Parse(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="utf-8">
    <title>Index of {{.Path}}</title>
    <style>
        body { font-family: sans-serif; margin: 2em; }
        table { border-collapse: collapse; width: 100%; }
        th, td { text-align: left; padding: 6px 12px; }
        th { border-bottom: 1px solid #ccc; }
        tr:hover { background: #eee; }
        a { text-decoration: none; }
    </style>
</head>
<body>
    <h1>Index of {{.Path}}</h1>
    <table>
        <tr><th>Name</th><th>Size</th><th>Modified</th></tr>
        {{if .Parent}}
        <tr><td><a href="../">../</a></td><td></td><td></td></tr>
        {{end}}
        {{range .Entries}}
        <tr>
	    <td>
                <a href="{{.URL}}">
                    {{if .IsDir}}📁{{else}}📄{{end}}
                    {{.Name}}
                </a>
            </td>
            <td>{{if not .IsDir}}{{.Size}}{{end}}</td>
            <td>{{.Modified}}</td>
        </tr>
        {{end}}
    </table>
</body>
</html>
`))

func serveDirIndex(rw http.ResponseWriter, req *http.Request, h *webdav.Handler) bool {
	if req.Method != http.MethodGet {
		return false
	}

	f, err := h.FileSystem.OpenFile(
		req.Context(),
		req.URL.Path,
		os.O_RDONLY,
		0,
	)
	if err != nil {
		return false
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || !fi.IsDir() {
		return false
	}

	// Canonicalize URL
	if !strings.HasSuffix(req.URL.Path, "/") {
		u := *req.URL
		u.Path += "/"
		http.Redirect(rw, req, u.String(), http.StatusMovedPermanently)
		return true
	}

	entries, err := f.Readdir(-1)
	if err != nil {
		http.Error(rw, "Cannot read directory", http.StatusInternalServerError)
		return true
	}

	type Entry struct {
		Name     string
		URL      string
		IsDir    bool
		Size     int64
		Modified string
	}

	data := struct {
		Path    string
		Parent  bool
		Entries []Entry
	}{
		Path:   req.URL.Path,
		Parent: strings.Trim(req.URL.Path, "/") != "",
	}

	for _, entry := range entries {
		href := (&url.URL{Path: entry.Name()}).EscapedPath()

		if entry.IsDir() {
			href += "/"
		}

		data.Entries = append(data.Entries, Entry{
			Name:     entry.Name(),
			URL:      href,
			IsDir:    entry.IsDir(),
			Size:     entry.Size(),
			Modified: entry.ModTime().Format("2006-01-02 15:04:05"),
		})
	}

	rw.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := dirTemplate.Execute(rw, data); err != nil {
		return true
	}

	return true
}

func setupWebDAV(logger mlog.ProcLogger) (err error) {
	envRoot := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_ROOT"))
	if envRoot == "" {
		return
	}
	if err = os.MkdirAll(envRoot, 0755); err != nil {
		err = fmt.Errorf("failed initializing WebDAV root %s: %s", envRoot, err.Error())
		return
	}
	envPort := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_PORT"))
	if envPort == "" {
		envPort = "7486"
	}
	logger.Printf("WebDAV started: root=%s, port=%s", envRoot, envPort)
	h := &webdav.Handler{
		FileSystem: webdav.Dir(envRoot),
		LockSystem: webdav.NewMemLS(),
		Logger: func(req *http.Request, err error) {
			if err != nil {
				logger.Printf("WebDAV: %s %s: %s", req.Method, req.URL.Path, err.Error())
			} else {
				logger.Printf("WebDAV: %s %s", req.Method, req.URL.Path)
			}
		},
	}
	envUsername := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_USERNAME"))
	envPassword := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_PASSWORD"))
	if (envUsername == "") != (envPassword == "") {
		return errors.New("both MINIT_WEBDAV_USERNAME and MINIT_WEBDAV_PASSWORD must be set together")
	}
	s := &http.Server{
		Addr: ":" + envPort,
		Handler: http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			if envUsername != "" {
				username, password, ok := req.BasicAuth()
				userMatch := subtle.ConstantTimeCompare([]byte(username), []byte(envUsername)) == 1
				passMatch := subtle.ConstantTimeCompare([]byte(password), []byte(envPassword)) == 1
				if !ok || !userMatch || !passMatch {
					rw.Header().Add("WWW-Authenticate", `Basic realm=Minit WebDAV`)
					rw.WriteHeader(http.StatusUnauthorized)
					return
				}
			}
			if serveDirIndex(rw, req, h) {
				return
			}
			if req.Method == http.MethodGet {
				f, err := h.FileSystem.OpenFile(
					req.Context(),
					req.URL.Path,
					os.O_RDONLY,
					0,
				)

				if err == nil {
					fi, statErr := f.Stat()
					f.Close()

					if statErr == nil && !fi.IsDir() {
						rw.Header().Set(
							"Content-Disposition",
							mime.FormatMediaType("attachment", map[string]string{
								"filename": fi.Name(),
							}),
						)
					}
				}
			}
			h.ServeHTTP(rw, req)
		}),
	}

	// Start WebDAV server in background goroutine with error handling
	go func() {
		// Only retry on unexpected errors, not on graceful shutdown
		for {
			err := s.ListenAndServe()
			if err != nil && err != http.ErrServerClosed {
				logger.Printf("WebDAV server error: %s", err.Error())
				// Wait before retrying to avoid tight loop on persistent errors
				time.Sleep(time.Second * 10)
			} else {
				// Server closed gracefully or shutting down
				if err == http.ErrServerClosed {
					logger.Printf("WebDAV server shut down")
				}
				return
			}
		}
	}()
	return
}
