package msetups

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/yankeguo/minit/internal/mlog"
	"golang.org/x/net/webdav"
)

func init() {
	Register(50, setupWebDAV)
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
	envIp := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_IP"))
	envPort := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_PORT"))
	if envPort == "" {
		envPort = "7486"
	}
	logger.Printf("WebDAV started: root=%s, ip=%s, port=%s", envRoot, envIp, envPort)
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
		Addr: envIp + ":" + envPort,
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
