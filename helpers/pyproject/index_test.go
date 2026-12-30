package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIndexConfig(t *testing.T) {
	const mirror = "https://pypi.example.com/simple"
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  map[string]any
	}{
		{name: "no files"},
		{name: "no index", files: map[string]string{
			"pyproject.toml": "[project]\nname = \"a\"\n\n[tool.uv]\nindex-strategy = \"unsafe-best-match\"\n",
		}},
		{name: "every index, with what names and orders them", files: map[string]string{
			"pyproject.toml": "[[tool.uv.index]]\nname = \"corp\"\nurl = \"" + mirror + "\"\ndefault = true\n\n" +
				"[[tool.uv.index]]\nurl = \"https://extra.example.com/simple\"\nexplicit = true\nauthenticate = \"always\"\nignore-error-codes = [500]\n",
		}, want: map[string]any{"index": []any{
			map[string]any{"name": "corp", "url": mirror, "default": true},
			map[string]any{"url": "https://extra.example.com/simple", "explicit": true, "ignore-error-codes": []any{int64(500), int64(401), int64(403)}},
		}}},
		{name: "the settings before [[tool.uv.index]]", files: map[string]string{
			"pyproject.toml": "[tool.uv]\nindex-url = \"" + mirror + "\"\nextra-index-url = [\"https://extra.example.com/simple\"]\nallow-insecure-host = [\"pypi.example.com\"]\n",
		}, want: map[string]any{
			"index":               []any{map[string]any{"url": "https://extra.example.com/simple", "ignore-error-codes": []any{int64(401), int64(403)}}},
			"index-url":           mirror,
			"allow-insecure-host": []any{"pypi.example.com"},
		}},
		{name: "indexes at a path", files: map[string]string{
			"pyproject.toml": "[[tool.uv.index]]\nurl = \"./wheels\"\n\n[[tool.uv.index]]\nurl = \"file:///opt/wheels\"\nformat = \"flat\"\n",
		}},
		{name: "uv.toml over pyproject.toml", files: map[string]string{
			"pyproject.toml": "[[tool.uv.index]]\nurl = \"https://ignored.example.com/simple\"\n",
			"uv.toml":        "[[index]]\nurl = \"" + mirror + "\"\ndefault = true\n",
		}, want: map[string]any{"index": []any{map[string]any{"url": mirror, "default": true}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, contents := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, err := indexConfig(dir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if out != "" {
					t.Fatalf("want no configuration, got:\n%s", out)
				}
				return
			}
			got, err := load([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
