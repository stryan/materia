package executor

import (
	"context"

	"github.com/sergi/go-diff/diffmatchpatch"
	"primamateria.systems/materia/pkg/actions"
)

func installOrUpdateUnit(ctx context.Context, e *Executor, v actions.Action) error {
	diffs, err := v.GetContentAsDiffs()
	if err != nil {
		return err
	}
	resourceData := diffmatchpatch.New().DiffText2(diffs)
	if err := e.host.InstallResource(v.Target, []byte(resourceData)); err != nil {
		return err
	}
	if e.Provenance {
		if err := e.host.InstallCombinedUnit(ctx, v.Target, []byte(resourceData)); err != nil {
			return err
		}
	} else {
		if err := e.host.InstallUnit(ctx, v.Target.Path, []byte(resourceData)); err != nil {
			return err
		}
	}
	return nil
}

func removeUnit(ctx context.Context, e *Executor, v actions.Action) error {
	if err := e.host.RemoveResource(v.Target); err != nil {
		return err
	}
	if err := e.host.RemoveCombinedUnit(ctx, v.Target); err != nil {
		return err
	}

	return nil
}
