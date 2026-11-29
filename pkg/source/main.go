package source

import (
	"context"
)

type Source interface {
	Sync(context.Context, SyncOpts) (*SyncReport, error)
	Inspect() SyncInspectReport
	Close(context.Context) error
	String() string
	Clean() error
}

type SyncOpts struct {
	Revision string
	Subpath  string
}

type SyncReport struct {
	OldRevision, NewRevision string
}

func (r SyncReport) CanRollback() bool {
	return r.OldRevision != ""
}

type SyncInspectReport struct {
	SupportsRollback bool
}
