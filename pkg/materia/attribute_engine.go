package materia

import (
	"context"
	"errors"
	"fmt"

	"primamateria.systems/materia/pkg/attributes"
)

type AttributesEngine interface {
	Lookup(context.Context, attributes.AttributesFilter) (map[string]any, error)
	ID() string
}

type AttributesEngineReloadFunc func() error

func noReload() error {
	return nil
}

type vaultTuple struct {
	vault  AttributesEngine
	reload AttributesEngineReloadFunc
}

type MultiVaultEngine struct {
	vaults []vaultTuple
}

func NewMultiVaultEngine(vaults ...AttributesEngine) (*MultiVaultEngine, error) {
	if len(vaults) < 1 {
		return nil, errors.New("need vaults for multivault engine")
	}
	res := make([]vaultTuple, len(vaults))
	for i, v := range vaults {
		res[i] = vaultTuple{v, noReload}
	}
	return &MultiVaultEngine{
		vaults: res,
	}, nil
}

func (m *MultiVaultEngine) AddVault(vault AttributesEngine, reloadFunc AttributesEngineReloadFunc) error {
	if vault == nil {
		return errors.New("need vault")
	}
	m.vaults = append(m.vaults, vaultTuple{
		vault,
		reloadFunc,
	})
	return nil
}

func (m *MultiVaultEngine) Lookup(ctx context.Context, filter attributes.AttributesFilter) (map[string]any, error) {
	results := make(map[string]any)
	// TODO there's definitely a better way of doing this and we'll burn that bridge when we get to it
	for _, v := range m.vaults {
		vaultResult, err := v.vault.Lookup(ctx, filter)
		if err != nil {
			return nil, err
		}
		results = attributes.MergeAttributes(results, vaultResult)
	}
	return results, nil
}

func (m *MultiVaultEngine) Reload(ctx context.Context) error {
	var finalErr error
	for _, v := range m.vaults {
		if err := v.reload(); err != nil {
			finalErr = errors.Join(fmt.Errorf("%v reload error: %w", v.vault.ID(), err))
		}
	}
	return finalErr
}

func (m MultiVaultEngine) ID() string {
	return "mva"
}
