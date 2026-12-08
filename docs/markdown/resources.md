# Resources

Resources are the files that actually get installed, removed, or updated by Materia. They exist in the Materia Repository as part of [components](./components.md).

There are several kinds of resources broken up into two categories: Quadlet and Data resources.

## Resource Kinds

Resource kind is determined by file type (with the exception of scripts, which can also be defined in a component manifest).

### Quadlet Resources

These resources are installed into the Quadlet directory. Removing them does not remove the created Quadlet (container,volume,etc) on the host unless at least `cleanup_quadlets` enabled.

Container and Pod units will be restarted automatically when their associated files are updated. This behaviour can be controlled with the `NoRestart` component setting.

The following file types are quadlets: `.container`,`.volume`,`.pod`,`.network`,`.build`,`.image`,`.kube`, and `.quadlets`.

Quadlet resources are installed with `0o644` permissions by default.

### Data Resources

These are installed into the Materia data directory and consist of everything that *isn't* a Quadlet file.

All Data resources are installed to the data directory, but some are installed to other locations as indicated.

Data resources are installed with `0o644` permissions by default. If a data resource is a script or has the executable bit set in its source, it will be installed as `0o755`.

#### Special Data Resource types

By default most Data Resources are considered generic `File` type. The following special exceptions are denoted by their file type:

##### Scripts
Scripts are resources that end in `.sh` OR are manually specified as a script in the Component Manifest.

Scripts can be designated as setup scripts or cleanup scripts with the `Settings.SetupScript` and `Settings.CleanupScript` component manifest options, respectively.

They are installed to the Scripts directory as well as the Data directory. By default this is `/usr/local/bin` for root and `$HOME/.local/bin` for rootless.

##### Services
Services are resources that are Systemd unit files. The following types are recognized: `.timer`,`.service`,`.socket`,`.mount`,`.device`,`.automount`,`.slice`,`.scope`,`.swap`,`.path`, and `.target`.

They are installed to the Systemd directory as well as the Data directory. By default this is `/etc/systemd/system` for root and `$HOME/.config/systemd/user/` for rootless.


## Templating Resources

Resources are treated as plain text by default but can also be customized with [Go Templates](https://pkg.go.dev/text/template).

Resources are denoted as templates with the `.gotmpl` suffix. This suffix will not be considered part of the Resource name. Only the last instance of this will be cut off; `conf.gotmpl.gotmpl` will be treated as a resource named `conf.gotmpl`.

The most common usage of Templates is to interpolate [Attributes](./attributes.md) into them with `{{ .attributeName }}`.

Materia also includes several "macros" to make writing resources easier. A full list can be found in the [reference page](./reference/materia-templates.5.md) but some common ones are:

`{{ m_dataDir "component name" }}` which returns the data directory for the component specified. Useful for referring to config file resources.

`{{ m_default "attribute name" "default" }}` which returns the attribute value if defined or the default value if not.

`{{ m_facts "fact name" }}` will return the provided host `fact`. See the [facts](./facts.md) page for more details.
