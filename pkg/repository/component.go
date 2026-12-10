package repository

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"charm.land/log/v2"
	"primamateria.systems/materia/pkg/atomic"
	"primamateria.systems/materia/pkg/components"
	"primamateria.systems/materia/pkg/manifests"
)

type HostComponentRepository struct {
	dataPrefix    string
	quadletPrefix string
}

func NewHostComponentRepository(quadletPrefix, dataPrefix string) (*HostComponentRepository, error) {
	qp, err := filepath.Abs(quadletPrefix)
	if err != nil {
		return nil, err
	}
	dap, err := filepath.Abs(dataPrefix)
	if err != nil {
		return nil, err
	}
	err = os.MkdirAll(dap, 0o755)
	if err != nil {
		return nil, fmt.Errorf("error creating ComponentRepository with data_prefix %v / %v: %w", dataPrefix, dap, err)
	}

	err = os.MkdirAll(qp, 0o755)
	if err != nil {
		return nil, fmt.Errorf("error creating ComponentRepository with quadletPrefix %v / %v: %w", quadletPrefix, qp, err)
	}
	return &HostComponentRepository{
		dataPrefix:    dap,
		quadletPrefix: qp,
	}, nil
}

func (r *HostComponentRepository) Validate() error {
	if r.dataPrefix == "" {
		return errors.New("need data path")
	}
	if r.quadletPrefix == "" {
		return errors.New("need quadlet path")
	}

	if dp, err := os.Stat(r.dataPrefix); err != nil {
		return fmt.Errorf("unable to read data prefix: %w", err)
	} else if !dp.IsDir() {
		return fmt.Errorf("data path %v is not a dir", r.dataPrefix)
	}

	if qp, err := os.Stat(r.quadletPrefix); err != nil {
		return fmt.Errorf("unable to read quadlet prefix: %w", err)
	} else if !qp.IsDir() {
		return fmt.Errorf("quadlet path %v is not a dir", r.quadletPrefix)
	}
	return nil
}

func (r *HostComponentRepository) dRoot() (*os.Root, error) {
	return os.OpenRoot(r.dataPrefix)
}

func (r *HostComponentRepository) qRoot() (*os.Root, error) {
	return os.OpenRoot(r.quadletPrefix)
}

func openComp(prefix string, c *components.Component) (*os.Root, error) {
	parent, err := os.OpenRoot(prefix)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	root, err := parent.OpenRoot(c.InstanceName())
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %w", components.ErrCorruptComponent, err)
	}
	return root, err
}

func openCompByName(prefix string, c string) (*os.Root, error) {
	parent, err := os.OpenRoot(prefix)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	root, err := parent.OpenRoot(c)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %w", components.ErrCorruptComponent, err)
	}
	return root, err
}

func openRes(prefix string, res components.Resource) (*os.Root, error) {
	parent, err := os.OpenRoot(prefix)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	return parent.OpenRoot(res.Parent)
}

func (r *HostComponentRepository) GetComponent(name string) (*components.Component, error) {
	oldComp, err := components.NewComponent(name)
	if err != nil {
		return nil, err
	}
	dpath, err := openComp(r.dataPrefix, oldComp)
	if errors.Is(err, components.ErrCorruptComponent) {
		log.Warn("component data path corrupt", "component", name)
		oldComp.State = components.StateCorrupt
	} else if err != nil {
		return nil, err
	} else {
		defer func() { _ = dpath.Close() }()
	}
	qpath, err := openComp(r.quadletPrefix, oldComp)
	if errors.Is(err, components.ErrCorruptComponent) {
		log.Warn("component quadlet path corrupt", "component", name)
		oldComp.State = components.StateCorrupt
	} else if err != nil {
		return nil, err
	} else {
		defer func() { _ = qpath.Close() }()
	}
	if dpath == nil && qpath == nil {
		return nil, fmt.Errorf("component %v does not exist", name)
	}
	// load resources
	log.Debug("loading component", "component", oldComp.InstanceName())
	// TODO decide if this is still needed
	// if _, err := dpath.Stat(manifests.ComponentManifestFile); err != nil {
	// 	if errors.Is(err, fs.ErrNotExist) {
	// 		return nil, components.ErrCorruptComponent
	// 	}
	// 	return nil, err
	// }
	if dpath != nil {
		err = fs.WalkDir(dpath.FS(), ".", func(fullPath string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if fullPath == "." || atomic.TmpFileRegex.MatchString(d.Name()) {
				return nil
			}
			newRes, err := r.newResource(oldComp, dpath, false, fullPath)
			if err != nil {
				return err
			}
			return oldComp.Resources.Add(newRes)
		})
		if err != nil {
			return nil, err
		}
	}
	if qpath != nil {
		err = fs.WalkDir(qpath.FS(), ".", func(fullPath string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if fullPath == "." || fullPath == components.ManagedFile || atomic.TmpFileRegex.MatchString(d.Name()) {
				return nil
			}

			newRes, err := r.newResource(oldComp, qpath, true, fullPath)
			if err != nil {
				return err
			}

			return oldComp.Resources.Add(newRes)
		})
		if err != nil {
			return nil, err
		}
	}
	if !oldComp.Resources.Contains(manifests.ComponentManifestFile) {
		log.Warn("installed component missing manifest file", "component", name)
		oldComp.State = components.StateCorrupt
	}

	return oldComp, nil
}

func (r *HostComponentRepository) GetResource(parent *components.Component, name string) (components.Resource, error) {
	if parent == nil || name == "" {
		return components.Resource{}, errors.New("invalid parent or resource")
	}

	dpath, err := openComp(r.dataPrefix, parent)
	if err != nil {
		return components.Resource{}, err
	}
	defer func() { _ = dpath.Close() }()
	qpath, err := openComp(r.quadletPrefix, parent)
	if err != nil {
		return components.Resource{}, err
	}
	defer func() { _ = qpath.Close() }()

	for _, t := range []struct {
		root   *os.Root
		isQuad bool
	}{{dpath, false}, {qpath, true}} {
		if _, err := t.root.Stat(name); err == nil {
			return r.newResource(parent, t.root, t.isQuad, name)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return components.Resource{}, err
		}
	}
	return components.Resource{}, errors.New("resource not found")
}

func (r *HostComponentRepository) ListResources(c *components.Component) ([]components.Resource, error) {
	if c == nil {
		return []components.Resource{}, errors.New("invalid parent or resource")
	}
	resources := []components.Resource{}
	dpath, err := openComp(r.dataPrefix, c)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dpath.Close() }()
	qpath, err := openComp(r.quadletPrefix, c)
	if err != nil {
		return nil, err
	}
	defer func() { _ = qpath.Close() }()
	searchFunc := func(addFunc func(path string) (components.Resource, error)) func(p string, d fs.DirEntry, err error) error {
		return func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if p == "." || p == components.ManagedFile || atomic.TmpFileRegex.MatchString(d.Name()) {
				return nil
			}
			newRes, err := addFunc(p)
			if err != nil {
				return err
			}
			resources = append(resources, newRes)
			return nil
		}
	}
	err = fs.WalkDir(dpath.FS(), ".", searchFunc(func(p string) (components.Resource, error) {
		res, err := r.newResource(c, dpath, false, p)
		if err != nil {
			return components.Resource{}, err
		}
		return res, nil
	}))
	if err != nil {
		return resources, err
	}
	err = fs.WalkDir(qpath.FS(), ".", searchFunc(func(p string) (components.Resource, error) {
		res, err := r.newResource(c, qpath, true, p)
		if err != nil {
			return components.Resource{}, err
		}
		return res, nil
	}))
	if err != nil {
		return resources, err
	}
	return resources, nil
}

func (r *HostComponentRepository) ListComponentNames() ([]string, error) {
	var compPaths []string
	entries, err := os.ReadDir(r.dataPrefix)
	if err != nil {
		return nil, err
	}
	qentries, err := os.ReadDir(r.quadletPrefix)
	if err != nil {
		return nil, err
	}
	for _, qe := range qentries {
		mm := filepath.Join(r.quadletPrefix, qe.Name(), components.ManagedFile)
		if _, err := os.Stat(mm); err == nil {
			entries = append(entries, qe)
		}
	}
	for _, v := range entries {
		if v.IsDir() {
			compPaths = append(compPaths, v.Name())
		}
	}
	slices.Sort(compPaths)
	compPaths = slices.Compact(compPaths)
	return compPaths, nil
}

func (r *HostComponentRepository) InstallComponent(c string) (err error) {
	if c == "" {
		return errors.New("nil component")
	}

	droot, err := r.dRoot()
	if err != nil {
		return err
	}
	defer func() { _ = droot.Close() }()

	qroot, err := r.qRoot()
	if err != nil {
		return err
	}
	defer func() { _ = qroot.Close() }()
	if err := droot.Mkdir(c, 0o755); err != nil {
		return fmt.Errorf("error installing component %v: %w", c, err)
	}
	defer func() {
		if err != nil {
			_ = droot.RemoveAll(c)
		}
	}()
	if err := qroot.Mkdir(c, 0o755); err != nil {
		return fmt.Errorf("error installing component %v: %w", c, err)
	}
	defer func() {
		if err != nil {
			_ = qroot.RemoveAll(c)
		}
	}()

	if err := qroot.WriteFile(filepath.Join(c, components.ManagedFile), nil, 0o644); err != nil {
		return fmt.Errorf("error installing component %v: %w", c, err)
	}
	return nil
}

func (r *HostComponentRepository) UpdateComponent(c string) error {
	if c == "" {
		return errors.New("invalid component")
	}
	droot, err := r.dRoot()
	if err != nil {
		return err
	}
	defer func() { _ = droot.Close() }()

	qroot, err := r.qRoot()
	if err != nil {
		return err
	}
	defer func() { _ = qroot.Close() }()
	if err := droot.Mkdir(c, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("error updating component %v: %w", c, err)
	}
	defer func() {
		if err != nil {
			_ = droot.RemoveAll(c)
		}
	}()
	if err := qroot.Mkdir(c, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("error updating component %v: %w", c, err)
	}
	defer func() {
		if err != nil {
			_ = qroot.RemoveAll(c)
		}
	}()

	if err := qroot.WriteFile(filepath.Join(c, components.ManagedFile), nil, 0o644); err != nil {
		return fmt.Errorf("error updating component %v: %w", c, err)
	}

	return nil
}

func (r *HostComponentRepository) RemoveComponent(c string) error {
	if c == "" {
		return errors.New("invalid component")
	}
	dpath, err := openCompByName(r.dataPrefix, c)
	if err != nil {
		return err
	}
	defer func() { _ = dpath.Close() }()
	qpath, err := openCompByName(r.quadletPrefix, c)
	if err != nil {
		return err
	}
	defer func() { _ = qpath.Close() }()

	leftovers := []string{}
	temps := []string{}
	err = fs.WalkDir(dpath.FS(), ".", func(fullPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == "." {
			return nil
		}
		if !d.IsDir() && atomic.TmpFileRegex.MatchString(d.Name()) {
			temps = append(temps, fullPath)
			return nil
		}

		if !d.IsDir() {
			return fmt.Errorf("component data folder not empty: %v", d.Name())
		}
		leftovers = append(leftovers, fullPath)
		return nil
	})
	if err != nil {
		return err
	}
	for _, tmp := range temps {
		err = dpath.Remove(tmp)
		if err != nil {
			return err
		}
	}
	slices.Reverse(leftovers)
	for _, leftoverDir := range leftovers {
		err = dpath.Remove(leftoverDir)
		if err != nil {
			return err
		}
	}
	droot, err := r.dRoot()
	if err != nil {
		return err
	}
	defer func() { _ = droot.Close() }()

	qroot, err := r.qRoot()
	if err != nil {
		return err
	}
	defer func() { _ = qroot.Close() }()
	err = droot.Remove(c)
	if err != nil {
		return err
	}
	err = qpath.Remove(components.ManagedFile)
	if err != nil {
		return err
	}
	return qroot.Remove(c)
}

func (r *HostComponentRepository) newResource(parent *components.Component, root *os.Root, isQuadlet bool, path string) (components.Resource, error) {
	info, err := root.Stat(path)
	if err != nil {
		return components.Resource{}, err
	}
	rt := components.FindResourceType(path)
	res := components.Resource{Kind: rt, Path: path, Mode: info.Mode().Perm(), Parent: parent.InstanceName()}
	if info.IsDir() {
		if isQuadlet && components.IsDropinDir(path) {
			res.Kind = components.ResourceTypeDropinDir
		} else {
			res.Kind = components.ResourceTypeDirectory
		}
		return res, nil
	}
	if isQuadlet && rt.IsQuadlet() && rt != components.ResourceTypeDropin {
		data, err := root.ReadFile(path)
		if err != nil {
			return res, err
		}
		if res.HostObject, err = res.GetHostObject(string(data)); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (r *HostComponentRepository) ReadResource(res components.Resource) (string, error) {
	if err := res.Validate(); err != nil {
		return "", fmt.Errorf("can't read invalid resource %v: %w", res.Path, err)
	}
	if res.Kind == components.ResourceTypeDirectory || res.Kind == components.ResourceTypeDropinDir {
		return "", nil
	}
	if res.Kind == components.ResourceTypePodmanSecret {
		return "", errors.New("secrets don't live in repositories")
	}

	prefix := r.dataPrefix
	if inQuadletDir(res) {
		prefix = r.quadletPrefix
	}
	root, err := openRes(prefix, res)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	curFile, err := root.ReadFile(res.Path)
	if err != nil {
		return "", err
	}

	return string(curFile), nil
}

func (r *HostComponentRepository) InstallResource(res components.Resource, data []byte) error {
	if err := res.Validate(); err != nil {
		return fmt.Errorf("can't install invalid resource %v: %w", res.Path, err)
	}

	prefix := r.dataPrefix

	if inQuadletDir(res) {
		prefix = r.quadletPrefix
	}
	root, err := openRes(prefix, res)
	if err != nil {
		return err
	}

	defer func() { _ = root.Close() }()
	if res.Kind == components.ResourceTypeDirectory || res.Kind == components.ResourceTypeDropinDir {
		return root.Mkdir(res.Path, res.GetMode())
	}
	return atomic.Write(root, res.Path, res.GetMode(), data)
}

func (r *HostComponentRepository) RemoveResource(res components.Resource) error {
	if err := res.Validate(); err != nil {
		return fmt.Errorf("can't remove invalid resource %v: %w", res.Path, err)
	}
	prefix := r.dataPrefix
	if inQuadletDir(res) {
		prefix = r.quadletPrefix
	}
	root, err := openRes(prefix, res)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	return root.Remove(res.Path)
}

func (r *HostComponentRepository) ComponentExists(name string) (bool, error) {
	if err := components.ValidateComponentName(name); err != nil {
		return false, err
	}
	droot, err := r.dRoot()
	if err != nil {
		return false, err
	}
	defer func() { _ = droot.Close() }()
	_, err = droot.Stat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *HostComponentRepository) PurgeComponent(c *components.Component) error {
	if c == nil {
		return errors.New("no component specified")
	}
	return r.PurgeComponentByName(c.InstanceName())
}

func (r *HostComponentRepository) PurgeComponentByName(name string) error {
	if name == "" {
		return errors.New("no component specified")
	}

	if err := components.ValidateComponentName(name); err != nil {
		return err
	}

	droot, err := r.dRoot()
	if err != nil {
		return err
	}
	defer func() { _ = droot.Close() }()

	qroot, err := r.qRoot()
	if err != nil {
		return err
	}
	defer func() { _ = qroot.Close() }()
	if err := droot.RemoveAll(name); err != nil {
		return err
	}

	return qroot.RemoveAll(name)
}

func (r *HostComponentRepository) Clean() error {
	if err := r.cleanQuadlets(); err != nil {
		return err
	}
	return r.cleanData()
}

func (r *HostComponentRepository) cleanQuadlets() error {
	root, err := r.qRoot()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() { _ = root.Close() }()

	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		_, err := root.Stat(filepath.Join(e.Name(), components.ManagedFile))
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		if err := root.RemoveAll(e.Name()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *HostComponentRepository) cleanData() error {
	root, err := r.dRoot()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() { _ = root.Close() }()

	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if err := root.RemoveAll(e.Name()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func inQuadletDir(res components.Resource) bool {
	return res.IsQuadlet() || res.Kind == components.ResourceTypeDropinDir
}
