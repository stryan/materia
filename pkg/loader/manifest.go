package loader

import (
	"context"
	"fmt"

	"charm.land/log/v2"
	"primamateria.systems/materia/pkg/components"
	"primamateria.systems/materia/pkg/manifests"
)

type ManifestLoadStage struct {
	manager    components.ComponentReader
	overrides  []*manifests.ComponentManifest
	extensions []*manifests.ComponentManifest
}

func (s *ManifestLoadStage) Process(ctx context.Context, comp *components.Component) error {
	manifestResource, err := comp.Resources.Get(manifests.MateriaManifestFile)
	if err != nil {
		if comp.State == components.StateCorrupt {
			log.Debug("skipping manifest load stage for corrupted component without manifest file", "component", comp.Name)
			return nil
		}
		return err
	}
	manifest, err := manifests.LoadComponentManifestFromContent([]byte(manifestResource.Content))
	if err != nil {
		return fmt.Errorf("can't load component %v manifest: %w", comp.Name, err)
	}
	if len(s.overrides) > 0 {
		for _, override := range s.overrides {
			manifest, err = manifests.OverrideComponentManifests(manifest, override)
			if err != nil {
				return fmt.Errorf("can't load source component %v's overrides: %w", comp.Name, err)
			}
		}
	}
	if len(s.extensions) > 0 {
		for _, extension := range s.extensions {
			manifest, err = manifests.ExtendComponentManifests(manifest, extension)
			if err != nil {
				return fmt.Errorf("can't load source component %v's overrides: %w", comp.Name, err)
			}
		}
	}
	if err := comp.ApplyManifest(manifest); err != nil {
		return fmt.Errorf("can't apply source component %v manifest: %w", comp.Name, err)
	}

	return nil
}

type StateInjectorStage struct {
	state components.ComponentLifecycle
}

func (s *StateInjectorStage) Process(ctx context.Context, comp *components.Component) error {
	if comp.State == components.StateUnknown {
		comp.State = s.state
	}
	return nil
}
