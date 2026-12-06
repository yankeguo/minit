package menv

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConstruct(t *testing.T) {
	envs, err := Construct(map[string]string{
		"HOME": "/home/minit",
	}, map[string]string{
		"HOME-":         "NONE",
		"MINIT_ENV_BUF": "{{stringsToUpper \"bbb\"}}",
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"BUF": "BBB",
	}, envs)

	// Deterministic chained rendering (A rendered before B)
	envs, err = Construct(nil, map[string]string{
		"MINIT_ENV_A": "{{stringsToUpper \"hello\"}}",
		"MINIT_ENV_B": "{{.Env.A}}-world",
		"MINIT_ENV_":  "ignored",
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"A": "HELLO",
		"B": "HELLO-world",
	}, envs)
}
