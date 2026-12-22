package main

import (
	"os"
	"strings"
	"testing"
)

func boolPtr(b bool) *bool { return &b }

const scopeTemplate = `[project]
name = "my-module"
version = "0.1.0"
requires-python = ">=3.14"
dependencies = ["dagger-io", "dagger-clients-core"]

[build-system]
requires = ["uv_build>=0.8.4,<0.12.0"]
build-backend = "uv_build"

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`

func coreOnly() scopeEdit {
	return scopeEdit{
		Members:      []string{"sdk", "clients/core"},
		Sources:      []string{"dagger-io", "dagger-clients-core"},
		Dependencies: []string{"dagger-clients-core"},
	}
}

func withLinter() scopeEdit {
	e := coreOnly()
	e.Members = append(e.Members, "clients/linter")
	e.Sources = append(e.Sources, "dagger-clients-linter")
	e.Dependencies = append(e.Dependencies, "dagger-clients-linter")
	return e
}

func mustEdit(t *testing.T, src string, edit scopeEdit) string {
	t.Helper()
	out, err := editScope([]byte(src), edit)
	if err != nil {
		t.Fatalf("editScope: %v\ninput:\n%s", err, src)
	}
	return string(out)
}

func TestEditScopeKeepsAMatchingFileByteForByte(t *testing.T) {
	if got := mustEdit(t, scopeTemplate, coreOnly()); got != scopeTemplate {
		t.Errorf("a file that already matches was rewritten:\n%s", got)
	}
}

func published() scopeEdit {
	return scopeEdit{
		Stale:        []string{"sdk", "clients/core"},
		Dependencies: []string{"dagger-io==1.0.0-beta.31", "dagger-clients-core==1.0.0-beta.31"},
	}
}

func TestEditScopeMovesToPublishedLibrariesAndBack(t *testing.T) {
	pinned := `[project]
name = "my-module"
version = "0.1.0"
requires-python = ">=3.14"
dependencies = ["dagger-io==1.0.0-beta.31", "dagger-clients-core==1.0.0-beta.31"]

[build-system]
requires = ["uv_build>=0.8.4,<0.12.0"]
build-backend = "uv_build"

[tool.uv.workspace]
members = []

[tool.uv.sources]
`
	if got := mustEdit(t, scopeTemplate, published()); got != pinned {
		t.Errorf("got:\n%s\nwant:\n%s", got, pinned)
	}
	if got := mustEdit(t, pinned, published()); got != pinned {
		t.Errorf("a file that already matches was rewritten:\n%s", got)
	}
	if got := mustEdit(t, pinned, coreOnly()); got != scopeTemplate {
		t.Errorf("got:\n%s\nwant:\n%s", got, scopeTemplate)
	}
	moved := published()
	moved.Dependencies = []string{"dagger-io==1.0.0-beta.32", "dagger-clients-core==1.0.0-beta.32"}
	if got := mustEdit(t, pinned, moved); got != strings.ReplaceAll(pinned, "beta.31", "beta.32") {
		t.Errorf("the pins did not follow the target:\n%s", got)
	}
}

func TestEditScopePinsInPlace(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = [
    # "dagger-io" comes from Dagger
    'Dagger_IO >=0.18',  # the user's range
    "httpx>=0.27",
    "dagger-clients-core"  # no trailing comma
]
`
	want := `[project]
name = "my-module"
dependencies = [
    # "dagger-io" comes from Dagger
    "dagger-io==1.0.0-beta.31",  # the user's range
    "httpx>=0.27",
    "dagger-clients-core==1.0.0-beta.31"  # no trailing comma
]

[tool.uv.workspace]
members = []
`
	if got := mustEdit(t, src, published()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeKeepsTheUsersVersionOnGeneratedLibraries(t *testing.T) {
	for _, version := range []string{">=0.18", "==0.21.12"} {
		src := strings.Replace(scopeTemplate, `"dagger-io"`, `"dagger-io`+version+`"`, 1)
		if got := mustEdit(t, src, coreOnly()); got != src {
			t.Errorf("the user's version was changed:\n%s", got)
		}
	}
}

func TestEditScopeAddsAClient(t *testing.T) {
	got := mustEdit(t, scopeTemplate, withLinter())
	want := `[project]
name = "my-module"
version = "0.1.0"
requires-python = ">=3.14"
dependencies = ["dagger-io", "dagger-clients-core", "dagger-clients-linter"]

[build-system]
requires = ["uv_build>=0.8.4,<0.12.0"]
build-backend = "uv_build"

[tool.uv.workspace]
members = ["sdk", "clients/core", "clients/linter"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
dagger-clients-linter = { workspace = true }
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeRemovesAClientAndKeepsTheUsersEntries(t *testing.T) {
	src := `# the user's comment stays
[project]
name = "my-module"
dependencies = [
    "dagger-io",
    "dagger-clients-core",
    "dagger-clients-old",
    "httpx>=0.27",  # the user's own dependency
]

[tool.uv.workspace]
members = ["sdk", "clients/core", "clients/old", "tools/mine", "clients/tools"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
dagger-clients-old = { workspace = true }
mine = { workspace = true }
tools = { workspace = true }

[tool.mine]
answer = 42
`
	want := `# the user's comment stays
[project]
name = "my-module"
dependencies = [
    "dagger-io",
    "dagger-clients-core",
    "httpx>=0.27",  # the user's own dependency
]

[tool.uv.workspace]
members = ["sdk", "clients/core", "tools/mine", "clients/tools"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
mine = { workspace = true }
tools = { workspace = true }

[tool.mine]
answer = 42
`
	// clients/old carried the generated marker; clients/tools is the user's
	// own member, in the same directory, and stays.
	edit := coreOnly()
	edit.Stale = []string{"clients/old"}
	if got := mustEdit(t, src, edit); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A member under clients/ is removed only when the caller names it stale:
// the marker in its directory is what makes it generation's.
func TestEditScopeKeepsAnUnnamedMemberUnderClients(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = ["dagger-io", "dagger-clients-core"]

[tool.uv.workspace]
members = ["sdk", "clients/core", "clients/tools", "clients/*"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`
	if got := mustEdit(t, src, coreOnly()); got != src {
		t.Errorf("a member generation did not make was touched:\n%s", got)
	}
}

func TestEditScopeAppendsToAMultiLineArrayInItsStyle(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = [
  "dagger-io",
  "dagger-clients-core",
]

[tool.uv.workspace]
members = [
  "sdk",
  "clients/core",
]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`
	want := `[project]
name = "my-module"
dependencies = [
  "dagger-io",
  "dagger-clients-core",
  "dagger-clients-linter",
]

[tool.uv.workspace]
members = [
  "sdk",
  "clients/core",
  "clients/linter",
]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
dagger-clients-linter = { workspace = true }
`
	if got := mustEdit(t, src, withLinter()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeReplacesTheVendoredSourceAndAddsTheTables(t *testing.T) {
	src := `[project]
name = "my-module"
version = "0.1.0"
requires-python = ">=3.14"
dependencies = ["dagger-io"]

[build-system]
requires = ["uv_build>=0.8.4,<0.12.0"]
build-backend = "uv_build"

[tool.uv.sources]
dagger-io = { path = "sdk", editable = true }
`
	want := `[project]
name = "my-module"
version = "0.1.0"
requires-python = ">=3.14"
dependencies = ["dagger-io", "dagger-clients-core"]

[build-system]
requires = ["uv_build>=0.8.4,<0.12.0"]
build-backend = "uv_build"

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }

[tool.uv.workspace]
members = ["sdk", "clients/core"]
`
	if got := mustEdit(t, src, coreOnly()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeWritesAnEmptyFile(t *testing.T) {
	want := `[tool.uv.workspace]
members = ["sdk", "clients/core", "clients/linter"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
dagger-clients-linter = { workspace = true }
`
	if got := mustEdit(t, "", withLinter()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeWritesNoDependencyWithoutAProject(t *testing.T) {
	src := `[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`
	got := mustEdit(t, src, withLinter())
	if strings.Contains(got, "[project]") || strings.Contains(got, "dependencies") {
		t.Errorf("a project table was invented:\n%s", got)
	}
	if !strings.Contains(got, `"clients/linter"`) || !strings.Contains(got, "dagger-clients-linter = { workspace = true }") {
		t.Errorf("the member or its source is missing:\n%s", got)
	}
}

func TestEditScopeAddsAMissingKeyToAnExistingTable(t *testing.T) {
	src := `[project]
name = "my-module"

[tool.uv.workspace]
# nothing yet

[tool.uv.sources]
`
	want := `[project]
name = "my-module"
dependencies = ["dagger-clients-core"]

[tool.uv.workspace]
# nothing yet
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`
	if got := mustEdit(t, src, coreOnly()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeGlobalClientFlag(t *testing.T) {
	on := coreOnly()
	on.GlobalClient = boolPtr(true)
	got := mustEdit(t, scopeTemplate, on)
	if !strings.HasSuffix(got, "\n[tool.dagger]\nglobal-client = true\n") {
		t.Errorf("the flag was not appended:\n%s", got)
	}
	if got != mustEdit(t, got, on) {
		t.Errorf("setting the flag twice changed the file")
	}

	indented := `[project]
name = "my-module"
dependencies = ["dagger-clients-core"]

  [tool.dagger]  # indented, with a trailing comment
  use-uv = false

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`
	got = mustEdit(t, indented, on)
	if !strings.Contains(got, "  use-uv = false\n  global-client = true\n") {
		t.Errorf("the flag did not join the existing table:\n%s", got)
	}

	off := coreOnly()
	off.GlobalClient = boolPtr(false)
	if got = mustEdit(t, got, off); got != indented {
		t.Errorf("clearing the flag did not restore the file:\n%s", got)
	}
	// Clearing prunes a table the flag alone kept.
	if got = mustEdit(t, mustEdit(t, scopeTemplate, on), off); got != scopeTemplate {
		t.Errorf("clearing the flag left the table behind:\n%s", got)
	}

	// nil leaves whatever is there.
	if got = mustEdit(t, mustEdit(t, scopeTemplate, on), coreOnly()); !strings.Contains(got, "global-client = true") {
		t.Errorf("an unset flag touched the file:\n%s", got)
	}
}

func TestEditScopeRefusesALayoutItCannotEdit(t *testing.T) {
	src := `[project]
name = "my-module"

[tool.uv]
workspace = { members = ["sdk"] }
`
	_, err := editScope([]byte(src), coreOnly())
	if err == nil {
		t.Error("an inline workspace table was edited silently")
	} else if !strings.Contains(err.Error(), workspaceForm) {
		t.Errorf("the refusal does not say what to write: %v", err)
	}
	for name, src := range map[string]string{
		"inline sources": "[project]\nname = \"x\"\n\n[tool.uv]\nsources = { dagger-io = { path = \"sdk\" } }\n",
		"dotted members": "[project]\nname = \"x\"\n\n[tool]\nuv.workspace.members = [\"sdk\"]\n",
	} {
		if _, err := editScope([]byte(src), coreOnly()); err == nil {
			t.Errorf("%s: edited silently", name)
		} else if !strings.Contains(err.Error(), workspaceForm) || !strings.Contains(err.Error(), sourcesForm) {
			t.Errorf("%s: the refusal does not say what to write: %v", name, err)
		}
	}
	if _, err := editScope([]byte("not = toml = at all\n"), coreOnly()); err == nil {
		t.Error("an unparsable file was edited")
	}
}

func TestEditScopeOwnsOnlyItsNames(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = ["dagger-io", "dagger-clients-core", "dagger-clients-linter>=0.0.0"]

[tool.uv.workspace]
members = ["sdk", "clients/core", "clients/linter/"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
"dagger-clients-linter" = { workspace = true }
`
	// A pinned dependency and a quoted or slash-terminated entry are the
	// same member, so nothing is added twice.
	if got := mustEdit(t, src, withLinter()); got != src {
		t.Errorf("entries were duplicated:\n%s", got)
	}
}

func TestEditScopeReadsNoHeaderInsideAValue(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = ["dagger-clients-core"]

[tool.mine]
snippet = """
[tool.uv.sources]
dagger-clients-fake = { workspace = true }
"""
matrix = [
  ["a", "b"],
]

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
`
	got := mustEdit(t, src, withLinter())
	want := strings.Replace(src, "members = [\"sdk\", \"clients/core\"]", "members = [\"sdk\", \"clients/core\", \"clients/linter\"]", 1)
	want = strings.Replace(want, "dependencies = [\"dagger-clients-core\"]", "dependencies = [\"dagger-clients-core\", \"dagger-clients-linter\"]", 1)
	want += "dagger-clients-linter = { workspace = true }\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeClearingTheFlagKeepsTheUsersComment(t *testing.T) {
	src := scopeTemplate + "\n[tool.dagger]\n# keep the global client until the lint module migrates\n"
	on := coreOnly()
	on.GlobalClient = boolPtr(true)
	off := coreOnly()
	off.GlobalClient = boolPtr(false)
	if got := mustEdit(t, mustEdit(t, src, on), off); got != src {
		t.Errorf("clearing the flag did not restore the file:\n%s", got)
	}
}

func TestEditScopeClearingTheFlagKeepsWhatFollowsTheTable(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = ["dagger-clients-core"]

[tool.dagger]
global-client = true

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }


`
	off := coreOnly()
	off.GlobalClient = boolPtr(false)
	want := strings.Replace(src, "[tool.dagger]\nglobal-client = true\n\n", "", 1)
	if got := mustEdit(t, src, off); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestEditScopeEditsSourcesWrittenAsTables(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = ["dagger-io", "dagger-clients-core", "dagger-clients-old"]

[tool.uv.workspace]
members = ['sdk', 'clients/core', 'clients/old']

[tool.uv.sources.dagger-io]
path = "sdk"
editable = true

[tool.uv.sources."dagger-clients-core"]
workspace = true

[tool.uv.sources.dagger-clients-old]
workspace = true

[tool.uv.sources.mine]
path = "../mine"

[tool.mine]
answer = 42
`
	want := `[project]
name = "my-module"
dependencies = ["dagger-io", "dagger-clients-core", "dagger-clients-linter"]

[tool.uv.workspace]
members = ['sdk', 'clients/core', "clients/linter"]

[tool.uv.sources.dagger-io]
workspace = true

[tool.uv.sources."dagger-clients-core"]
workspace = true

[tool.uv.sources.mine]
path = "../mine"

[tool.uv.sources.dagger-clients-linter]
workspace = true

[tool.mine]
answer = 42
`
	edit := withLinter()
	edit.Stale = []string{"clients/old"}
	got := mustEdit(t, src, edit)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := mustEdit(t, got, withLinter()); again != got {
		t.Errorf("a second edit changed the file:\n%s", again)
	}
}

// A comment after an element's comma is on that element's line: removing the
// next element keeps it, and removing the element takes it along.
func TestEditScopeKeepsACommentWithItsLine(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"the next element goes": {
			src: `dependencies = [
  "httpx", # keep: this documents the user's dependency
  "dagger-clients-old",
]`,
			want: `dependencies = [
  "httpx", # keep: this documents the user's dependency
]`,
		},
		"the element goes with its comment": {
			src: `dependencies = [
  "httpx", # the user's
  "dagger-clients-old", # generated
  "rich",  # the user's too
]`,
			want: `dependencies = [
  "httpx", # the user's
  "rich",  # the user's too
]`,
		},
		"the last element, without a trailing comma": {
			src: `dependencies = [ # the bracket's
  "httpx", # the user's
  "dagger-clients-old"  # generated
]`,
			want: `dependencies = [ # the bracket's
  "httpx", # the user's
]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			src := "[project]\nname = \"x\"\n" + tc.src + "\n"
			edit := scopeEdit{Members: []string{"sdk"}, Sources: []string{"dagger-io"}}
			got := mustEdit(t, src, edit)
			want := "[project]\nname = \"x\"\n" + tc.want + "\n"
			if !strings.HasPrefix(got, want) {
				t.Errorf("got:\n%s\nwant it to start with:\n%s", got, want)
			}
		})
	}
}

func TestEditScopeAddsToAnEmptyMultiLineArray(t *testing.T) {
	src := "[project]\nname = \"x\"\ndependencies = [\n]\n"
	edit := scopeEdit{Members: []string{"sdk"}, Sources: []string{"dagger-io"}, Dependencies: []string{"dagger-clients-core"}}
	got := mustEdit(t, src, edit)
	if !strings.Contains(got, "dependencies = [\n    \"dagger-clients-core\",\n]\n") {
		t.Errorf("got:\n%s", got)
	}
}

func TestEditScopeReadsDottedSourceKeys(t *testing.T) {
	head := `[project]
name = "my-module"
dependencies = ["dagger-io", "dagger-clients-core"]

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
`
	kept := head + `dagger-io.workspace = true
"dagger-clients-core" . workspace = true  # spaced and quoted
mine.path = "../mine"
`
	if got := mustEdit(t, kept, coreOnly()); got != kept {
		t.Errorf("a dotted workspace source was rewritten:\n%s", got)
	}

	vendored := head + `dagger-io.path = "sdk"
dagger-io.editable = true
dagger-clients-core.workspace = true
dagger-clients-old.workspace = true
mine.path = "../mine"
`
	want := head + `dagger-clients-core.workspace = true
mine.path = "../mine"
dagger-io = { workspace = true }
`
	if got := mustEdit(t, vendored, coreOnly()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeUnpinsHoweverThePinIsWritten(t *testing.T) {
	src := strings.Replace(mustEdit(t, scopeTemplate, published()),
		`"dagger-io==1.0.0-beta.31", "dagger-clients-core==1.0.0-beta.31"`,
		`"dagger-io == 1.0.0-beta.31", "dagger-clients-core==1.0.0-beta.31 ; python_version >= '3.11'"`, 1)
	if got := mustEdit(t, src, coreOnly()); got != scopeTemplate {
		t.Errorf("got:\n%s\nwant:\n%s", got, scopeTemplate)
	}
}

func TestEditScopePinsWithoutAProject(t *testing.T) {
	want := `[tool.uv.workspace]
members = []

[dependency-groups]
dev = ["dagger-io==1.0.0-beta.31", "dagger-clients-core==1.0.0-beta.31"]
`
	got := mustEdit(t, "", published())
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := mustEdit(t, got, published()); again != got {
		t.Errorf("a second edit changed the file:\n%s", again)
	}
	if back := mustEdit(t, got, coreOnly()); strings.Contains(back, "==") {
		t.Errorf("a pin survived the move to generated libraries:\n%s", back)
	}
}

func TestEditScopeKeepsCommentsOfADroppedSourceTable(t *testing.T) {
	src := scopeTemplate + `
[tool.uv.sources.dagger-clients-old]
# generated for the old client
workspace = true

# Keep in sync with CI
# do not remove

[tool.ruff]
line-length = 100
`
	edit := coreOnly()
	edit.Stale = []string{"clients/old"}
	got := mustEdit(t, src, edit)
	want := scopeTemplate + `
# generated for the old client

# Keep in sync with CI
# do not remove

[tool.ruff]
line-length = 100
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditScopeDropsAMultiLineSource(t *testing.T) {
	src := strings.Replace(scopeTemplate, "dagger-clients-core = { workspace = true }\n", `dagger-clients-core = { workspace = true }
dagger-clients-old = [
    { workspace = true, marker = "sys_platform == 'linux'" },
    { workspace = true, marker = "sys_platform != 'linux'" },
]
mine = { path = "../mine" }
`, 1)
	edit := coreOnly()
	edit.Stale = []string{"clients/old"}
	got := mustEdit(t, src, edit)
	if want := strings.Replace(scopeTemplate, "dagger-clients-core = { workspace = true }\n", "dagger-clients-core = { workspace = true }\nmine = { path = \"../mine\" }\n", 1); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A client other scopes share is no member: its source is a path to it, and
// moving between a member and a path source in either direction leaves the
// file the other edit would write.
func TestEditScopeMovesAClientToASharedPathAndBack(t *testing.T) {
	local := mustEdit(t, scopeTemplate, withLinter())
	shared := coreOnly()
	shared.Stale = []string{"clients/linter"}
	shared.PathSources = []pathSource{{Name: "dagger-clients-linter", Path: "../.dagger/clients/python/linter"}}
	shared.Dependencies = append(shared.Dependencies, "dagger-clients-linter")
	want := `[project]
name = "my-module"
version = "0.1.0"
requires-python = ">=3.14"
dependencies = ["dagger-io", "dagger-clients-core", "dagger-clients-linter"]

[build-system]
requires = ["uv_build>=0.8.4,<0.12.0"]
build-backend = "uv_build"

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
dagger-clients-linter = { path = "../.dagger/clients/python/linter", editable = true }
`
	got := mustEdit(t, local, shared)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := mustEdit(t, got, shared); again != got {
		t.Errorf("a second edit changed the file:\n%s", again)
	}
	if fresh := mustEdit(t, scopeTemplate, shared); fresh != want {
		t.Errorf("a scope that never had the client got:\n%s\nwant:\n%s", fresh, want)
	}
	moved := shared
	moved.PathSources = []pathSource{{Name: "dagger-clients-linter", Path: "../shared/linter"}}
	if got := mustEdit(t, want, moved); got != strings.Replace(want, "../.dagger/clients/python/linter", "../shared/linter", 1) {
		t.Errorf("the path did not follow the shared location:\n%s", got)
	}
	back := withLinter()
	if got := mustEdit(t, want, back); got != local {
		t.Errorf("moving back got:\n%s\nwant:\n%s", got, local)
	}
	gone := coreOnly()
	if got := mustEdit(t, want, gone); got != scopeTemplate {
		t.Errorf("removing the shared client got:\n%s\nwant:\n%s", got, scopeTemplate)
	}
}

func TestEditScopeWritesAPathSourceInTheFilesStyle(t *testing.T) {
	src := `[project]
name = "my-module"
dependencies = ["dagger-io", "dagger-clients-core", "dagger-clients-linter"]

[tool.uv.workspace]
members = ["sdk", "clients/core", "clients/linter"]

[tool.uv.sources.dagger-io]
workspace = true

[tool.uv.sources.dagger-clients-core]
workspace = true

[tool.uv.sources.dagger-clients-linter]
workspace = true
`
	edit := coreOnly()
	edit.Stale = []string{"clients/linter"}
	edit.PathSources = []pathSource{{Name: "dagger-clients-linter", Path: "../shared/linter"}}
	edit.Dependencies = append(edit.Dependencies, "dagger-clients-linter")
	got := mustEdit(t, src, edit)
	want := strings.Replace(src, `members = ["sdk", "clients/core", "clients/linter"]`, `members = ["sdk", "clients/core"]`, 1)
	want = strings.Replace(want, "[tool.uv.sources.dagger-clients-linter]\nworkspace = true\n", "[tool.uv.sources.dagger-clients-linter]\npath = \"../shared/linter\"\neditable = true\n", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := mustEdit(t, got, edit); again != got {
		t.Errorf("a second edit changed the file:\n%s", again)
	}

	dotted := `[project]
name = "my-module"
dependencies = ["dagger-clients-core"]

[tool.uv.workspace]
members = ["sdk", "clients/core"]

[tool.uv.sources]
dagger-io.workspace = true
dagger-clients-core.workspace = true
dagger-clients-linter.workspace = true
`
	got = mustEdit(t, dotted, edit)
	if !strings.Contains(got, "dagger-clients-linter = { path = \"../shared/linter\", editable = true }\n") || strings.Contains(got, "dagger-clients-linter.workspace") {
		t.Errorf("a dotted source was not written as the path source:\n%s", got)
	}
}

// A root with no [project] installs its members and its dev group, so a
// shared client, which is no member, is required there; the requirement goes
// when the client is no longer shared, and nothing of the user's goes with it.
func TestEditScopeRequiresASharedClientWithoutAProject(t *testing.T) {
	local := published()
	local.Members = []string{"clients/linter"}
	local.Sources = []string{"dagger-clients-linter"}
	local.Dependencies = append(local.Dependencies, "dagger-clients-linter")
	withLocal := mustEdit(t, "[dependency-groups]\ndev = [\"pytest\"]\n", local)
	if strings.Contains(withLocal, "dev = [\"pytest\", \"dagger-io==1.0.0-beta.31\", \"dagger-clients-core==1.0.0-beta.31\", \"dagger-clients-linter\"]") {
		t.Errorf("a client that is a member was required in the dev group:\n%s", withLocal)
	}
	shared := published()
	shared.Stale = append(shared.Stale, "clients/linter")
	shared.PathSources = []pathSource{{Name: "dagger-clients-linter", Path: "../shared/linter"}}
	shared.Dependencies = append(shared.Dependencies, "dagger-clients-linter")
	got := mustEdit(t, withLocal, shared)
	want := `[dependency-groups]
dev = ["pytest", "dagger-io==1.0.0-beta.31", "dagger-clients-core==1.0.0-beta.31", "dagger-clients-linter"]

[tool.uv.workspace]
members = []

[tool.uv.sources]
dagger-clients-linter = { path = "../shared/linter", editable = true }
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := mustEdit(t, got, shared); again != got {
		t.Errorf("a second edit changed the file:\n%s", again)
	}
	back := mustEdit(t, got, local)
	if back != withLocal {
		t.Errorf("moving the client back got:\n%s\nwant:\n%s", back, withLocal)
	}
	gone := mustEdit(t, got, published())
	if strings.Contains(gone, "dagger-clients-linter") || !strings.Contains(gone, "\"pytest\"") {
		t.Errorf("removing the shared client got:\n%s", gone)
	}
}

func TestEditScopeRefusesABadPathSourceFlag(t *testing.T) {
	file := t.TempDir() + "/pyproject.toml"
	if err := os.WriteFile(file, []byte(scopeTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"edit-scope", file, "--path-source", "dagger-clients-x"})
	if err == nil || !strings.Contains(err.Error(), "NAME=PATH") {
		t.Errorf("got %v, want a refusal of a --path-source without a path", err)
	}
	if err := run([]string{"edit-scope", file, "--member", "sdk", "--member", "clients/core", "--source", "dagger-io", "--source", "dagger-clients-core",
		"--dependency", "dagger-clients-core", "--dependency", "dagger-clients-x", "--path-source", "dagger-clients-x=../shared/x"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "dagger-clients-x = { path = \"../shared/x\", editable = true }\n") {
		t.Errorf("the flag did not write the path source:\n%s", data)
	}
}

func TestEditScopeRefusesDottedDependencyGroups(t *testing.T) {
	_, err := editScope([]byte("dependency-groups.dev = [\"pytest\"]\n\n[tool.uv.workspace]\nmembers = []\n"), published())
	if err == nil || !strings.Contains(err.Error(), "[dependency-groups]") {
		t.Errorf("got %v, want a refusal naming [dependency-groups]", err)
	}
}
