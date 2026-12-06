package menv

import (
	"sort"
	"strings"

	"github.com/yankeguo/minit/internal/mtmpl"
)

const (
	EnvPrefixEnv = "MINIT_ENV_"
)

// Construct create the env map with current system environ, extra and rendering MINIT_ENV_ prefixed keys
func Construct(sys map[string]string, extra map[string]string) (envs map[string]string, err error) {
	envs = make(map[string]string)

	// system env
	for key, val := range sys {
		envs[key] = val
	}

	// merge extra env
	Merge(envs, extra)

	// collect MINIT_ENV_XXX keys in deterministic order before mutating envs
	var tmplKeys []string
	for key := range envs {
		if strings.HasPrefix(key, EnvPrefixEnv) {
			tmplKeys = append(tmplKeys, key)
		}
	}
	sort.Strings(tmplKeys)

	// render MINIT_ENV_XXX
	for _, key := range tmplKeys {
		effectiveKey := strings.TrimPrefix(key, EnvPrefixEnv)
		if effectiveKey == "" {
			delete(envs, key)
			continue
		}
		var buf []byte
		if buf, err = mtmpl.Execute(envs[key], map[string]any{"Env": envs}); err != nil {
			return
		}
		// set the rendered value
		envs[effectiveKey] = string(buf)
		// remove the original key
		delete(envs, key)
	}

	return
}
