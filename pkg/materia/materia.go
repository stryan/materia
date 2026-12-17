package materia

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/log/v2"
	"github.com/BurntSushi/toml"
	"github.com/prometheus/client_golang/prometheus"
	"primamateria.systems/materia/pkg/attributes"
	"primamateria.systems/materia/pkg/components"
	"primamateria.systems/materia/pkg/containers"
	"primamateria.systems/materia/pkg/executor"
	"primamateria.systems/materia/pkg/facts"
	"primamateria.systems/materia/pkg/loader"
	"primamateria.systems/materia/pkg/lock"
	"primamateria.systems/materia/pkg/macros"
	"primamateria.systems/materia/pkg/manifests"
	"primamateria.systems/materia/pkg/notify"
	"primamateria.systems/materia/pkg/plan"
	"primamateria.systems/materia/pkg/planner"
	"primamateria.systems/materia/pkg/repository"
	"primamateria.systems/materia/pkg/source"
)

type Materia struct {
	Config         *MateriaConfig
	Hostname       string
	Host           HostManager
	Source         SourceManager
	Manifest       *manifests.MateriaManifest // TODO don't store this here
	Executor       *executor.Executor
	Planner        *planner.Planner
	Notifier       *notify.Notifier
	Vault          *MultiVaultEngine
	Collectors     *facts.CollectorRegistry
	macroGetter    func(*facts.Facts) macros.MacroMap
	Lock           Locker
	metricsReg     *prometheus.Registry
	metrics        *metrics
	Rollback       bool
	snippets       map[string]*macros.Snippet
	OutputDir      string
	Output         *repository.ManagedDir
	OutputMax      int
	defaultTimeout int
	appMode        bool
	debug          bool
}

func New(ctx context.Context, c *MateriaConfig, hm HostManager, srcman SourceManager) (*Materia, error) {
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("invalid materia config: %w", err)
	}
	snips := make(map[string]*macros.Snippet)
	defaultSnippets := loadDefaultSnippets()
	for _, v := range defaultSnippets {
		snips[v.Name] = v
	}
	var err error
	pc := c.PlannerConfig
	ec := c.ExecutorConfig
	if c.Rootless {
		cn, err := os.Hostname()
		if err != nil {
			return nil, err
		}
		all, err := hm.ListContainers(ctx, containers.ContainerListFilter{})
		if err != nil {
			return nil, fmt.Errorf("passed rootless but unable to list materia containers: %w", err)
		}
		if i := slices.IndexFunc(all, func(v *containers.Container) bool {
			return v.Hostname == cn
		}); i >= 0 {
			m := all[i].BindMounts
			ec.MateriaDir = cmp.Or(ec.MateriaDir, m[c.MateriaDir].Source)
			ec.QuadletDir = cmp.Or(ec.QuadletDir, m[c.QuadletDir].Source)
			ec.ScriptsDir = cmp.Or(ec.ScriptsDir, m[c.ScriptsDir].Source)
			ec.ServiceDir = cmp.Or(ec.ServiceDir, m[c.ServiceDir].Source)
			ec.OutputDir = cmp.Or(ec.OutputDir, m[c.OutputDir].Source)
		} else {
			log.Warn("Rootless mode enabled but no materia container found, using provided config or defaults")
		}
	}
	// use the already set paths via rootless, or whatevers configured
	ec.MateriaDir = cmp.Or(ec.MateriaDir, c.MateriaDir)
	ec.QuadletDir = cmp.Or(ec.QuadletDir, c.QuadletDir)
	ec.ScriptsDir = cmp.Or(ec.ScriptsDir, c.ScriptsDir)
	ec.ServiceDir = cmp.Or(ec.ServiceDir, c.ServiceDir)
	if ec.OutputDir == "" { // follow the final materia dir when output is not already overridden
		ec.OutputDir = c.OutputDir
		if rel, err := filepath.Rel(c.MateriaDir, c.OutputDir); err == nil && filepath.IsLocal(rel) {
			ec.OutputDir = filepath.Join(ec.MateriaDir, rel)
		}
	}

	nc := c.NotifyConfig
	sc := c.ServicesConfig

	e := executor.NewExecutor(ec, hm, sc.Timeout)
	p := planner.NewPlanner(pc, hm)
	var l Locker
	switch c.Lock {
	case "dbus":
		l, err = lock.NewDbusLocker(sc.DbusSocket, c.LockConfig.Timeout)
		if err != nil {
			return nil, fmt.Errorf("unable to create dbus locker: %w", err)
		}

	case "file", "":
		l, err = lock.NewFileLock(filepath.Join(c.LockConfig.LockDir, "lockfile"), c.LockConfig.Timeout)
		if err != nil {
			return nil, fmt.Errorf("unable to create file locker: %w", err)
		}
	case "none":
		l = nil
	default:
		return nil, fmt.Errorf("invalid lock setting: %v", c.Lock)
	}
	n, err := notify.NewNotifier(nc, "")
	if err != nil {
		return nil, err
	}
	rollback := c.RollbackConfig.Kind != ""
	outdir, err := repository.NewManagedDir(c.OutputDir, 0o644)
	if err != nil {
		return nil, fmt.Errorf("unable to create output dir:%w", err)
	}

	cr := facts.NewCollectorRegistry()
	cr.Add(&facts.HostCollector{})
	cr.Add(&MateriaConfigCollector{c})

	baseReg := prometheus.NewRegistry()
	reg := prometheus.WrapRegistererWithPrefix("materia_", baseReg)
	return &Materia{
		Config:         c,
		Host:           hm,
		Source:         srcman,
		debug:          c.Debug,
		defaultTimeout: sc.Timeout,
		OutputDir:      c.OutputDir,
		Output:         outdir,
		OutputMax:      5,
		appMode:        c.AppMode,
		snippets:       snips,
		macroGetter: func(f *facts.Facts) macros.MacroMap {
			return loadDefaultMacros(c, ec, hm, f, snips)
		},
		Executor:   e,
		Planner:    p,
		Notifier:   n,
		Collectors: cr,
		Lock:       l,
		metricsReg: baseReg,
		metrics:    newMetrics(reg),
		Rollback:   rollback,
	}, nil
}

func (m *Materia) ResolveHostname(ctx context.Context) (string, error) {
	if m.Collectors == nil {
		return "", errors.New("no collectors registered")
	}
	f, err := m.Collectors.Collect(ctx)
	if err != nil {
		return "", err
	}
	options := []facts.Path{
		{"materia", "hostname"},
		{"config", "hostname"},
		{"host", "hostname"},
	}
	for _, p := range options {
		val, err := f.Lookup(p)
		if errors.Is(err, facts.ErrFactNotFound) {
			continue
		}
		if err != nil {
			return "", err
		}
		if hname, ok := val.(string); ok && hname != "" {
			return hname, nil
		}
	}
	return "", errors.New("hostname not found")
}

func (m *Materia) lock(ctx context.Context) error {
	if m.Lock == nil {
		return nil
	}
	log.Debug("trying to get lock")
	if err := m.Lock.LockOrWait(ctx); err != nil {
		return fmt.Errorf("unable to get materia lock: %w", err)
	}
	return nil
}

func (m *Materia) unlock() {
	if m.Lock == nil {
		return
	}
	if err := m.Lock.Unlock(); err != nil {
		log.Warnf("error unlocking after execute: %v", err)
	}
}

func GetRoles(ctx context.Context, c *MateriaConfig, man *manifests.MateriaManifest, hostname string) ([]string, error) {
	roles := c.Roles
	var err error
	if len(roles) == 0 {
		roles, err = getRolesFromManifest(ctx, man, hostname)
		if err != nil {
			return nil, fmt.Errorf("unable to load roles from manifest: %w", err)
		}
	}
	return roles, nil
}

func GetAssignedComponents(mani *manifests.MateriaManifest, hostname string, roles []string) ([]string, error) {
	var assignedComponents []string
	hostComps, ok := mani.Hosts["all"]
	if ok {
		assignedComponents = append(assignedComponents, hostComps.Components...)
	}
	hostComps, ok = mani.Hosts[hostname]
	if ok {
		assignedComponents = append(assignedComponents, hostComps.Components...)
	}
	for _, v := range roles {
		if len(mani.Roles[v].Components) != 0 {
			assignedComponents = append(assignedComponents, mani.Roles[v].Components...)
		}
	}
	slices.Sort(assignedComponents)
	slices.Sort(assignedComponents)
	return assignedComponents, nil
}

func getRolesFromManifest(ctx context.Context, man *manifests.MateriaManifest, hostname string) ([]string, error) {
	var roles []string
	if man.RoleCommand != "" {
		roleStruct := struct{ Roles []string }{}
		argv := strings.Fields(man.RoleCommand)
		if len(argv) == 0 {
			return nil, errors.New("roles command is empty")
		}

		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		res, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("unable to execute roles command: %w", err)
		}
		err = toml.Unmarshal(res, &roleStruct)
		if err != nil {
			return nil, fmt.Errorf("invalid roles manifest: %w", err)
		}
		roles = append(roles, roleStruct.Roles...)
	} else if host, ok := man.Hosts[hostname]; ok {
		if len(host.Roles) != 0 {
			roles = append(roles, host.Roles...)
		}
	}
	return roles, nil
}

func (m *Materia) Clean(ctx context.Context, force bool) error {
	if err := m.lock(ctx); err != nil {
		return err
	}
	defer m.unlock()
	if !force {
		installedComps, err := m.Host.ListComponentNames()
		if err != nil {
			return err
		}
		hostPipeline := loader.NewHostComponentPipeline(m.Host, m.Host)
		comps := make([]*components.Component, 0, len(installedComps))
		for _, name := range installedComps {
			hostComponent, err := components.NewComponent(name)
			if err != nil {
				return err
			}
			err = hostPipeline.Load(ctx, hostComponent)
			if err != nil {
				return fmt.Errorf("can't load host component %v: %w", name, err)
			}
			comps = append(comps, hostComponent)
		}

		removalPlan, err := m.Planner.Plan(ctx, comps, []*components.Component{})
		if err != nil {
			return err
		}
		planValidator := plan.NewDefaultValidationPipeline(installedComps)
		if err := planValidator.Validate(removalPlan); err != nil {
			return fmt.Errorf("generated invalid removal plan: %w", err)
		}
		_, err = m.Executor.Execute(ctx, removalPlan)
		if err != nil {
			return err
		}
	}
	err := m.Host.Clean()
	if err != nil {
		return err
	}
	err = m.Source.Clean()
	if err != nil {
		return err
	}
	return os.RemoveAll(m.OutputDir)
}

func (m *Materia) CleanComponent(ctx context.Context, name string) error {
	installedComps, err := m.Host.ListComponentNames()
	if err != nil {
		return err
	}
	isInstalled := slices.Contains(installedComps, name)
	if !isInstalled {
		return errors.New("component not installed")
	}
	hostPipeline := loader.NewHostComponentPipeline(m.Host, m.Host)
	hostComponent, err := components.NewComponent(name)
	if err != nil {
		return err
	}
	err = hostPipeline.Load(ctx, hostComponent)
	if err != nil {
		return fmt.Errorf("can't load host component %v: %w", name, err)
	}

	removalPlan, err := m.Planner.Plan(ctx, []*components.Component{hostComponent}, []*components.Component{})
	if err != nil {
		return err
	}
	planValidator := plan.NewDefaultValidationPipeline(installedComps)
	if err := planValidator.Validate(removalPlan); err != nil {
		return fmt.Errorf("generated invalid removal plan: %w", err)
	}
	_, err = m.Executor.Execute(ctx, removalPlan)
	return err
}

func (m *Materia) Sync(ctx context.Context, opts *source.SyncOpts, useLocal bool) error {
	if !useLocal {
		log.Info("syncing sources")
		if err := m.Source.Sync(ctx, opts); err != nil {
			return err
		}
		if err := m.Source.LoadRemotes(ctx, manifests.MateriaManifestFile); err != nil {
			return fmt.Errorf("error with repo remotes load: %w", err)
		}
	}
	log.Info("loading materia data from source cache")
	man, err := m.Source.LoadManifest(manifests.MateriaManifestFile)
	if err != nil {
		return fmt.Errorf("error loading manifest: %w", err)
	}
	if err := man.Validate(); err != nil {
		return fmt.Errorf("invalid materia manifest: %w", err)
	}
	m.Manifest = man

	defaultSnippets := loadDefaultSnippets()
	snips := make(map[string]*macros.Snippet)
	for _, v := range defaultSnippets {
		snips[v.Name] = v
	}

	for _, v := range man.Snippets {
		s, err := configToSnippet(v)
		if err != nil {
			return fmt.Errorf("can't generate snippet %v from config: %w", v.Name, err)
		}
		snips[s.Name] = s
	}
	m.snippets = snips

	m.Vault, err = setupVault(m.Config)
	if err != nil {
		return fmt.Errorf("unable to load attributes vault(s): %w", err)
	}

	// regenerate materia facts collector
	col := &MateriaCollector{man, m.Host, m.Output}
	m.Collectors.Add(col)

	return nil
}

func (m *Materia) Facts(ctx context.Context) (*facts.Facts, error) {
	if err := m.lock(ctx); err != nil {
		return nil, err
	}
	defer m.unlock()
	snap, err := m.Collectors.Collect(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get facts: %w", err)
	}
	return snap, nil
}

func (m *Materia) Plan(ctx context.Context, snap *facts.Facts) (*plan.Plan, error) {
	if err := m.lock(ctx); err != nil {
		return nil, err
	}
	defer m.unlock()
	mfacts, err := ToMateriaFacts(snap)
	if err != nil {
		return nil, fmt.Errorf("unable to get materia facts: %w", err)
	}
	log.Debug("determining installed components")
	installedNames := mfacts.InstalledComponents
	log.Debug("determining assigned components")
	assignedNames := mfacts.AssignedComponents
	hostPipeline := loader.NewHostComponentPipeline(m.Host, m.Host)
	installedComponents := make([]*components.Component, 0, len(installedNames))
	for _, n := range installedNames {
		hostComponent, err := components.NewComponent(n)
		if err != nil {
			return nil, err
		}
		err = hostPipeline.Load(ctx, hostComponent)
		if err != nil {
			return nil, fmt.Errorf("can't load host component %v: %w", n, err)
		}
		installedComponents = append(installedComponents, hostComponent)
	}
	assignedComponents := make([]*components.Component, 0, len(assignedNames))
	for _, n := range assignedNames {
		sourceComponent, err := components.NewComponent(n)
		if err != nil {
			return nil, err
		}
		attrs, err := m.Vault.Lookup(ctx, attributes.AttributesFilter{
			Hostname:  mfacts.Hostname,
			Roles:     mfacts.Roles,
			Component: sourceComponent.Name,
			Instance:  sourceComponent.Instance,
		})
		if err != nil {
			return nil, fmt.Errorf("unable to lookup attributes for %v:, %w", n, err)
		}
		overrides := make([]*manifests.ComponentManifest, 0)
		extensions := make([]*manifests.ComponentManifest, 0)
		override, err := m.Manifest.GetComponentOverride(mfacts.Hostname, n)
		if err != nil && !errors.Is(err, manifests.ErrComponentNotModifiedInManifest) {
			return nil, fmt.Errorf("unable to get component overrides: %w", err)
		}
		if override != nil {
			overrides = append(overrides, override)
		}
		extension, err := m.Manifest.GetComponentExtension(mfacts.Hostname, n)
		if err != nil && !errors.Is(err, manifests.ErrComponentNotModifiedInManifest) {
			return nil, fmt.Errorf("unable to get component extensions: %w", err)
		}
		if extension != nil {
			extensions = append(extensions, extension)
		}

		sourcePipeline := loader.NewSourceComponentPipeline(m.Source, m.macroGetter(snap), attrs, overrides, extensions)
		if m.appMode {
			err = sourcePipeline.AddStage(&loader.AppCompatibilityStage{})
			if err != nil {
				return nil, fmt.Errorf("unable to enable quadlet appfile compatibility mode: %w", err)
			}
		}
		err = sourcePipeline.Load(ctx, sourceComponent)
		if err != nil {
			return nil, fmt.Errorf("error loading source component %v: %w", n, err)
		}
		assignedComponents = append(assignedComponents, sourceComponent)
	}

	actionPlan, err := m.Planner.Plan(ctx, installedComponents, assignedComponents)
	if err != nil {
		return nil, fmt.Errorf("unable to generate plan: %w", err)
	}
	planValidator := plan.NewDefaultValidationPipeline(installedNames)
	if err := planValidator.Validate(actionPlan); err != nil {
		return nil, fmt.Errorf("invalid plan generated: %w", err)
	}
	return actionPlan, nil
}

func (m *Materia) ValidateComponents(ctx context.Context) ([]string, error) {
	var invalidComps []string
	dcomps, err := m.Host.ListComponentNames()
	if err != nil {
		return invalidComps, fmt.Errorf("can't get components from prefix: %w", err)
	}
	for _, name := range dcomps {
		_, err = m.Host.GetComponent(name)
		if err != nil {
			log.Warn("component unable to be loaded", "component", name)
			invalidComps = append(invalidComps, name)
		}
	}

	return invalidComps, nil
}

func (m *Materia) PurgeComponent(ctx context.Context, name string) error {
	return m.Host.PurgeComponentByName(name)
}

func (m *Materia) Close() error {
	if m.Lock != nil {
		if err := m.Lock.Close(); err != nil {
			log.Warnf("error closing dbus lock connection: %v", err)
		}
	}

	if err := m.Host.Close(); err != nil {
		log.Warnf("error closing host manager: %v", err)
	}
	return nil
}
