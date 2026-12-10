package hostman

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"charm.land/log/v2"
	"go.podman.io/podman/v6/pkg/systemd/parser"
	"primamateria.systems/materia/pkg/components"
	"primamateria.systems/materia/pkg/containers"
	"primamateria.systems/materia/pkg/containers/native"
	"primamateria.systems/materia/pkg/repository"
	"primamateria.systems/materia/pkg/services"
)

type HostmanConfig struct {
	Hostname      string
	ContainersCfg containers.ContainersConfig
	ServicesCfg   services.ServicesConfig

	DataDir     string
	QuadletDir  string
	ScriptsDir  string
	ServicesDir string
}

type HostManager struct {
	containers.ContainerManager
	*services.ServiceManager
	*repository.HostComponentRepository
	Scripts Repository
	Units   Repository
}

func NewHostManager(ctx context.Context, c *HostmanConfig) (*HostManager, error) {
	hostRepo, err := repository.NewHostComponentRepository(c.QuadletDir, filepath.Join(c.DataDir, "components"))
	if err != nil {
		return nil, fmt.Errorf("failed to create host component repo: %w", err)
	}
	if err := hostRepo.Validate(); err != nil {
		return nil, fmt.Errorf("invalid host repository: %w", err)
	}
	sm, err := services.NewServices(ctx, c.ServicesCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create systemd manager: %w", err)
	}
	cm, err := native.NewNativeManager(ctx, c.ContainersCfg)
	if err != nil {
		sm.Close()
		return nil, fmt.Errorf("failed to create podman manager: %w", err)
	}
	scriptRepo, err := repository.NewManagedDir(c.ScriptsDir, 0o755)
	if err != nil {
		sm.Close()
		cm.Close()
		return nil, fmt.Errorf("failed to create script repo: %w", err)
	}
	serviceRepo, err := repository.NewManagedDir(c.ServicesDir, 0o644)
	if err != nil {
		sm.Close()
		cm.Close()
		return nil, fmt.Errorf("failed to create service repo: %w", err)
	}

	return &HostManager{
		cm,
		sm,
		hostRepo,
		scriptRepo,
		serviceRepo,
	}, nil
}

func (h *HostManager) ValidateComponents() ([]string, error) {
	var invalidComps []string
	dcomps, err := h.ListComponentNames()
	if err != nil {
		return invalidComps, fmt.Errorf("can't get components from prefix: %w", err)
	}
	for _, name := range dcomps {
		_, err = h.GetComponent(name)
		if err != nil {
			log.Warn("component unable to be loaded", "component", name)
			invalidComps = append(invalidComps, name)
		}
	}

	return invalidComps, nil
}

func (h *HostManager) ListInstalledComponents() ([]string, error) {
	installedComponents, err := h.ListComponentNames()
	if err != nil {
		return nil, fmt.Errorf("unable to list installed components: %w", err)
	}
	return installedComponents, nil
}

func (h *HostManager) InstallScript(ctx context.Context, path string, data []byte) error {
	return h.Scripts.Install(ctx, path, data)
}

func (h *HostManager) InstallUnit(ctx context.Context, path string, data []byte) error {
	return h.Units.Install(ctx, path, data)
}

func (h *HostManager) InstallCombinedUnit(ctx context.Context, res components.Resource, data []byte) error {
	if res.Kind != components.ResourceTypeUnit {
		return errors.New("not a systemd unit")
	}

	dropInName := fmt.Sprintf("%v.d/", res.Path)
	err := h.Units.Install(ctx, dropInName, []byte{})
	if err != nil {
		return fmt.Errorf("unable to create %v drop-in dir: %w", res.Path, err)
	}

	unitfile := parser.NewUnitFile()
	unitfile.Add("X-Materia", "Component", res.Parent)
	buf := bytes.NewBuffer([]byte{})
	err = unitfile.Write(buf)
	if err != nil {
		return err
	}

	err = h.Units.Install(ctx, filepath.Join(dropInName, components.ProvenanceDropin), buf.Bytes())
	if err != nil {
		return fmt.Errorf("unable to create %v drop-in dir: %w", res.Path, err)
	}

	err = h.Units.Install(ctx, res.Path, data)
	if err != nil {
		return fmt.Errorf("unable to install unit: %w", err)
	}

	return nil
}

func (h *HostManager) RemoveScript(ctx context.Context, path string) error {
	return h.Scripts.Remove(ctx, path)
}

func (h *HostManager) RemoveUnit(ctx context.Context, path string) error {
	return h.Units.Remove(ctx, path)
}

func (h *HostManager) RemoveCombinedUnit(ctx context.Context, res components.Resource) error {
	if res.Kind != components.ResourceTypeUnit {
		return errors.New("not a systemd unit")
	}

	err := h.Units.Remove(ctx, res.Path)
	if err != nil {
		return fmt.Errorf("unable to remove unit: %w", err)
	}

	dropInName := fmt.Sprintf("%v.d/", res.Path)
	accountedFor, err := h.Units.Exists(ctx, dropInName)
	if err != nil {
		return err
	}
	if accountedFor {
		err = h.Units.Remove(ctx, filepath.Join(dropInName, components.ProvenanceDropin))
		if err != nil {
			return fmt.Errorf("unable to remove %v drop-in dir: %w", res.Path, err)
		}
		leftovers, err := h.Units.List(ctx, dropInName, "")
		if err != nil {
			return err
		}
		if len(leftovers) == 0 {
			err = h.Units.Remove(ctx, dropInName)
			if err != nil {
				return fmt.Errorf("unable to remove supposedly empty %v drop-in dir: %w", dropInName, err)
			}
		}
	}
	return nil
}

func (h *HostManager) Close() error {
	h.ServiceManager.Close()
	h.ContainerManager.Close()
	return nil
}
