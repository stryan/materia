package materia

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"primamateria.systems/materia/pkg/manifests"
	"primamateria.systems/materia/pkg/source/local"
	"primamateria.systems/materia/pkg/sourceman"
)

// On the first run nothing has been synced yet, so the subpath doesn't exist until
// SetupDirectories creates it.
func TestSetupDirectories_FirstRun(t *testing.T) {
	for _, tc := range []struct{ name, subpath string }{
		{"no subpath", ""},
		{"subpath", "materia"},
		{"nested subpath", "deploy/materia"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(remote, tc.subpath), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(remote, tc.subpath, manifests.MateriaManifestFile), nil, 0o644))

			data := filepath.Join(t.TempDir(), "materia")
			c := &MateriaConfig{
				MateriaDir:    data,
				OutputDir:     filepath.Join(data, "output"),
				SourceDir:     filepath.Join(data, "source"),
				RemoteDir:     filepath.Join(data, "remote"),
				SourceSubpath: tc.subpath,
			}
			require.NoError(t, SetupDirectories(c))

			sourceDir := filepath.Join(c.SourceDir, c.SourceSubpath)
			sm, err := sourceman.NewSourceManager(&sourceman.SourceManConfig{
				SourceDir: sourceDir,
				RemoteDir: c.RemoteDir,
			})
			require.NoError(t, err)

			src, err := local.NewLocalFileSource(&local.Config{SourcePath: remote, Destination: c.SourceDir})
			require.NoError(t, err)
			require.NoError(t, sm.AddSource(src, nil, nil, true))
			require.NoError(t, sm.Sync(t.Context(), nil))
			require.FileExists(t, filepath.Join(sourceDir, manifests.MateriaManifestFile))
		})
	}
}
