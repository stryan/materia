package hostman

import (
	"context"
)

type Repository interface {
	Install(ctx context.Context, path string, data []byte) error
	Remove(ctx context.Context, path string) error
	List(ctx context.Context, subpath string, prefix string) ([]string, error)
	Exists(ctx context.Context, path string) (bool, error)
}
