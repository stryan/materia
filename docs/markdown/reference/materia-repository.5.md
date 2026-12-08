---
title: MATERIA-REPOSITORY
section: 5
header: User Manual
footer: materia 0.8.1
date: October 2026
author: stryan
---

## Name
*materia-repository*

## Synopsis

A directory containing components and manifests for materia to manage.

## Description

A directory containing components and manifests for materia to manage. Example file layout:

~~~default
materia-repo/
materia-repo/components
materia-repo/components/hello
materia-repo/components/hello/hello.container.gotmpl
materia-repo/components/hello/MANIFEST.toml
materia-repo/attributes
materia-repo/attributes/vault.age
materia-repo/MANIFEST.toml
~~~

## Details

#### **component**

A collection of one or more resources, where at least one resource is a `MANIFEST.toml`. Components are assigned to hosts or roles in the repositories MANIFEST.toml.

   Example: `materia-repo/components/hello`

#### **resource**

A single file in a component. Resources are either static files or Golang templates and come in the following types:

   *file*: An arbitrary data file. Installed to `MATERIA_DATA_DIR/components/COMPONENT_NAME/RESOURCENAME`

   *service*: A systemd unit file. Installed to `MATERIA_DATA_DIR/components/COMPONENT_NAME/RESOURCENAME` and `MATERIA_SERVICE_DIR`

   *container*: A `.container` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *volume*: A `.volume` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *pod*: A `.pod` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *kube*: A `.kube` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *build*: A `.build` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *image*: A `.image` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *network*: A `.network` file. Installed to `MATERIA_QUADLET_DIR/COMPONENT_NAME.`

   *manifest*: A `MANIFEST.toml` file. Installed to `MATERIA_DATA_DIR/components/COMPONENT_NAME/MANIFEST.toml`

   *script*: A script file, ending in `.sh`. Installed in `MATERIA_DATA_DIR/components/COMPONENT_NAME/RESOURCENAME `as well as `MATERIA_SCRIPTS_DIR`

   If a resource filename ends in `.gotmpl` it is treated as a Golang template.

   Example: `materia-repo/components/hello/hello.container.gotmpl`

#### **variable**

A Golang template variable. Usually defined as either an `attribute` or in the `defaults` section of a component manifest

#### **Attributes**

A Golang template variable stored encrypted in the repository, like the default `sops` encryption.

   Attributes are usually stored in a subdirectory `materia-repo/attributes`. There are three main types of attributes files:

   `attributes/vault.(toml|age|yml)`: A general list of attributes available to all components, hosts, and roles.

   `attributes/<hostname>.(toml|age|yml)`: Attributes available only to a specific host

   `attributes/<role>.(toml|age|yml)`: Attributes available to a specific role

