package facts

import (
	"context"
	"slices"
)

type CollectorRegistry struct {
	cs []Collector
}

func NewCollectorRegistry() *CollectorRegistry {
	return &CollectorRegistry{
		cs: []Collector{},
	}
}

func (r *CollectorRegistry) Add(c Collector) {
	pos := slices.IndexFunc(r.cs, func(cur Collector) bool {
		return c.Namespace() == cur.Namespace()
	})
	if pos == -1 {
		r.cs = append(r.cs, c)
		return
	}
	r.cs[pos] = c
}

func (r *CollectorRegistry) List() []Collector {
	return r.cs
}

func (r *CollectorRegistry) Collect(ctx context.Context) (*Facts, error) {
	return Collect(ctx, r.cs...)
}
