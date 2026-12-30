package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// indexConfig returns, as a uv.toml, where the scope in dir has uv find
// packages: its indexes, and what uv needs to use them. It is empty for a
// scope that names no index. As uv does, it reads the scope's uv.toml when
// there is one, and [tool.uv] of its pyproject.toml otherwise.
//
// An index at a path or a file: URL is left out: its files aren't where this
// configuration is read.
func indexConfig(dir string) (string, error) {
	settings, err := uvSettings(dir)
	if err != nil {
		return "", err
	}
	out := map[string]any{}
	entries, _ := settings["index"].([]any)
	// extra-index-url can't say which errors to pass over, so its URLs become
	// indexes, which can.
	extras, _ := settings["extra-index-url"].([]any)
	for _, url := range extras {
		entries = append(entries, map[string]any{"url": url})
	}
	var indexes []any
	for _, entry := range entries {
		index, ok := entry.(map[string]any)
		if !ok || !isURL(index["url"]) {
			continue
		}
		if index["default"] != true {
			passOverRefusal(index)
		}
		indexes = append(indexes, index)
	}
	if len(indexes) > 0 {
		out["index"] = indexes
	}
	if isURL(settings["index-url"]) {
		out["index-url"] = settings["index-url"]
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

// passOverRefusal has uv ask the next index when this one refuses it, instead
// of stopping: generation has no credentials, and what it installs is on PyPI,
// which is the last index unless the scope names another default.
func passOverRefusal(index map[string]any) {
	codes, _ := index["ignore-error-codes"].([]any)
	for _, code := range []int64{401, 403} {
		if !slices.Contains(codes, any(code)) {
			codes = append(codes, code)
		}
	}
	index["ignore-error-codes"] = codes
	delete(index, "authenticate")
}

// isURL reports whether value is the URL of a remote index. A file: URL names
// files that aren't where this configuration is read, as a path does.
func isURL(value any) bool {
	s, _ := value.(string)
	return strings.Contains(s, "://") && !strings.HasPrefix(s, "file:")
}
