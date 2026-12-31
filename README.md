# python-sdk

> [!NOTE]
>
> By default, this version of `dagger.io/sdk/python` targets Dagger engine
> `v1.0.0`. See
> [The engine release a module targets](#the-engine-release-a-module-targets).

A Dagger module for managing Dagger modules that use the Python SDK.

SDK-specific module authoring (scaffolding new modules, language build config,
codegen) lives in modules like this one. The engine drives the SDK
(dagger/dagger#13992): it records a module scope in `dagger.toml`, sets the
workspace cwd to it, and asks this module to generate the complete scope
through `findClientRoot` and `generateScope`. The module writes the manifest and
its own files; the engine owns the workspace bookkeeping.

It uses the engine's native `Workspace` and `ModuleSource` APIs. It uses
`sdkHelpers.moduleManifest` from `dagger/sdk-helpers`.

## What lives here

| Path | What it is |
| --- | --- |
| `python-sdk.dang`, `mod.dang`, `templates/` | authoring: `findClientRoot`, `generateScope`, `mod` (generate, config), templates |
| `sdk/` | the `dagger-io` client library and code generator |
| `runtime/` | the container build both entrypoints share, and a module runtime for a manifest that names it |

Code generation happens at `dagger generate`, which calls `generateScope` for
every recorded scope. It runs the code generator from this repository's `sdk/`
for the module's clients, and the module depends on the `dagger-io` and
`dagger-clients-core` published for its release (see [Published
libraries](#published-libraries)). The runtime never generates: it builds a
module from its **committed** generated files, so there is no codegen step in a
cold `dagger call`, and a module that has not been generated fails with an
actionable error rather than being silently regenerated.

When a managed pre-1.0 `dagger.json` scope is generated, the SDK writes
`dagger-module.toml` and removes `dagger.json`. An unmanaged legacy module keeps
using the Python SDK that is built into the engine.

## How a module runs

A module's manifest names what runs it, and generation follows the manifest.
There are three answers, and a new module gets the first:

| `dagger-module.toml` | What runs the module |
| --- | --- |
| `[entrypoint] source = "./sdk/entrypoint"` | the entrypoint generated into it, with its types baked |
| `[entrypoint] source = <a path in the module>` | a Dang entrypoint of the user's own, kept as written |
| `[runtime] source = <a ref or path>` | a module runtime, which builds and runs the module itself |

This SDK needs an engine `v1.0.0` or later. The container build, which
generation and every module run, groups files with Dang's `groupBy`, which the
beta releases up to `v1.0.0-beta.32` lack. It also reads a scope's settings
through `WorkspaceSDK.scopeSetting`
([dagger/dagger#15084](https://github.com/dagger/dagger/pull/15084)), and needs
an engine that names identifiers by its naming rules and answers for them:
generation asks it how to spell the Python names of the schema's identifiers,
and a module asks it what it named the module's own declarations. An entrypoint
manifest keeps no `engineVersion` (see "The Dagger version of a generated
entrypoint"). The final config and manifest are staged before naming or
main-object selection, so those answers describe the module generation actually
writes.

The SDK declares `engineVersion` v1.0.0. Engines compare only the base version,
so an engine from v1.0.0-beta.18 to v1.0.0-beta.32 does not refuse it for that:
`dagger module init` and `dagger generate` fail while they load the SDK, before
they write anything. To stay on an engine from v1.0.0-beta.26 to
v1.0.0-beta.32, pin `v1.14.1`:
`dagger module install github.com/dagger/python-sdk@v1.14.1`. To stay on one
from v1.0.0-beta.18 to v1.0.0-beta.25, pin `v1.8.0`, and from v1.0.0-beta.14 to
v1.0.0-beta.17, pin `v1.1.1`, the last release that runs there.

An entrypoint served from elsewhere, such as the shared one this repository
used to serve as `dagger.io/sdk/python/entrypoint@v1`, a pin of it or a fork,
is replaced by the generated entrypoint at the module's next
`dagger generate`.

Generating a module that has a manifest already keeps the kind it names:

- `[runtime] source = "python"`, the runtime built into the engine, which this
  SDK wrote before, is replaced by a generated entrypoint, and `engineVersion`
  and `[[dependencies]]` go with it. A module that cannot run on an entrypoint
  moves to the runtime this SDK publishes instead, on the targeted release.
- A `[runtime]` of the user's own is kept as written, with no entrypoint added:
  the engine follows an entrypoint over a runtime, so adding one would take the
  runtime out of the picture. `runtime/` is such a runtime, named by module ref
  or by a path relative to the module.
- A manifest that says which files the module is (`include`, `exclude`) or roots
  it elsewhere (`source` other than `.`) stays on a runtime: an entrypoint takes
  the module's own directory and all of it, and dropping the setting would
  change which files the module is. The runtime it stays on is the one this SDK
  publishes, `dagger.io/sdk/python/runtime@v1`, since the runtime built into the
  engine reads the layout before this one; `--legacy-runtime` asks for it for
  any module. A module on the generated entrypoint gets the libraries outside
  its directory that its `pyproject.toml` names as path sources (see "Files
  outside the module").
- A Dang entrypoint in the module's own files, named by a path, is kept as
  written. One served from elsewhere is replaced by the generated entrypoint.
- `[entrypoint]` and `[runtime]` together are refused, naming both: only one
  thing can run the module.
- `disableDefaultFunctionCaching` and `[codegen]` are refused one at a time:
  the first is a function's own `cache=` on an entrypoint, and the second is
  read by no entrypoint. A `[clients]` table is refused as well: a module's
  clients are its scope's, in `dagger.toml`.

An unmanaged legacy `dagger.json` with `"sdk": {"source": "python"}` still
resolves to the runtime built into the engine (`dagger/dagger`'s
`sdk/python`), which generates bindings at module load.

## The engine release a module targets

Each release of this SDK targets one engine release, `v1.0.0` today.
That release, or the one the setting below pins, is what the SDK generates
for and announces:

- The generated entrypoint declares it to the engine: it sets
  `DAGGER_CLIENT_VERSION` on the exec that starts the module's process, next
  to `DAGGER_MODULE_CALL_DIGEST`. From `v1.0.0-beta.22`, the engine serves that
  release's view to the process.
- Outside a module, the library passes `--version <release>` to the
  `dagger session` it starts, so the engine serves that release's view to the
  program, and provisions that release's CLI when none is on the system. A
  program attached to an existing session, through `DAGGER_SESSION_PORT`,
  announces nothing: it gets the session's version.
- The global client, the dependency clients and a generated `clients/core` are
  read from the running engine in that release's view. An engine older than the
  release serves its own view instead: the first call to a function it lacks
  fails. A module that keeps a runtime of its own uses the version its
  manifest declares.
- Generation also writes it to `sdk/entrypoint/dang.toml`, beside the generated
  entrypoint; see "The Dagger version of a generated entrypoint".

The scope setting `targetVersion`, under
`[sdks.python.scopes."<module path>".settings]` in `dagger.toml`, pins the
release, from `v1.0.0` to the targeted release;
`dagger module init python --target-version <release>` writes it. Any other
value stops generation before it writes anything, with a message that names
the module and says why.

## Published libraries

From `v1.0.0-beta.31` on, a scope depends on the `dagger-io` and
`dagger-clients-core` that PyPI serves for the release it targets, pinned in
its `pyproject.toml` and in each client's, or in `[dependency-groups]` `dev`
when the file has no `[project]` table:

```toml
dependencies = ["dagger-io==1.0.0", "dagger-clients-core==1.0.0"]
```

The code this SDK generates, the clients and the entrypoint, is only
guaranteed with the libraries of the release this SDK targets. A module on a
runtime whose `engineVersion` names an earlier release keeps that release's
libraries, by design; a later one is refused.

The libraries are generated into the scope as before instead:

- when it targets an earlier release, by its `targetVersion` or by the
  `engineVersion` of a runtime its manifest names.
- when it has the temporary global client, `global-client = true`.
- when the setting `generateLibraries` is true, under
  `[sdks.python.scopes."<module path>".settings]` in `dagger.toml`, or for every
  scope under `[modules.python-sdk.settings]`. The library and core then come
  from this SDK and the running engine, and changing the setting converts the
  scope at its next `dagger generate`.

Generation stops, and gives the line that sets `generateLibraries`, when PyPI
does not serve the libraries of the release and, before it writes anything,
when the scope's Python floor rules out the published `dagger-io`.

### Moving an existing scope

At its next `dagger generate`, a scope that moves to the published libraries:

- loses the library in its `sdk/` and its `clients/core/`, and keeps
  `sdk/entrypoint/` and `clients/<name>/`.
- gets the pins in place of any version, extra or marker of `dagger-io` in its
  `pyproject.toml`, and a `uv.lock` locked again.
- needs a `requires-python` that rules out Python before 3.11 wherever uv locks
  it: in a scope without a module, or with a `uv.lock`. `>=3.14` keeps the
  Python a module builds on by default.
- needs a `requirements.lock` compiled again: the one before names the deleted
  directories.
- does not resolve while uv's `exclude-newer` hides the release.
- on the runtime this SDK publishes, needs `dagger lock update` while
  `dagger.lock` pins `dagger.io/sdk/python/runtime@v1` to a release without
  published libraries. A new module on that runtime declares the targeted
  release, and stays on it until its manifest is edited.

## Migrate a module

Migrating takes two commands per module: the engine converts the module's
config, and this SDK generates its scope. Run both from the workspace root,
and take the modules in dependency order, each dependency before the modules
that call it.

1. Install this SDK. The command creates `dagger.toml` if the workspace has
   none:
   ```sh
   dagger module install github.com/dagger/python-sdk
   ```
2. Convert one module's `dagger.json` and record its scope:
   ```sh
   dagger module migrate <path> -y
   ```
3. Generate that scope, before migrating anything that depends on this module:
   ```sh
   dagger generate -y
   ```

Step 2 writes `dagger-module.toml` keeping the legacy shape (`engineVersion`,
`[runtime] source = "python"`, `[[dependencies]]`), removes `dagger.json`, and
records `[sdks.python.scopes."<path>"]` in `dagger.toml` with the module's
dependencies as its clients. Step 3 is what moves the module to this layout:
the manifest keeps only `name` and `[entrypoint]`, the dependencies become
generated clients, the module depends on the SDK libraries, and the version
the pre-1.0 config declared goes, since an entrypoint runs the module on the
engine's own version.

Keep steps 2 and 3 paired, in that order. Converting a module loads its
dependencies as modules, and a dependency that was converted but not yet
generated has no generated files for a runtime to build: that fails with
`generated file "sdk/pyproject.toml" is missing`, naming the dependency.

`dagger workspace migrate` is not a shortcut for the whole repository. It
migrates the workspace config and the modules the workspace installs; a module
of your own is an optional candidate, which it lists as
`dagger module migrate <path>` and then skips, so it can report
"No migration needed" while every module is still pre-1.0. Select them
explicitly, with `--module <path>` repeated, or take them one at a time as
above.

A client loads its target with `serveModule`, which asks the engine for a
module by its manifest, so a target that still has only a `dagger.json` cannot
be served; generation names the target and the command to convert it.

Two shapes keep a module on a runtime rather than an entrypoint: `include` or
`exclude`, which an entrypoint cannot honour because it takes the module's own
directory and all of it, and a `source` other than `.`, which puts the module's
code elsewhere. Generation moves such a module from the runtime built into the
engine, which reads the layout before this one, to the runtime this SDK
publishes, which builds this one:

```toml
# <module>/dagger-module.toml
name = "my-module"
engineVersion = "v1.0.0"
include = ["../shared-package"]

[runtime]
  source = "dagger.io/sdk/python/runtime@v1"
```

A module reference is a legal `[runtime] source`, and so is a path relative to
the module, which is how this repository's e2e checks point at `runtime/` in the
working tree. A module whose `source` is not `.` needs more than the move:
generation writes the scope beside the manifest, and the module builds from
`source`.

Code written against the layout before calls `dag` and `dagger.Container`.
Generation keeps that code working by writing the temporary global client,
`sdk/src/dagger_global/`, and `global-client = true` under `[tool.dagger]`,
when the module is one the builtin runtime ran: its vendored bindings say so
(`sdk/src/dagger/client/gen.py` or `src/dagger_gen.py` with the generator's
header), or its manifest does (a pre-1.0 `dagger.json`, or `[runtime] source =
"python"`). A scope file that already sets `global-client = false` keeps it
off. The global client is temporary: move the code to
`from dagger_clients.core import ...` and turn the flag off.

## The Dagger version of a generated entrypoint

Every generation that writes the generated entrypoint also writes
`sdk/entrypoint/dang.toml`, with the Dang language version and the Dagger
version the module targets: this SDK release's, or the `targetVersion` pin (see
"The engine release a module targets"). The generated `main.dang` sets
`DAGGER_CLIENT_VERSION` to the same version on the exec that starts the module's
process.

```toml
dang = "2.1"

[imports]
  [imports.Dagger]
    dagger = "v1.0.0"
```

Generation loads an existing `sdk/entrypoint/dang.toml` through sdk-helpers,
sets `dang = "2.1"` and the version of the `Dagger` import, and keeps the file's
other settings and imports. The file is written again, so its comments and
formatting are lost. sdk-helpers removes a `path` from the `Dagger` import,
which Dang does not allow beside `dagger`, and refuses a non-empty `endpoint` on
it, which Dang does not allow beside a version. Generation reads no other
`dang.toml`: Dang uses the nearest one, so a `dang.toml` in `sdk/` or the module
directory does not apply to the generated entrypoint. A module that moves to a
runtime or an entrypoint of its own keeps `sdk/entrypoint/dang.toml`, and its
settings are read again if the module moves back.

The two declarations reach an engine in different ways:

- `dang.toml`: [dagger/dagger#14902](https://github.com/dagger/dagger/pull/14902),
  first released in v1.0.0-beta.26, makes an engine take the module's Dagger
  version from the file. Engines up to v1.0.0-beta.25 do not read it. It also
  refuses an entrypoint whose imports declare different Dagger versions, so
  generation stops with that error, and serves v1.0.0-beta.25, the last release
  before the identifier casing cut, to an entrypoint whose `dang.toml` declares
  no Dagger version.
- `DAGGER_CLIENT_VERSION`: [dagger/dagger#14881](https://github.com/dagger/dagger/pull/14881),
  first released in v1.0.0-beta.22, makes an engine serve that version's view to
  the process. Engines up to v1.0.0-beta.21 do not read it.

A module needs to be generated again to get both. Standalone Dang tooling older
than v2.2.0 refuses the file's import.

## Shared entrypoint

Up to `v1.7.0`, this repository served a `ModuleEntrypoint`, written in Dang,
to every Python module as `dagger.io/sdk/python/entrypoint@v1`, before each
module got one generated into it. Later releases no longer carry it, so `@v1`
stops loading it once a release without it is tagged; a module that must keep
it pins a release that has it, such as
`dagger.io/sdk/python/entrypoint@v1.7.0`.

A module whose manifest names it, a pin of it or a fork moves to the generated
entrypoint at its next `dagger generate`, even when the entrypoint no longer
loads: the engine skips loading the module but still generates its scope. The
module must be a scope of this SDK in the workspace's `dagger.toml`; the engine
does not tell a module's SDK from its entrypoint, so `dagger generate` changes
nothing in a module that is not.
`dagger module init python --name <name> --path <dir>` registers such a module
and moves it in one step, keeping its code.

## Static entrypoint

On the shared entrypoint a module's types are discovered by running it: the
engine builds the module's container and starts Python once per session to
register the types, then again for every call. A generated entrypoint computes
them once, at `dagger generate`, and the engine loads them without running
Python. Every new module gets one:

```sh
dagger module init python --name my-module
```

Its manifest names that entrypoint, and `sdk/entrypoint/` sits next to the
SDK files:

| File | What it is |
| --- | --- |
| `types.dang` | the module's types, as a literal list of `TypeDef` values |
| `main.dang` | the `ModuleEntrypoint`: returns the types, and runs calls in the module's container, declaring the targeted engine release to the engine |
| `dang.toml` | the Dang language version and the targeted engine release |
| `build.dang` | the container build, copied from `runtime/build.dang` |
| `workspace_reader.py` | the workspace reader the build runs, copied from `runtime/workspace_reader.py` |

The types come from importing the module in its own container and reading
what its decorators registered, so they are the ones the runtime would
register. They are baked, so a change that alters them — a new function, a
changed argument or return type — is served only after `dagger generate`;
`dagger generate` in CI, which must leave no diff, is what catches a module
that forgot it. A change the types do not describe, such as a function body,
runs as edited.

What a generated entrypoint cannot carry is in the list above: a module whose
manifest says which files it is, or names a runtime, keeps that runtime
instead. There is no `debug` terminal on this path. A function error reaches
the caller as its own error. On an engine that gives the call's process
`DAGGER_FUNCTION_ERROR_PATH`, it keeps its values, such as an exec's exit code
and output, so a caller sees an `ExecError`; on an older engine, only its
message gets past the entrypoint. Either way, an API error keeps the call it
names as its origin.

Generation writes an entrypoint into a module that has none, or whose manifest
names one served from elsewhere, and leaves a Dang entrypoint in the module's
own files alone, so a module on an entrypoint of its own stays there. A module
that names a runtime of its own keeps it. See
[`future/done/static-module-entrypoint.md`](./future/done/static-module-entrypoint.md)
for the design.

## Files outside the module

A generated entrypoint builds the module from its own directory and from the
libraries outside it that the build reads. Generation finds them where uv
needs them, in `pyproject.toml`:

```toml
[tool.uv.sources]
greet = { path = "../../libs/greet", editable = true }
```

`dagger generate` follows each path source outside the module directory, the
path sources of those in turn, and the workspace members outside the module,
and checks them against `uv.lock`. The `sources` function that it writes into
`sdk/entrypoint/main.dang` returns the module directory and the directories it
finds, and the engine loads them with the module: the build installs them, and
a change to a file in them gives a new cache key instead of a stale result. The
module also runs from a Git repository, where the engine reads the files at the
commit.

Generation refuses a path source that is absolute or leaves the workspace, and
a library directory that holds no file or only files that `.gitignore`
ignores. It also refuses an outside library on any entrypoint but the one
generated into the module; a module on a runtime lists such files under
`include` in `dagger-module.toml` instead.

Not loaded in this version:

- a file outside the module that the code opens at call time: the call fails
  with `FileNotFoundError`;
- a hatch `force-include` source outside a library: its build fails with
  "Forced include not found";
- a wheel, a source archive or a symlink outside the module as a path
  source: generation refuses it, so point the path source at a directory
  instead;
- a pip-mode module (`use-uv = false`), and a `-e ../x` line in
  `requirements.lock`.

A local module needs a Git repository above it to load a library outside it.
Run `dagger generate` again after a change to the path sources.

## Package mirrors and private certificate authorities

Generation and the module's build install Python packages from the indexes that
uv reads in the scope: `[[tool.uv.index]]` in `pyproject.toml`, or `[[index]]`
in a `uv.toml` beside it. Name a mirror as the default index and neither
reaches PyPI:

```toml
[[tool.uv.index]]
url = "https://pypi.example.com/simple"
default = true
```

The mirror must serve the files PyPI does: generation checks what it installs
for itself against hashes. A default index must also be readable without
credentials other than those in its URL. Generation has no others, not even
those that a `base-image` holds, so it fails when the default index refuses it.
It passes over any other index that refuses it, such as a private one beside
PyPI. An index at a local path or a `file:` URL serves the module's build only.

Both also trust the certificate authorities that the engine adds to its
containers, those in the engine's `/usr/local/share/ca-certificates`, such as
the one of a proxy that inspects TLS.

## Install

From your workspace root:

```sh
dagger module install github.com/dagger/python-sdk
```

The engine recognizes the SDK interface and records the module as the `python`
SDK in `dagger.toml`. After install, the module is also available in
`dagger call` as `python-sdk`.

Calls that return a `Changeset` will print the diff and prompt you to confirm
before writing anything to your workspace.

## Create a new module

```sh
dagger module init python --name my-module
```

The engine records the module scope in `dagger.toml` and calls this SDK's
`generateScope`, which renders the template, writes `dagger-module.toml`, and
generates the SDK bindings in one step.

The SDK settings below become typed flags on `dagger module init python` and
are persisted on the scope:

```sh
dagger module init python --name my-module --template empty
dagger module init python --name my-module --legacy-runtime
dagger module init python --name my-module --generate-libraries
dagger module init python --name my-module --target-version v1.0.0
dagger module init python --name my-module \
    --python-version 3.13 \
    --use-uv=false \
    --base-image python:3.13-slim
```

`--legacy-runtime` puts the module on the runtime this SDK publishes, as "How
a module runs" describes; without it, a new module gets an entrypoint
generated into it. `--generate-libraries` generates the SDK library and core
into the module, as "Published libraries" describes.

`--template` picks a starter template: `default` (a small working module) when
you pass nothing, or `empty` for a bare object class. `--target-version` pins
the engine release to generate for, as "The engine release a module targets"
describes. The three `pyproject.toml` flags are optional; by default the
template's Python version is used, uv is enabled, and no base image override
is written.

## Configure an existing module

Read the current configuration. Settings that are not explicitly written to
`pyproject.toml` are reported as `null` rather than guessed:

```sh
dagger call python-sdk mod --path my-module config get
```

Select a single value:

```sh
dagger call python-sdk mod --path my-module config get python-version
dagger call python-sdk mod --path my-module config get use-uv
dagger call python-sdk mod --path my-module config get base-image
```

Change one or more values at once (prints a diff to confirm before writing).
Each flag is optional; omitting one leaves that setting untouched:

```sh
dagger call python-sdk mod --path my-module config set \
    --python-version 3.13 \
    --use-uv=false \
    --base-image python:3.13-slim
```

## Generate SDK files

`dagger generate` regenerates every recorded scope. A recorded module can also
be generated on its own:

```sh
dagger call python-sdk mod --path my-module generate
```

`mod` resolves recorded modules by default. For a module root that is not
recorded, pass the module root as `--path` and add `--find-up=false`:

```sh
dagger call python-sdk mod --path my-module --find-up=false generate
```

Either way, `mod` needs the SDK registered under `[sdks]` in `dagger.toml`,
and a `targetVersion` the module's scope records wins over `--target-version`.

## Module clients

Module dependencies are replaced by generated module clients
(`dagger module client add`). A client is declared on its scope in
`dagger.toml`, a module's or a Python project's with a `pyproject.toml` of its
own, and generated as a member of the scope under `clients/<name>/`;
`dagger-module.toml` lists no clients, and the member of a removed client is
deleted.
A client declared by a path within the workspace remains bound by that path
when the workspace is opened from Git.

### Shared clients

A target that two or more scopes declare gets one client, outside them all,
which each of them imports: `dagger generate` writes it once, at
`.dagger/clients/python/<name>/`, `python` being the SDK's name in
`dagger.toml`, and takes the copy out of each scope's `clients/`. Each scope's
`pyproject.toml` depends on the client as before, and takes it from there:

```toml
[project]
dependencies = ["dagger-io==1.0.0", "dagger-clients-core==1.0.0", "dagger-clients-linter"]

[tool.uv.sources]
dagger-clients-linter = { path = "../.dagger/clients/python/linter", editable = true }
```

The code is the same either way, `from dagger_clients.linter import linter`,
and so are the client's files: the shared client is the client each scope had.
A target that only one scope declares stays in that scope. A `pyproject.toml`
without a `[project]` table, the root of a virtual workspace, requires the
shared client in `[dependency-groups] dev`, beside the pins, since it is no
member of the workspace.

- The same target is the same local module path, or the same Git ref, as
  `dagger.toml` records it: two scopes that record `github.com/org/mod` share
  its client, which binds the version the ref resolved to and follows it when
  `dagger module client update` or `dagger lock update` moves it, while a
  scope that records a version, `github.com/org/mod@main` or even the one the
  other record resolves to, has a client of its own.
- A shared client stays shared while a scope still declares its target, even a
  single one. The generation of the last scope that drops it deletes it.
- A scope shares a client only when it can import one from outside it: it
  depends on the published libraries (see "Published libraries"), and a module
  among them runs on the entrypoint generated into it, which loads the shared
  client as any library outside the module (see "Files outside the module"),
  so the Git repository above the module must hold the shared directory, and
  builds with uv from its `pyproject.toml`, not with pip
  (`use-uv = false`), nor from a `requirements.lock` without a `uv.lock`. Any
  other scope keeps its own copy, and does not count toward the two.
- `dagger generate` moves a client from a scope to the shared directory, and
  back into a scope that can no longer import it, and a second
  `dagger generate` changes nothing.
  `dagger module client add` and `rm` generate only their own scope, so the
  other scopes follow at the next `dagger generate` from the workspace root.

The setting `sharedClientsPath`, under `[modules.python-sdk.settings]` in
`dagger.toml`, puts the shared clients in another directory, from the
workspace root. The next `dagger generate` from the workspace root moves them
there in one run: each scope it generates deletes the clients where the
setting put them before, so a scope that a generation from a subdirectory
leaves out imports a deleted client until it is generated too. The setting
applies to the whole workspace: generation refuses a path that is absolute or
leaves the workspace, and a scope whose settings put the clients it shares
elsewhere than the scopes it shares them with.

Generation also refuses, before it writes anything, a directory at the shared
path that is no generated client, scopes that would generate one shared client
for different releases (`targetVersion`), and two targets of one name that
would land in one directory. A project that `dagger generate` no longer
generates, such as a scope whose last client was removed by hand from
`dagger.toml`, keeps the shared client it still imports. The shared directory
holds no scope, so no client is added from it, unless a scope recorded at the
workspace root holds it: `dagger module client add` then adds the client to
that scope, as from any directory inside it.

## Released libraries

dagger/dagger publishes two distributions at each of its releases, at the
release's version, built by this module's `libraries.dist`: `dagger-io`, the
SDK library without the generated API, and `dagger-clients-core`, the core
client, which pins that `dagger-io`. A script outside a module installs the
core client with `pip install dagger-clients-core`, imports it with
`from dagger_clients.core import core`, and calls `core().container()`.

## Test

```sh
dagger check
```

It runs the e2e checks on the engine that runs them. AGENTS.md has the
commands that run them by name.
