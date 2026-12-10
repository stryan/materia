package loader

import (
	"context"
	"fmt"
	"os"

	"primamateria.systems/materia/pkg/components"
)

type ComponentInitStage struct {
	manager components.ComponentReader
}

func (s *ComponentInitStage) Process(ctx context.Context, comp *components.Component) error {
	fmt.Fprintf(os.Stderr, "FBLTHP[117]: resource.go:15: comp.InstanceName=%+v\n", comp.InstanceName())
	newcomp, err := s.manager.GetComponent(comp.InstanceName())
	if err != nil {
		return fmt.Errorf("can't load component: %w", err)
	}
	fmt.Fprintf(os.Stderr, "FBLTHP[118]: resource.go:21: newcomp=%#v\n", newcomp)
	*comp = *newcomp
	return nil
}

type ResourceDiscoveryStage struct {
	manager components.ComponentReader
}

func (s *ResourceDiscoveryStage) Process(ctx context.Context, comp *components.Component) error {
	for _, r := range comp.Resources.List() {
		if r.Kind == components.ResourceTypePodmanSecret {
			r.Content = "<UNFILLED_SECRET>"
			comp.Resources.Set(r)
			continue
		}
		bodyTemplate, err := s.manager.ReadResource(r)
		if err != nil {
			return fmt.Errorf("can't read resource %v/%v: %w", comp.Name, r.Name(), err)
		}
		r.Content = bodyTemplate
		comp.Resources.Set(r)
	}

	return nil
}

type AppCompatibilityStage struct{}

func (s *AppCompatibilityStage) Process(ctx context.Context, comp *components.Component) error {
	appfileData := comp.ToAppfile()
	name := comp.Name
	if comp.IsInstanced() {
		name = fmt.Sprintf("%v_%v", comp.Name, comp.Instance)
	}
	appFile := components.Resource{
		Path:    fmt.Sprintf(".%v.app", name),
		Parent:  comp.Name,
		Kind:    components.ResourceTypeAppFile,
		Content: string(appfileData),
	}
	return comp.Resources.Add(appFile)
}

type ComponentInstanceStage struct{}

func (s *ComponentInstanceStage) Process(ctx context.Context, comp *components.Component) error {
	if comp.Instance == "" {
		return nil
	}
	for _, r := range comp.Resources.List() {
		comp.Resources.Delete(r.Path)
		if r.Kind == components.ResourceTypePodmanSecret {
			r.Path = comp.Instantiate(r.Path)
			comp.Resources.Set(r)
			continue
		}
		r = comp.InstantiateResource(r)
		comp.Resources.Set(r)
	}

	return nil
}
