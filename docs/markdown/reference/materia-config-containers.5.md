---
title: MATERIA-CONFIG-CONTAINERS
section: 5
header: User Manual
footer: materia 0.8.1
date: October 2026
author: stryan
---

## Name
materia-config-containers - Materia containers configuration settings

## Synopsis

`/etc/materia/config.toml`, `$MATERIA_CONTAINERS__<option-name>`

## Description

Adjust how Materia interacts with Podman, such as how secrets are prefixed.

## Options

Presented in `environmental variable`/**TOML config line option** format.

#### `MATERIA_CONTAINERS__SECRETS_PREFIX`/**containers.secrets_prefix**

Sets the prefix Materia prepends to Podman secrets it manages. Defaults to `materia-`

#### `MATERIA_CONTAINERS__COMPRESSION`/**containers.compression**

If set, volumes created by a dump action or volume migration will be compressed with this format.

Valid options: "gzip", "gz" or "zstd".

Volume dump files are in the format `volumename-volume.tar(.gz/.zst)`.
