package source

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"primamateria.systems/materia/pkg/config"
)

func Test_NewSourceConfig_TOML(t *testing.T) {
	clearMateriaEnv(t)

	f, err := os.CreateTemp(t.TempDir(), "*.toml")
	assert.Nil(t, err)
	_, err = f.WriteString(`
[source]
kind = "git"
URL = "https://git.example.com/user/materia"
`)
	assert.Nil(t, err)
	err = f.Close()
	assert.Nil(t, err)

	k, err := config.Load(f.Name(), nil)
	assert.Nil(t, err)

	cfg, err := NewSourceConfig(k)
	assert.Nil(t, err)
	assert.Equal(t, "git", cfg.Kind)
	assert.Equal(t, "https://git.example.com/user/materia", cfg.URL)
}

func Test_NewSourceConfig_Env(t *testing.T) {
	clearMateriaEnv(t)

	t.Setenv("MATERIA_SOURCE__KIND", "git")
	t.Setenv("MATERIA_SOURCE__URL", "https://git.example.com/user/materia")

	k, err := config.Load("", nil)
	assert.Nil(t, err)

	cfg, err := NewSourceConfig(k)
	assert.Nil(t, err)
	assert.Equal(t, "git", cfg.Kind)
	assert.Equal(t, "https://git.example.com/user/materia", cfg.URL)
}

func Test_SourceConfig_Validation(t *testing.T) {
	cfg := SourceConfig{}
	assert.Nil(t, cfg.Validate())
	cfg = SourceConfig{
		Kind: "git",
	}
	assert.NotNil(t, cfg.Validate())
	cfg = SourceConfig{
		URL: "https://git.exmaple.com/user/materia",
	}
	assert.NotNil(t, cfg.Validate())
	cfg = SourceConfig{
		Kind: "git",
		URL:  "schema://b\adurl",
	}
	assert.NotNil(t, cfg.Validate())
	cfg = SourceConfig{
		Kind: "git",
		URL:  "https://git.example.com/user/materia",
	}
	assert.Nil(t, cfg.Validate())
	cfg = SourceConfig{
		Kind: "git",
		URL:  "git@git.forge.com:user/materia",
	}
	assert.Nil(t, cfg.Validate())
}

func Test_SourceConfig_Redaction(t *testing.T) {
	cfg := SourceConfig{
		Kind: "git",
		URL:  "https://user:hunter2@git.example.com/user/materia",
	}
	assert.NotContains(t, cfg.String(), "hunter2")

	cfg = SourceConfig{
		Kind: "git",
		URL:  "user:hunter2@git.example.com:user/materia",
	}
	assert.NotContains(t, cfg.String(), "hunter2")
}

func clearMateriaEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "MATERIA_") {
			t.Setenv(name, "")
			err := os.Unsetenv(name)
			require.Nil(t, err)
		}
	}
}
