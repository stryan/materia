package planner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/log/v2"
	"github.com/sergi/go-diff/diffmatchpatch"
	"go.podman.io/podman/v6/pkg/systemd/parser"
	"primamateria.systems/materia/pkg/actions"
	"primamateria.systems/materia/pkg/components"
	"primamateria.systems/materia/pkg/containers"
	"primamateria.systems/materia/pkg/manifests"
	"primamateria.systems/materia/pkg/plan"
	"primamateria.systems/materia/pkg/services"
)

var DefaultServiceActionTimeout = 60

type HostStateManager interface {
	ListVolumes(context.Context) ([]*containers.Volume, error)
	GetNetwork(context.Context, string) (*containers.Network, error)
	ListImages(context.Context) ([]*containers.Image, error)
	ListNetworks(context.Context) ([]*containers.Network, error)
	GetVolume(context.Context, string) (*containers.Volume, error)
	GetService(context.Context, string) (*services.Service, error)
}

type Planner struct {
	PlannerConfig
	Host HostStateManager
}

func NewPlanner(conf PlannerConfig, host HostStateManager) *Planner {
	return &Planner{conf, host}
}

func (p *Planner) Plan(ctx context.Context, installedComponents, assignedComponents []*components.Component) (*plan.Plan, error) {
	actionPlan := plan.NewPlan()
	componentGraph, err := BuildComponentGraph(ctx, installedComponents, assignedComponents)
	if err != nil {
		return nil, err
	}

	for _, currentTree := range componentGraph.List() {
		if currentTree.Host == nil {
			log.Debugf("planning fresh component %v", currentTree.Name)
			currentTree.Source.State = components.StateFresh
			actions, err := p.PlanFreshComponent(ctx, currentTree)
			if err != nil {
				return nil, err
			}
			err = actionPlan.Append(actions)
			if err != nil {
				return nil, fmt.Errorf("error calculating fresh component %v differences: %w", currentTree.Name, err)
			}
		} else if currentTree.Source == nil {
			log.Debugf("planning removed component %v", currentTree.Name)
			currentTree.Host.State = components.StateNeedRemoval
			actions, err := p.PlanRemovedComponent(ctx, currentTree)
			if err != nil {
				return nil, err
			}
			err = actionPlan.Append(actions)
			if err != nil {
				return nil, fmt.Errorf("error calculating removed component %v differences: %w", currentTree.Name, err)
			}
		} else {
			log.Debugf("planning updated component %v", currentTree.Name)
			if currentTree.Host.State != components.StateCorrupt {
				currentTree.Host.State = components.StateMayNeedUpdate
			}
			currentTree.Source.State = components.StateFresh
			actions, err := p.PlanUpdatedComponent(ctx, currentTree)
			if err != nil {
				return nil, err
			}
			err = actionPlan.Append(actions)
			if err != nil {
				return nil, fmt.Errorf("error calculating updated component %v differences: %w", currentTree.Name, err)
			}
		}
	}
	log.Debug("generated plan")
	return actionPlan, nil
}

func (p *Planner) PlanFreshComponent(ctx context.Context, currentTree *ComponentTree) ([]actions.Action, error) {
	resourceActions, err := generateFreshComponentResources(currentTree.Source)
	if err != nil {
		return nil, fmt.Errorf("can't generate fresh resources for %v: %w", currentTree.Name, err)
	}
	ensureActions, err := generateQuadletEnsurements(ctx, p.Host, currentTree.Source, currentTree.Source)
	if err != nil {
		return nil, fmt.Errorf("can't ensure resources: %w", err)
	}
	resourceActions = append(resourceActions, ensureActions...)
	if len(resourceActions) > 0 {
		resourceActions = append(resourceActions, actions.Action{
			Todo:   actions.ActionReload,
			Parent: components.RootComponent,
			Target: components.Resource{Kind: components.ResourceTypeHost},
		})
	}
	if p.OnlyResources {
		return resourceActions, nil
	}
	serviceActions, err := GenerateServiceActions(ctx, p.Host, currentTree.Source, nil)
	if err != nil {
		return nil, fmt.Errorf("can't plan fresh services for %v: %w", currentTree.Name, err)
	}
	if currentTree.Source.Config.GetSetupScript() != "" {
		c := currentTree.Source
		setupResource, err := c.Resources.Get(c.Config.GetSetupScript())
		if err != nil {
			return nil, fmt.Errorf("setup resource %v not found: %w", c.Config.GetSetupScript(), err)
		}
		serviceActions = append(serviceActions, actions.Action{
			Todo:     actions.ActionSetup,
			Parent:   c.InstanceName(),
			Target:   setupResource,
			Priority: 5,
		})
	}
	currentTree.FinalState = components.StateFresh
	return append(resourceActions, serviceActions...), nil
}

func (p *Planner) PlanRemovedComponent(ctx context.Context, currentTree *ComponentTree) ([]actions.Action, error) {
	resourceActions, err := generateRemovedComponentResources(ctx, p.Host, p.PlannerConfig, currentTree.Host)
	if err != nil {
		return nil, fmt.Errorf("can't generate removed resources for %v: %w", currentTree.Name, err)
	}
	resourceActions = append(resourceActions, actions.Action{
		Todo:   actions.ActionReload,
		Parent: components.RootComponent,
		Target: components.Resource{Kind: components.ResourceTypeHost},
	})

	if p.OnlyResources {
		return resourceActions, nil
	}
	serviceActions, err := GenerateServiceActions(ctx, p.Host, nil, currentTree.Host)
	if err != nil {
		return nil, fmt.Errorf("can't plan removed services for %v: %w", currentTree.Name, err)
	}
	if currentTree.Host.Config.GetCleanupScript() != "" {
		c := currentTree.Host
		setupResource, err := c.Resources.Get(c.Config.GetCleanupScript())
		if err != nil {
			return nil, fmt.Errorf("cleanup resource %v not found: %w", c.Config.GetCleanupScript(), err)
		}
		serviceActions = append(serviceActions, actions.Action{
			Todo:     actions.ActionCleanup,
			Parent:   c.InstanceName(),
			Target:   setupResource,
			Priority: 2,
		})
	}
	currentTree.FinalState = components.StateNeedRemoval
	return append(resourceActions, serviceActions...), nil
}

func (p *Planner) PlanUpdatedComponent(ctx context.Context, currentTree *ComponentTree) ([]actions.Action, error) {
	var steps []actions.Action

	resourceActions, err := generateUpdatedComponentResources(ctx, p.Host, p.PlannerConfig, currentTree.Host, currentTree.Source)
	if err != nil {
		return nil, fmt.Errorf("can't generate resources for %v: %w", currentTree.Name, err)
	}
	if len(resourceActions) > 0 && currentTree.Source.Config.GetPreScript() != "" && !p.OnlyResources {
		c := currentTree.Source
		preResource, err := c.Resources.Get(c.Config.GetPreScript())
		if err != nil {
			return nil, fmt.Errorf("pre-update resource %v not found: %w", c.Config.GetPreScript(), err)
		}
		cmdName := fmt.Sprintf("%v-materia-pre-update.service", c.Name)
		steps = append(steps, actions.Action{
			Todo:     actions.ActionExecute,
			Parent:   c.InstanceName(),
			Target:   preResource,
			Priority: 1,
			Metadata: &actions.ActionMetadata{
				OneshotName: &cmdName,
			},
		})
	}
	ensureActions, err := generateQuadletEnsurements(ctx, p.Host, currentTree.Host, currentTree.Source)
	if err != nil {
		return nil, fmt.Errorf("can't ensure resources: %w", err)
	}
	resourceActions = append(resourceActions, ensureActions...)
	steps = append(steps, resourceActions...)
	if len(resourceActions) > 0 {
		steps = append(steps, actions.Action{
			Todo:   actions.ActionReload,
			Parent: components.RootComponent,
			Target: components.Resource{Kind: components.ResourceTypeHost},
		})
	}
	if p.OnlyResources {
		return steps, nil
	}
	var serviceActions []actions.Action
	if len(resourceActions) > 0 {
		currentTree.Host.State = components.StateNeedUpdate
		if currentTree.Source.Config.GetPostScript() != "" {
			c := currentTree.Source
			postResource, err := c.Resources.Get(c.Config.GetPostScript())
			if err != nil {
				return nil, fmt.Errorf("post-update resource %v not found: %w", c.Config.GetPostScript(), err)
			}
			cmdName := fmt.Sprintf("%v-materia-post-update.service", c.Name)
			steps = append(steps, actions.Action{
				Todo:     actions.ActionExecute,
				Parent:   c.InstanceName(),
				Target:   postResource,
				Priority: 4, // TODO should this run pre or post service updates?
				Metadata: &actions.ActionMetadata{
					OneshotName: &cmdName,
				},
			})

		}
	}
	triggeredActions, err := generateComponentServiceTriggers(currentTree.Source)
	if err != nil {
		return nil, fmt.Errorf("can't generate component service triggers for %v: %w", currentTree.Name, err)
	}
	triggeredUpdates, err := processTriggeredUpdates(ctx, p.Host, triggeredActions, resourceActions)
	if err != nil {
		return nil, fmt.Errorf("unable to trigger services updates based off changed resources for %v: %w", currentTree.Name, err)
	}
	steps = append(steps, triggeredUpdates...)
	serviceActions, err = GenerateServiceActions(ctx, p.Host, currentTree.Source, currentTree.Host)
	if err != nil {
		return nil, fmt.Errorf("can't plan changed services for %v: %w", currentTree.Name, err)
	}
	if len(serviceActions) > 0 {
		currentTree.Host.State = components.StateNeedUpdate
		currentTree.FinalState = components.StateNeedUpdate
	} else {
		currentTree.Host.State = components.StateOK
		currentTree.FinalState = components.StateOK
	}
	steps = append(steps, serviceActions...)
	return steps, nil
}

func generateFreshComponentResources(comp *components.Component) ([]actions.Action, error) {
	var result []actions.Action
	if err := comp.Validate(); err != nil {
		return result, fmt.Errorf("invalid component %v: %w", comp.InstanceName(), err)
	}
	if comp.State != components.StateFresh {
		return result, errors.New("expected fresh component")
	}
	result = append(result, actions.Action{
		Todo:   actions.ActionInstall,
		Parent: comp.InstanceName(),
		Target: components.Resource{Parent: comp.InstanceName(), Kind: components.ResourceTypeComponent, Path: comp.InstanceName()},
	})

	for _, r := range comp.Resources.List() {
		content := ""
		if r.Kind != components.ResourceTypePodmanSecret {
			content = r.Content
		}
		result = append(result, actions.Action{
			Todo:        actions.ActionInstall,
			Parent:      comp.InstanceName(),
			Target:      r,
			DiffContent: diffmatchpatch.New().DiffMain("", content, false),
		})
	}
	return result, nil
}

func generateUpdatedComponentResources(ctx context.Context, mgr HostStateManager, opts PlannerConfig, host *components.Component, source *components.Component) ([]actions.Action, error) {
	var diffActions []actions.Action
	if err := host.Validate(); err != nil {
		return diffActions, fmt.Errorf("self component invalid during comparison: %w", err)
	}
	if err := source.Validate(); err != nil {
		return diffActions, fmt.Errorf("other component invalid during comparison: %w", err)
	}

	toRemove := host.Resources.Difference(source.Resources)
	toInstall := source.Resources.Difference(host.Resources)
	potentialUpdates := host.Resources.Intersection(source.Resources)

	if host.State == components.StateCorrupt {
		// TODO properly determine component directories state
		diffActions = append(diffActions, actions.Action{
			Todo:   actions.ActionUpdate,
			Parent: host.InstanceName(),
			Target: components.Resource{Parent: host.InstanceName(), Kind: components.ResourceTypeComponent, Path: host.InstanceName()},
		})
	}

	for _, v := range toRemove.List() {
		if v.Kind == components.ResourceTypeDropin || v.Kind == components.ResourceTypeDropinDir {
			// Drop-ins are handled by user, ignore them
			continue
		}
		diffActions = append(diffActions, actions.Action{
			Todo:        actions.ActionRemove,
			Parent:      host.InstanceName(),
			Target:      v,
			DiffContent: []diffmatchpatch.Diff{},
		})
		if opts.CleanupQuadlets {
			cleanupActions, err := generateCleanupResourceActions(ctx, mgr, opts, host, v)
			if err != nil {
				return diffActions, err
			}
			diffActions = append(diffActions, cleanupActions...)
		}
	}

	for _, v := range toInstall.List() {
		content := ""
		if v.Kind != components.ResourceTypePodmanSecret {
			content = v.Content
		}
		diffActions = append(diffActions, actions.Action{
			Todo:        actions.ActionInstall,
			Parent:      source.InstanceName(),
			Target:      v,
			DiffContent: diffmatchpatch.New().DiffMain("", content, false),
		})
	}

	for _, conflictedResource := range potentialUpdates.List() {
		sourceRes, err := source.Resources.Get(conflictedResource.Path)
		if err != nil {
			return diffActions, err
		}
		hostResource, err := host.Resources.Get(conflictedResource.Path)
		if err != nil {
			return diffActions, err
		}
		var diffs []diffmatchpatch.Diff
		hasDiffs := false
		modeChange := false
		if sourceRes.Kind == components.ResourceTypePodmanSecret {
			hasDiffs = sourceRes.Content != hostResource.Content
			// Podman Secrets don't need diff storage, never persist
			diffs = []diffmatchpatch.Diff{}
		} else {
			diffs = diffmatchpatch.New().DiffMain(hostResource.Content, sourceRes.Content, false)
			hasDiffs = slices.ContainsFunc(diffs, func(d diffmatchpatch.Diff) bool {
				return d.Type != diffmatchpatch.DiffEqual
			})
			modeChange = sourceRes.IsFile() && hostResource.Mode != sourceRes.GetMode()
		}
		if !hasDiffs && !modeChange {
			continue
		}
		if diffs == nil {
			diffs = []diffmatchpatch.Diff{}
		}

		act := actions.Action{
			Todo:        actions.ActionUpdate,
			Parent:      source.InstanceName(),
			Target:      sourceRes,
			DiffContent: diffs,
		}
		if hasDiffs {
			log.Debug("updating resource content", "resource", sourceRes, "diff", diffs)
		}
		if modeChange {
			log.Debug("updating resource mode", "resource", hostResource.Path, "mode", hostResource.Mode)
			act = act.With(actions.WithPreviousMode(hostResource.Mode))
		}
		diffActions = append(diffActions, act)

		if hasDiffs && sourceRes.Kind == components.ResourceTypeVolume && opts.MigrateVolumes {
			volumeMigrationActions, err := generateVolumeMigrationActions(ctx, mgr, source, conflictedResource)
			if err != nil {
				return diffActions, err
			}
			diffActions = append(diffActions, volumeMigrationActions...)
		}
	}
	return diffActions, nil
}

func generateRemovedComponentResources(ctx context.Context, mgr HostStateManager, opts PlannerConfig, comp *components.Component) ([]actions.Action, error) {
	var result []actions.Action
	if err := comp.Validate(); err != nil {
		return result, fmt.Errorf("invalid component %v: %w", comp.InstanceName(), err)
	}
	if comp.State != components.StateNeedRemoval {
		return result, errors.New("expected to be removed component")
	}

	manifestResource, err := comp.Resources.Get(manifests.ComponentManifestFile)
	if err != nil {
		return result, fmt.Errorf("can't get component manifest:%w", err)
	}
	resourceList := comp.Resources.List()
	slices.Reverse(resourceList)
	dirs := []components.Resource{}
	for _, r := range resourceList {
		if r.Path != manifests.ComponentManifestFile {
			if r.IsFile() {
				result = append(result, actions.Action{
					Todo:        actions.ActionRemove,
					Parent:      comp.InstanceName(),
					Target:      r,
					DiffContent: diffmatchpatch.New().DiffMain(r.Content, "", false),
				})
			} else {
				dirs = append(dirs, r)
			}
		}
		if opts.CleanupQuadlets {
			cleanupActions, err := generateCleanupResourceActions(ctx, mgr, opts, comp, r)
			if err != nil {
				return result, err
			}
			result = append(result, cleanupActions...)
		}

	}
	for _, d := range dirs {
		result = append(result, actions.Action{
			Todo:   actions.ActionRemove,
			Parent: comp.InstanceName(),
			Target: d,
		})
	}
	result = append(result, actions.Action{
		Todo:        actions.ActionRemove,
		Parent:      comp.InstanceName(),
		Target:      manifestResource,
		DiffContent: diffmatchpatch.New().DiffMain(manifestResource.Content, "", false),
	})
	result = append(result, actions.Action{
		Todo:   actions.ActionRemove,
		Parent: comp.InstanceName(),
		Target: components.Resource{Parent: comp.InstanceName(), Kind: components.ResourceTypeComponent, Path: comp.InstanceName()},
	})
	return result, nil
}

func generateCleanupResourceActions(ctx context.Context, mgr HostStateManager, opts PlannerConfig, parent *components.Component, res components.Resource) ([]actions.Action, error) {
	var result []actions.Action
	switch res.Kind {
	case components.ResourceTypeNetwork:
		_, err := mgr.GetNetwork(ctx, res.HostObject)
		if errors.Is(err, containers.ErrPodmanObjectNotFound) {
			return result, nil
		}
		if err != nil {
			return result, fmt.Errorf("could not get network %v for cleanup: %w", res.Path, err)
		}
		result = append(result, actions.Action{
			Todo:   actions.ActionCleanup,
			Parent: parent.InstanceName(),
			Target: res,
		})
	case components.ResourceTypeBuild, components.ResourceTypeImage:
		images, err := mgr.ListImages(ctx)
		if err != nil {
			return result, err
		}
		for _, i := range images {
			if slices.Contains(i.Names, res.HostObject) {
				result = append(result, actions.Action{
					Todo:   actions.ActionCleanup,
					Parent: parent.InstanceName(),
					Target: res,
				})
			}
		}
	case components.ResourceTypeVolume:
		if !opts.CleanupVolumes {
			return result, nil
		}
		_, err := mgr.GetVolume(ctx, res.HostObject)
		if errors.Is(err, containers.ErrPodmanObjectNotFound) {
			return result, nil
		}
		if err != nil {
			return result, fmt.Errorf("could not get volume %v for cleanup: %w", res.Path, err)
		}
		if opts.BackupVolumes {
			result = append(result, actions.Action{
				Todo:   actions.ActionDump,
				Parent: parent.InstanceName(),
				Target: res,
			})
		}
		result = append(result, actions.Action{
			Todo:   actions.ActionCleanup,
			Parent: parent.InstanceName(),
			Target: res,
		})
	}
	return result, nil
}

func generateVolumeMigrationActions(ctx context.Context, mgr HostStateManager, parent *components.Component, volumeRes components.Resource) ([]actions.Action, error) {
	var diffActions []actions.Action
	if volumeRes.Kind != components.ResourceTypeVolume {
		return diffActions, errors.New("non volume resource")
	}
	// ensure volume actually exists and that we have something to dump
	volumes, err := mgr.ListVolumes(ctx)
	if err != nil {
		return diffActions, fmt.Errorf("can't list volumes: %w", err)
	}
	if !slices.ContainsFunc(volumes, func(vol *containers.Volume) bool {
		return vol.Name == volumeRes.HostObject
	}) {
		return diffActions, nil
	}
	// volume resource has been updated and volume migration has been enabled, add extra actions
	stoppedServiceActions := []actions.Action{}
	for _, sm := range parent.ServiceManifests.List() {
		// stop all services so that we're safe to dump
		currentServ, err := getLiveServiceFromManifest(ctx, mgr, sm)
		if err != nil {
			return diffActions, fmt.Errorf("can't get service %v when generating volume migration: %w", sm.Service, err)
		}
		if !currentServ.Started() {
			continue
		}
		stopAction, err := getServiceManifestAction(sm, parent, actions.ActionStop)
		if err != nil {
			return diffActions, err
		}
		if stopAction.Metadata == nil {
			stopAction.Metadata = &actions.ActionMetadata{}
		}
		stopAction.Priority = 1
		stopAction.Metadata.ServiceUntilState = stateToPointer(services.StateInactive)
		diffActions = append(diffActions, stopAction)
		stoppedServiceActions = append(stoppedServiceActions, stopAction)
	}
	name := parent.InstanceName()
	diffActions = append(diffActions, actions.Action{
		Todo:     actions.ActionDump,
		Parent:   name,
		Target:   volumeRes,
		Priority: 1,
	})
	diffActions = append(diffActions, actions.Action{
		Todo:     actions.ActionCleanup,
		Parent:   name,
		Target:   volumeRes,
		Priority: 2,
	})
	diffActions = append(diffActions, actions.Action{
		Todo:     actions.ActionEnsure,
		Parent:   name,
		Target:   volumeRes,
		Priority: 4,
	})
	diffActions = append(diffActions, actions.Action{
		Todo:     actions.ActionImport,
		Parent:   name,
		Target:   volumeRes,
		Priority: 4,
	})
	for _, s := range stoppedServiceActions {
		startAction := actions.Action{
			Target: s.Target,

			Todo:     actions.ActionStart,
			Parent:   name,
			Priority: 5,
			Metadata: &actions.ActionMetadata{
				ServiceUntilState: stateToPointer(services.StateActive),
			},
		}
		diffActions = append(diffActions, startAction)
	}
	return diffActions, nil
}

func getLiveServiceFromManifest(ctx context.Context, mgr HostStateManager, sm manifests.ServiceManifest) (*services.Service, error) {
	if sm.Service == "" {
		return nil, errors.New("tried to get empty live service")
	}
	name := services.PathToService(sm.Service)
	liveService, err := mgr.GetService(ctx, name)
	if err != nil && !errors.Is(err, services.ErrServiceNotFound) {
		return nil, err
	}
	if errors.Is(err, services.ErrServiceNotFound) {
		liveService = &services.Service{
			Name:  name,
			State: "non-existent",
		}
	}
	return liveService, nil
}

func generateComponentServiceTriggers(newComponent *components.Component) (map[string][]actions.Action, error) {
	triggeredActions := make(map[string][]actions.Action)
	for _, sm := range newComponent.ServiceManifests.List() {
		if !sm.CanTrigger() {
			continue
		}
		for _, trigger := range sm.RestartedBy {
			triggerAction, err := getServiceManifestAction(sm, newComponent, actions.ActionRestart)
			if err != nil {
				return nil, err
			}
			triggeredActions[trigger] = append(triggeredActions[trigger], triggerAction)
		}
		for _, trigger := range sm.ReloadedBy {
			triggerAction, err := getServiceManifestAction(sm, newComponent, actions.ActionReload)
			if err != nil {
				return nil, err
			}
			triggeredActions[trigger] = append(triggeredActions[trigger], triggerAction)
		}
	}
	if newComponent.Config.GetNoRestart() {
		return triggeredActions, nil
	}
	for _, res := range newComponent.Resources.List() {
		if _, ok := triggeredActions[res.Path]; ok {
			// resource already has manual triggers, don't add auto created ones
			continue
		}
		if res.Kind == components.ResourceTypeContainer || res.Kind == components.ResourceTypePod {
			resAct, err := resourceActionWithMetadata(res, newComponent, actions.ActionRestart)
			if err != nil {
				return nil, err
			}
			if sm, err := newComponent.ServiceManifests.Get(res.Service()); err == nil {
				resAct = applyServiceManifestAction(resAct, sm)
			}
			triggeredActions[res.Path] = append(triggeredActions[res.Path], resAct)
		}
	}

	return triggeredActions, nil
}

func isOneshotAction(a actions.Action) bool {
	endState, ok := a.GetServiceUntilState()
	return ok && endState == string(services.StateInternalWildcard)
}

func processTriggeredUpdates(ctx context.Context, mgr HostStateManager, triggers map[string][]actions.Action, resourceActions []actions.Action) ([]actions.Action, error) {
	var result []actions.Action

	for _, d := range resourceActions {
		// quadlet mode changes don't matter, so never trigger off them
		if _, modeOnly := d.GetPrevMode(); modeOnly && d.Target.IsQuadlet() {
			continue
		}
		if updatedServiceActions, ok := triggers[d.Target.Path]; ok {
			for _, v := range updatedServiceActions {
				live, err := mgr.GetService(ctx, v.Target.Service())
				if errors.Is(err, services.ErrServiceNotFound) {
					log.Warnf("service %v has triggers but does not exist, ignoring", v.Target.Service())
					continue
				}
				if err != nil {
					return nil, err
				}
				if live.State == services.StateActive || isOneshotAction(v) {
					result = append(result, v)
				}
			}
		}
	}
	return result, nil
}

func getServiceManifestAction(sm manifests.ServiceManifest, parent *components.Component, a actions.ActionType) (actions.Action, error) {
	var act actions.Action
	res, err := parent.Resources.Get(sm.Service)
	if err != nil {
		// No resource for component, treat it like an arbitrary systemd unit
		act = actions.Action{
			Todo:   a,
			Parent: parent.InstanceName(),
			Target: components.Resource{Parent: parent.Name, Path: sm.Service, Kind: components.ResourceTypeUnit},
		}
	} else if act, err = resourceActionWithMetadata(res, parent, a); err != nil {
		return actions.Action{}, err
	}
	return applyServiceManifestAction(act, sm), nil
}

func applyServiceManifestAction(act actions.Action, sm manifests.ServiceManifest) actions.Action {
	_, hasTimeout := act.GetServiceTimeout()
	if sm.Timeout != 0 && !hasTimeout {
		act = act.With(actions.WithServiceTimeout(sm.Timeout))
	}
	if sm.IsOneshot() {
		act = act.With(actions.WithServiceUntilState(string(services.StateInternalWildcard)))
	}
	return act
}

func resourceActionWithMetadata(res components.Resource, parent *components.Component, a actions.ActionType) (actions.Action, error) {
	if !a.IsServiceAction() {
		return actions.Action{}, fmt.Errorf("can't create resource action with metadata from type %v", a)
	}

	if !res.IsQuadlet() && res.Kind != components.ResourceTypeUnit {
		return actions.Action{}, fmt.Errorf("can't create resource service action from non-quadlet %v", res)
	}

	if res.Kind != components.ResourceTypeContainer && res.Kind != components.ResourceTypePod {
		// TODO volumes can be based off images too and need their timeouts adjusted accordingly
		return actions.Action{
			Todo:   a,
			Parent: parent.InstanceName(),
			Target: parent.InstantiateResource(res),
		}, nil
	}

	if res.Kind == components.ResourceTypePod {
		// TODO figure out how to calculate timeout for pod

		timeout := getResTimeout(parent, res)
		if timeout == DefaultServiceActionTimeout {
			timeout = 60000 // 10 minutes
		}
		return actions.Action{
			Todo:   a,
			Parent: parent.InstanceName(),
			Target: parent.InstantiateResource(res),
		}.With(actions.WithServiceTimeout(timeout)), nil
	}
	unitfile := parser.NewUnitFile()
	err := unitfile.Parse(res.Content)
	if err != nil {
		return actions.Action{}, fmt.Errorf("error parsing systemd unit file: %w", err)
	}
	imageName, ok := unitfile.Lookup("Container", "Image")
	if !ok {
		return actions.Action{}, fmt.Errorf("invalid container quadlet: %v", res)
	}
	if strings.HasSuffix(imageName, ".image") || strings.HasSuffix(imageName, ".build") {
		timeout := getResTimeout(parent, res)
		sm, err := parent.ServiceManifests.Get(imageName)
		if err != nil && !errors.Is(err, components.ErrServiceManifestNotFound) {
			return actions.Action{}, fmt.Errorf("can't get service config for resource %v: %w", imageName, err)
		}
		if err == nil {
			timeout += sm.Timeout
		}
		return actions.Action{
			Todo:   a,
			Parent: parent.InstanceName(),
			Target: parent.InstantiateResource(res),
		}.With(actions.WithServiceTimeout(timeout)), nil
	}
	return actions.Action{
		Todo:   a,
		Parent: parent.InstanceName(),
		Target: parent.InstantiateResource(res),
	}, nil
}

func getServiceManifest(parent *components.Component, res components.Resource) (manifests.ServiceManifest, bool) {
	sm, err := parent.ServiceManifests.Get(parent.Instantiate(res.Path))
	return sm, err == nil
}

func getResTimeout(parent *components.Component, res components.Resource) int {
	if sm, ok := getServiceManifest(parent, res); ok && sm.Timeout != 0 {
		return sm.Timeout
	}
	return DefaultServiceActionTimeout
}

func generateQuadletEnsurements(ctx context.Context, mgr HostStateManager, comp, newComp *components.Component) ([]actions.Action, error) {
	var result []actions.Action
	var questionableResources []components.Resource
	for _, r := range comp.Resources.List() {
		if (r.Kind == components.ResourceTypeNetwork || r.Kind == components.ResourceTypeVolume) && newComp.Resources.Contains(r.Name()) {
			questionableResources = append(questionableResources, r)
		}
	}
	if len(questionableResources) == 0 {
		return result, nil
	}

	volumes, err := mgr.ListVolumes(ctx)
	if err != nil {
		return result, fmt.Errorf("can't list volumes: %w", err)
	}
	networks, err := mgr.ListNetworks(ctx)
	if err != nil {
		return result, fmt.Errorf("can't list networks: %w", err)
	}

	for _, r := range questionableResources {
		found := false
		serv, err := mgr.GetService(ctx, r.Service())
		if errors.Is(err, services.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return result, err
		}
		// If the service isn't running systemd will start it when needed
		// we only need to ensure when the service IS running but the object doesn't exist
		if !serv.Started() {
			continue
		}
		if r.Kind == components.ResourceTypeVolume {
			for _, v := range volumes {
				if v.Name == r.HostObject {
					found = true
					break
				}
			}
		}
		if r.Kind == components.ResourceTypeNetwork {
			for _, n := range networks {
				if n.Name == r.HostObject {
					found = true
					break
				}
			}
		}
		if found {
			continue
		}
		result = append(result, actions.Action{
			Todo:   actions.ActionEnsure,
			Parent: comp.InstanceName(),
			Target: r,
		})
	}

	return result, nil
}

func GenerateServiceActions(ctx context.Context, mgr HostStateManager, source, host *components.Component) ([]actions.Action, error) {
	var (
		assignedServices = services.NewServiceSet()
		currentServices  = services.NewServiceSet()
		steps            []actions.Action
		err              error
	)

	if source != nil {
		assignedServices, err = source.ToServiceState()
		if err != nil {
			return nil, err
		}
	}
	if host != nil {
		currentServices, err = host.ToServiceState()
		if err != nil {
			return nil, err
		}
	}
	allServices := slices.Concat(assignedServices.ListServiceNames(), currentServices.ListServiceNames())
	hostServices := assignedServices.Union(currentServices)
	// update host services set to have current states
	for _, v := range allServices {
		live, err := mgr.GetService(ctx, services.PathToService(v))

		if err != nil && !errors.Is(err, services.ErrServiceNotFound) {
			return nil, err
		}
		if errors.Is(err, services.ErrServiceNotFound) {
			hostServices.Add(services.Service{
				Name:  v,
				State: services.StateInactive,
			})
		} else {
			hostServices.Add(*live)
		}
	}

	// no longer tracked services get stopped
	untrackedServices := currentServices.Difference(assignedServices)
	for _, v := range untrackedServices.List() {
		if source != nil {
			if sm, err := source.ServiceManifests.Get(v.Name); err == nil && sm.State == manifests.ServiceStateInert {
				// don't services that are now inert, just leave em be
				continue
			}
		}
		hostServiceCfg, err := hostServices.Get(v.Name)
		if err != nil {
			return nil, err
		}
		liveHost, err := mgr.GetService(ctx, hostServiceCfg.Name)
		if errors.Is(err, services.ErrServiceNotFound) {
			// untracked service no longer exists, nothing to do
			continue
		}
		if err != nil {
			return nil, err
		}
		if liveHost.State != services.StateActive && liveHost.State != services.StateActivating {
			continue
		}
		// add stop service
		sm, err := host.ServiceManifests.Get(v.Name)
		if err != nil {
			return nil, err
		}
		log.Debug("stopping untracked service", "service", v.Name)
		for _, t := range serviceStateHelper(services.Service{}, *liveHost) {
			act, err := getServiceManifestAction(sm, host, t)
			if err != nil {
				return nil, err
			}
			steps = append(steps, act)
		}
	}

	// tracked services get changed to their assigned state
	for _, v := range assignedServices.List() {
		live, err := hostServices.Get(services.PathToService(v.Name))
		if err != nil && !errors.Is(err, services.ErrServiceNotFound) {
			return nil, err
		}
		sm, err := source.ServiceManifests.Get(v.Name)
		if err != nil {
			return nil, err
		}

		for _, t := range serviceStateHelper(v, live) {
			log.Debug("modifying service state", "service", v.Name, "live state", live.State, "expected state", v.State)
			install, err := getServiceManifestAction(sm, source, t)
			if err != nil {
				return nil, err
			}
			steps = append(steps, install)
		}
	}

	return steps, nil
}

func serviceStateHelper(assigned, current services.Service) []actions.ActionType {
	var steps []actions.ActionType
	// Special case no current
	if current.Name == "" || current.State == services.StateUnknown {
		if assigned.Enabled == services.EnableStateEnabled {
			steps = append(steps, actions.ActionEnable)
		}
		if assigned.State == services.StateActive {
			steps = append(steps, actions.ActionStart)
		}
		return steps
	}
	// Special case no assigned
	// TODO this case might never actually happen since we treat service not found as
	// an empty inactive service
	if assigned.Name == "" || assigned.State == services.StateUnknown {
		if current.Enabled == services.EnableStateEnabled {
			steps = append(steps, actions.ActionDisable)
		}
		if current.State == services.StateActive {
			steps = append(steps, actions.ActionStop)
		}
		return steps
	}
	if assigned.Enabled == services.EnableStateEnabled && current.Enabled != services.EnableStateEnabled {
		steps = append(steps, actions.ActionEnable)
	}
	if assigned.Enabled != services.EnableStateEnabled && current.Enabled == services.EnableStateEnabled {
		steps = append(steps, actions.ActionDisable)
	}
	if assigned.State == services.StateInactive && current.State != services.StateInactive {
		steps = append(steps, actions.ActionStop)
	}
	if assigned.State == services.StateActive && current.State != services.StateActive {
		steps = append(steps, actions.ActionStart)
	}
	return steps
}

func stateToPointer(s services.ServiceState) *string {
	res := string(s)
	return &res
}
