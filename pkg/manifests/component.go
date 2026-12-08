package manifests

import (
	"errors"
	"maps"
	"slices"

	"charm.land/log/v2"
	"github.com/BurntSushi/toml"
)

var ComponentManifestFile = "MANIFEST.toml"

type Settings struct {
	NoRestart     *bool   `toml:"NoRestart"`
	NoExpansion   *bool   `toml:"NoExpansion"`
	SetupScript   *string `toml:"SetupScript"`
	CleanupScript *string `toml:"CleanupScript"`
	PreScript     *string `toml:"PreScript"`
	PostScript    *string `toml:"PostScript"`
}

func (s *Settings) Merge(o Settings) {
	if o.NoRestart != nil {
		s.NoRestart = o.NoRestart
	}
	if o.NoExpansion != nil {
		s.NoExpansion = o.NoExpansion
	}
	if o.SetupScript != nil {
		s.SetupScript = o.SetupScript
	}
	if o.CleanupScript != nil {
		s.CleanupScript = o.CleanupScript
	}
	if o.PreScript != nil {
		s.PreScript = o.PreScript
	}
	if o.PostScript != nil {
		s.PostScript = o.PostScript
	}
}

func (s Settings) GetNoRestart() bool {
	if s.NoRestart == nil {
		return false
	}
	return *s.NoRestart
}

func (s Settings) GetNoExpansion() bool {
	if s.NoExpansion == nil {
		return false
	}
	return *s.NoExpansion
}

func (s Settings) GetSetupScript() string {
	if s.SetupScript == nil {
		return ""
	}
	return *s.SetupScript
}

func (s Settings) GetCleanupScript() string {
	if s.CleanupScript == nil {
		return ""
	}
	return *s.CleanupScript
}

func (s Settings) GetPreScript() string {
	if s.PreScript == nil {
		return ""
	}
	return *s.PreScript
}

func (s Settings) GetPostScript() string {
	if s.PostScript == nil {
		return ""
	}
	return *s.PostScript
}

type ComponentManifest struct {
	Defaults map[string]any    `toml:"Defaults"`
	Settings Settings          `toml:"Settings"`
	Snippets []SnippetConfig   `toml:"Snippets"`
	Services []ServiceManifest `toml:"Services"`
	Scripts  []string          `toml:"Scripts"`
	Secrets  []string          `toml:"Secrets"`
}

func convertServicesToManifests(manifest ComponentManifest) ComponentManifest {
	if manifest.Services == nil {
		return manifest
	}
	result := make([]ServiceManifest, 0, len(manifest.Services))
	for _, srvOpt := range manifest.Services {
		if srvOpt.Deprecated() {
			log.Warnf("Static/Stopped are deprecated, use Type = 'unit' and/or State = 'lazy': %v", srvOpt.Service)
		}
		result = append(result, srvOpt.Migrate())
	}
	manifest.Services = result
	return manifest
}

func LoadComponentManifestFromContent(buffer []byte) (*ComponentManifest, error) {
	var c ComponentManifest
	_, err := toml.Decode(string(buffer), &c)
	if err != nil {
		return nil, err
	}
	c = convertServicesToManifests(c)
	return &c, nil
}

func LoadComponentManifestFromFile(path string) (*ComponentManifest, error) {
	var c ComponentManifest
	_, err := toml.DecodeFile(path, &c)
	if err != nil {
		return nil, err
	}
	c = convertServicesToManifests(c)
	return &c, nil
}

func OverrideComponentManifests(original, override *ComponentManifest) (*ComponentManifest, error) {
	if original == nil {
		return nil, errors.New("need non nil original manifest for override")
	}
	if override == nil {
		return nil, errors.New("need non nil override manifest for override")
	}

	result := ComponentManifest{}
	result.Snippets = original.Snippets
	result.Scripts = original.Scripts
	result.Services = original.Services
	result.Secrets = original.Secrets
	result.Settings = original.Settings

	if override.Defaults != nil {
		result.Defaults = maps.Clone(override.Defaults)
	} else {
		result.Defaults = maps.Clone(original.Defaults)
	}
	result.Settings.Merge(override.Settings)
	if override.Snippets != nil {
		result.Snippets = slices.Clone(override.Snippets)
	}
	if override.Services != nil {
		result.Services = slices.Clone(override.Services)
	}
	if override.Scripts != nil {
		result.Scripts = slices.Clone(override.Scripts)
	}
	if override.Secrets != nil {
		result.Secrets = slices.Clone(override.Secrets)
	}
	return &result, nil
}

func cleanupSlice(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return slices.Compact(s)
}

func ExtendComponentManifests(original, extension *ComponentManifest) (*ComponentManifest, error) {
	if original == nil {
		return nil, errors.New("need non nil original manifest for extend")
	}
	if extension == nil {
		return nil, errors.New("need non nil extension manifest for extend")
	}

	result := ComponentManifest{}
	result.Defaults = maps.Clone(original.Defaults)
	if len(extension.Defaults) > 0 {
		if result.Defaults == nil {
			result.Defaults = make(map[string]any)
		}
		maps.Copy(result.Defaults, extension.Defaults)
	}
	result.Settings = original.Settings
	result.Settings.Merge(extension.Settings)
	result.Services = slices.Clone(original.Services)
	for _, s := range extension.Services {
		i := slices.IndexFunc(result.Services, func(sm ServiceManifest) bool {
			return sm.Service == s.Service
		})
		if i == -1 {
			i = len(result.Services)
			result.Services = append(result.Services, s)
		} else {
			result.Services[i].ReloadedBy = append(slices.Clone(result.Services[i].ReloadedBy), s.ReloadedBy...)
			result.Services[i].RestartedBy = append(slices.Clone(result.Services[i].RestartedBy), s.RestartedBy...)
		}
		result.Services[i].ReloadedBy = cleanupSlice(result.Services[i].ReloadedBy)
		result.Services[i].RestartedBy = cleanupSlice(result.Services[i].RestartedBy)
	}
	result.Snippets = slices.Clone(original.Snippets)
	for _, s := range extension.Snippets {
		i := slices.IndexFunc(result.Snippets, func(sm SnippetConfig) bool {
			return sm.Name == s.Name
		})
		if i == -1 {
			result.Snippets = append(result.Snippets, s)
		} else {
			result.Snippets[i] = s
		}
	}
	result.Scripts = cleanupSlice(append(slices.Clone(original.Scripts), extension.Scripts...))
	result.Secrets = cleanupSlice(append(slices.Clone(original.Secrets), extension.Secrets...))

	return &result, nil
}
