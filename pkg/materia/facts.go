package materia

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"charm.land/log/v2"
	"github.com/BurntSushi/toml"
	"primamateria.systems/materia/pkg/facts"
	"primamateria.systems/materia/pkg/manifests"
)

const factsNamespace = "materia"

type compLister interface {
	ListInstalledComponents() ([]string, error)
}

type outputLister interface {
	List(context.Context, string, string) ([]string, error)
	Get(context.Context, string) ([]byte, error)
	Exists(context.Context, string) (bool, error)
	Remove(context.Context, string) error
}

type MateriaCollector struct {
	manifest   *manifests.MateriaManifest
	hostLister compLister
	OutputDir  outputLister
}

type MateriaFacts struct {
	Hostname            string   `json:"hostname" toml:"hostname"`
	Roles               []string `json:"roles" toml:"roles"`
	AssignedComponents  []string `json:"assigned_components" toml:"assigned_components"`
	InstalledComponents []string `json:"installed_components" toml:"installed_components"`
	LastRun             string   `json:"last_run" toml:"last_run"`
	LastRevision        string   `json:"last_revision" toml:"last_revision"`
	LastRunSuccessful   bool     `json:"last_run_successful" toml:"last_run_successful"`
}

func (c *MateriaCollector) Namespace() string {
	return factsNamespace
}

func (c *MateriaCollector) Validate() error {
	if c.manifest == nil {
		return errors.New("need manifest")
	}
	if c.hostLister == nil {
		return errors.New("need host component lister")
	}
	return nil
}

func (c *MateriaCollector) Collect(ctx context.Context, accum *facts.Facts) (any, error) {
	res := MateriaFacts{}
	var err error
	hostFacts := facts.HostFacts{}
	configFacts := MateriaConfigFacts{}
	if accum != nil {
		hostFacts, err = facts.ToHostFacts(accum)
		if err != nil {
			log.Warn("no host facts for materia facts collector")
		}
		configFacts, err = ToMateriaConfigFacts(accum)
		if err != nil {
			log.Warn("no config facts for materia facts collector")
		}
	}
	hostname := hostFacts.Hostname
	if configFacts.Hostname != "" {
		hostname = configFacts.Hostname
	}
	roles := configFacts.Roles
	if len(roles) == 0 || configFacts.Roles == nil {
		roles, err = getRolesFromManifest(ctx, c.manifest, hostname)
		if err != nil {
			return nil, fmt.Errorf("unable to get roles from manifest: %w", err)
		}
		fmt.Fprintf(os.Stderr, "FBLTHP[167]: facts.go:81: roles=%+v\n", roles)
	}

	res.Hostname = hostname
	res.Roles = roles
	assigned, err := GetAssignedComponents(c.manifest, res.Hostname, roles)
	if err != nil {
		return nil, err
	}
	res.AssignedComponents = assigned
	installed, err := c.hostLister.ListInstalledComponents()
	if err != nil {
		return nil, fmt.Errorf("unable to list installed components: %w", err)
	}
	res.InstalledComponents = installed

	if res.AssignedComponents == nil {
		res.AssignedComponents = []string{}
	}

	if res.InstalledComponents == nil {
		res.InstalledComponents = []string{}
	}
	if c.OutputDir != nil {
		runfiles, err := c.OutputDir.List(ctx, "", "lastrun")
		if err != nil {
			return nil, err
		}
		if len(runfiles) > 0 {
			// sort and flip so newest is first
			slices.Sort(runfiles)
			slices.Reverse(runfiles)

			lastRunFile := runfiles[0]
			exist, err := c.OutputDir.Exists(ctx, lastRunFile)
			if err != nil {
				return nil, err
			}
			if exist {
				data, err := c.OutputDir.Get(ctx, lastRunFile)
				if err != nil {
					return nil, err
				}
				var out executionOutput
				if _, err := toml.Decode(string(data), &out); err != nil {
					if _, ok := errors.AsType[toml.ParseError](err); ok {
						// try the old `SavePlan` format
						var oldOut oldPlanOutput
						if _, err := toml.Decode(string(data), &oldOut); err != nil {
							// Malformed modern output, return the error
							return nil, err
						}
						log.Warnf("%v is in the old 0.7.X format saved plan format; deleting.", lastRunFile)
						if err := c.OutputDir.Remove(ctx, lastRunFile); err != nil {
							log.Warnf("unable to delete previous format file: %v", lastRunFile)
						}
					}
					return nil, err
				} else {
					res.LastRevision = out.EndRevision
					res.LastRun = out.Timestamp.UTC().Format(time.RFC3339)
					res.LastRunSuccessful = (out.CompletedSteps == -1) || (out.CompletedSteps >= out.TotalSteps)
				}
			}
		}
	}

	return res, nil
}

func ToMateriaFacts(f *facts.Facts) (MateriaFacts, error) {
	return facts.GetTypedFacts[MateriaFacts](f, factsNamespace)
}

const configFactsNamespace = "config"

type MateriaConfigCollector struct {
	cfg *MateriaConfig
}

type MateriaConfigFacts struct {
	Hostname string   `json:"hostname" toml:"hostname"`
	Roles    []string `json:"roles" toml:"roles"`
}

func (c *MateriaConfigCollector) Namespace() string {
	return configFactsNamespace
}

func (c *MateriaConfigCollector) Validate() error {
	if c.cfg == nil {
		return errors.New("need config")
	}
	return nil
}

func (c *MateriaConfigCollector) Collect(_ context.Context, _ *facts.Facts) (any, error) {
	res := MateriaConfigFacts{
		Hostname: c.cfg.Hostname,
		Roles:    c.cfg.Roles,
	}
	return res, nil
}

func ToMateriaConfigFacts(f *facts.Facts) (MateriaConfigFacts, error) {
	return facts.GetTypedFacts[MateriaConfigFacts](f, configFactsNamespace)
}

// DEPRECATED: Remove in >=0.8.1
type oldPlanOutput struct {
	Timestamp        time.Time `toml:"timestamp"`
	Plan             []string  `toml:"plan"`
	ChangedResources []oldChange
}

type oldChange struct {
	ResourceName, Before, After string
}
