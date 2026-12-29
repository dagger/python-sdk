package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// indexConfig returns, as a uv.toml, where the scope in dir has uv find
// packages: its indexes, and what uv needs to use them. It is empty for a
// scope that names no index. As uv does, it reads the scope's uv.toml when
// there is one, and [tool.uv] of its pyproject.toml otherwise.
//
// An index at a path is left out: the path is relative to the scope, whose
// files aren't where this configuration is read.
func indexConfig(dir string) (string, error) {
	settings, err := uvSettings(dir)
	if err != nil {
		return "", err
	}
	out := map[string]any{}
	entries, _ := settings["index"].([]any)
	var indexes []any
	for _, entry := range entries {
		if index, ok := entry.(map[string]any); ok && isURL(index["url"]) {
			indexes = append(indexes, index)
		}
	}
	if len(indexes) > 0 {
		out["index"] = indexes
	}
	if isURL(settings["index-url"]) {
		out["index-url"] = settings["index-url"]
	}
	extras, _ := settings["extra-index-url"].([]any)
	var urls []any
	for _, url := range extras {
		if isURL(url) {
			urls = append(urls, url)
		}
	}
	if len(urls) > 0 {
		out["extra-index-url"] = urls
	}
	if len(out) == 0 {
		return "", nil
	}
	for _, key := range []string{"index-strategy", "allow-insecure-host"} {
		if value, ok := settings[key]; ok {
			out[key] = value
		}
	}
	data, err := dump(out)
	return string(data), err
}

// uvSettings returns uv's settings of the scope in dir, or nil when it has none.
func uvSettings(dir string) (map[string]any, error) {
	for _, name := range []string{"uv.toml", "pyproject.toml"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		doc, err := load(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if name == "uv.toml" {
			return doc, nil
		}
		return table(table(doc, "tool"), "uv"), nil
	}
	return nil, nil
}

func isURL(value any) bool {
	s, _ := value.(string)
	return strings.Contains(s, "://")
}
