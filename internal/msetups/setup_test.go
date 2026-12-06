package msetups

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yankeguo/minit/internal/mlog"
)

func TestSetup(t *testing.T) {
	require.Equal(t, 10, setups[0].order)
}

func TestSetupWebDAVPartialAuth(t *testing.T) {
	t.Setenv("MINIT_WEBDAV_ROOT", t.TempDir())
	t.Setenv("MINIT_WEBDAV_USERNAME", "admin")
	t.Setenv("MINIT_WEBDAV_PASSWORD", "")

	logger, err := mlog.NewProcLogger(mlog.ProcLoggerOptions{})
	require.NoError(t, err)
	defer func() { _ = logger.Close() }()

	err = setupWebDAV(logger)
	require.ErrorContains(t, err, "MINIT_WEBDAV_USERNAME")
}
