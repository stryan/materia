package commands

import (
	"errors"
	"fmt"

	"github.com/knadh/koanf/v2"
	"primamateria.systems/materia/pkg/materia"
	"primamateria.systems/materia/pkg/source"
	"primamateria.systems/materia/pkg/source/git"
	"primamateria.systems/materia/pkg/source/local"
	"primamateria.systems/materia/pkg/source/oci"
)

func BuildSource(k *koanf.Koanf, mc *materia.MateriaConfig) (source.Source, error) {
	if k == nil || mc == nil {
		return nil, errors.New("missing config to build source")
	}
	var source source.Source
	switch mc.SourceConfig.Kind {
	case "git":
		config, err := git.NewConfig(k, mc.SourceDir, mc.SourceConfig.URL)
		if err != nil {
			return nil, fmt.Errorf("error creating git config: %w", err)
		}
		source, err = git.NewGitSource(config)
		if err != nil {
			return nil, fmt.Errorf("invalid git source: %w", err)
		}
	case "local":
		config, err := local.NewConfig(k, mc.SourceDir, mc.SourceConfig.URL)
		if err != nil {
			return nil, fmt.Errorf("error creating local file config: %w", err)
		}
		source, err = local.NewLocalFileSource(config)
		if err != nil {
			return nil, fmt.Errorf("invalid local file source: %w", err)
		}
	case "oci":
		config, err := oci.NewConfig(k, mc.SourceDir, mc.SourceConfig.URL)
		if err != nil {
			return nil, fmt.Errorf("error creating OCI config: %w", err)
		}
		source, err = oci.NewOCISource(config)
		if err != nil {
			return nil, fmt.Errorf("invalid OCI source: %w", err)
		}
	default:
		return nil, fmt.Errorf("invalid source kind %v for %v", mc.SourceConfig.Kind, mc.SourceConfig.URL)
	}
	return source, nil
}
