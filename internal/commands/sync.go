package commands

import (
	"context"

	"github.com/knadh/koanf/v2"
	"primamateria.systems/materia/pkg/materia"
	"primamateria.systems/materia/pkg/source"
)

// shared between cli and server
func RunSync(ctx context.Context, m *materia.Materia, opts *source.SyncOpts) error {
	err := m.Sync(ctx, nil, m.Config.NoSync)
	if err != nil {
		return err
	}
	return nil
}

func SyncCmd(ctx context.Context, k *koanf.Koanf) error {
	m, err := SetupFromCli(ctx, k)
	if err != nil {
		return err
	}
	return RunSync(ctx, m, nil)
}
