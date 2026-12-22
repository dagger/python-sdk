package main

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// referrers lists the directories, relative to tree, of the pyproject.toml
// files under tree that name dir as uv reads them: by a [tool.uv.sources]
// path, or as a [tool.uv.workspace] member. tree holds pyproject.toml files
// at their workspace paths and dir is a path in it. The files in dir and
// under it are not counted: a project does not refer to itself. A file that
// does not parse refers to nothing, since uv could not read it either.
func referrers(tree, dir string) ([]string, error) {
	dir = path.Clean(dir)
	var found []string
	err := filepath.WalkDir(tree, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() != "pyproject.toml" {
			return nil
		}
		rel, err := filepath.Rel(tree, filepath.Dir(file))
		if err != nil {
			return err
		}
		project := filepath.ToSlash(rel)
		if _, inside := within(dir, project); inside {
			return nil
		}
		doc, err := readProject(tree, project)
		if err != nil || doc == nil {
			return nil
		}
		if refersTo(tree, project, doc, dir) {
			found = append(found, project)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(found)
	return found, nil
}

// refersTo reports whether the project at project of tree names target by a
// path source or a workspace member.
func refersTo(tree, project string, doc map[string]any, target string) bool {
	uv := table(table(doc, "tool"), "uv")
	for _, entry := range table(uv, "sources") {
		for _, source := range sourceTables(entry) {
			if p, ok := source["path"].(string); ok && !path.IsAbs(p) && path.Join(project, p) == target {
				return true
			}
		}
	}
	for _, pattern := range stringList(table(uv, "workspace")["members"]) {
		if path.IsAbs(pattern) {
			continue
		}
		if path.Join(project, pattern) == target {
			return true
		}
		matches, err := filepath.Glob(filepath.Join(tree, project, pattern))
		if err != nil {
			continue
		}
		for _, m := range matches {
			rel, err := filepath.Rel(tree, m)
			if err == nil && filepath.ToSlash(rel) == target {
				return true
			}
		}
	}
	return false
}

// wasShared reports whether a scope file imports a distribution of the SDK's
// by a path source: a client other scopes share.
func wasShared(doc map[string]any, name string) bool {
	for _, line := range strings.Split(pathSources(doc), "\n") {
		if shared, _, ok := strings.Cut(line, "\t"); ok && shared == normalizeDistribution(name) {
			return true
		}
	}
	return false
}

// pathSources lists the path sources of the distributions the SDK owns,
// dagger-clients-*, one "<name>\t<path>" line each, as a scope file writes
// them: the shared clients the scope imports.
func pathSources(doc map[string]any) string {
	sources := table(table(table(doc, "tool"), "uv"), "sources")
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	var out strings.Builder
	for _, name := range names {
		if !ownedDependency(normalizeDistribution(name)) {
			continue
		}
		for _, source := range sourceTables(sources[name]) {
			if p, ok := source["path"].(string); ok && !strings.ContainsAny(p, "\t\n") {
				fmt.Fprintf(&out, "%s\t%s\n", normalizeDistribution(name), p)
			}
		}
	}
	return out.String()
}
