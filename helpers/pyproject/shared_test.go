package main

import (
	"reflect"
	"testing"
)

const sharedMember = "[project]\nname = \"dagger-clients-lint\"\n\n[tool.dagger]\ngenerated = \"client\"\n"

func TestReferrersFindsThePathSourcesAndMembersOfAShared(t *testing.T) {
	tree := writeTree(t, map[string]string{
		".dagger/clients/python/lint/pyproject.toml":        sharedMember,
		"a/pyproject.toml":                                  "[tool.uv.sources]\ndagger-clients-lint = { path = \"../.dagger/clients/python/lint\", editable = true }\n",
		"deep/b/pyproject.toml":                             "[tool.uv.workspace]\nmembers = [\"../../.dagger/clients/python/*\"]\n",
		"pyproject.toml":                                    "[tool.uv.sources]\ndagger-clients-lint = [\n  { path = \".dagger/clients/python/lint\", marker = \"sys_platform == 'linux'\" },\n]\n",
		"c/pyproject.toml":                                  "[tool.uv.sources]\ndagger-clients-lint = { path = \"../.dagger/clients/python/other\" }\n",
		"d/pyproject.toml":                                  "[tool.uv.sources]\nlint = { path = \"/abs/.dagger/clients/python/lint\" }\n",
		"broken/pyproject.toml":                             "[tool.uv.sources\n",
		".dagger/clients/python/lint/nested/pyproject.toml": "[tool.uv.sources]\nx = { path = \"..\" }\n",
	})
	got, err := referrers(tree, ".dagger/clients/python/lint")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".", "a", "deep/b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	none, err := referrers(tree, ".dagger/clients/python/gone")
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Errorf("a directory nothing names has referrers: %q", none)
	}
}

func TestPathSourcesListsTheOwnedOnes(t *testing.T) {
	doc, err := load([]byte(`[tool.uv.sources]
dagger-io = { workspace = true }
dagger-clients-core = { workspace = true }
dagger_clients_lint = { path = "../.dagger/clients/python/lint", editable = true }
dagger-clients-glow = { workspace = true }
mine = { path = "../mine" }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pathSources(doc), "dagger-clients-lint\t../.dagger/clients/python/lint\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
