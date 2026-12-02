package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPythonFloorIsTheSDKs(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "sdk", "pyproject.toml"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := load(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := table(doc, "project")["requires-python"]; got != ">="+pythonFloor {
		t.Errorf("sdk/pyproject.toml requires-python is %q, pythonFloor is %q", got, pythonFloor)
	}
}

func TestBelowPythonFloor(t *testing.T) {
	for v, want := range map[string]bool{
		"3.10":      true,
		"3.10.9":    true,
		"2.7":       true,
		"2":         true,
		"3.11.0rc1": true,
		"3.11rc1":   true,
		"3.11.dev0": true,
		"3.11":      false,
		"3.11.0":    false,
		"3.11.1rc1": false,
		"3.12":      false,
		"3.13.0b2":  false,
		"3":         false,
		"4":         false,
		"pypy3.10":  false,
		"":          false,
	} {
		if got := below(v, pythonFloor); got != want {
			t.Errorf("below(%q, %q) = %v, want %v", v, pythonFloor, got, want)
		}
	}
}

func moduleDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, contents := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPythonRefusal(t *testing.T) {
	project := func(requires string) string {
		return "[project]\nname = \"app\"\nrequires-python = \"" + requires + "\"\n"
	}
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"floor":                     {map[string]string{"pyproject.toml": project(">=3.11")}, ""},
		"newer":                     {map[string]string{"pyproject.toml": project(">=3.14")}, ""},
		"older floor":               {map[string]string{"pyproject.toml": project(">=3.10")}, `this Python SDK needs Python 3.11 or later, and requires-python = ">=3.10" asks for Python 3.10. Ask for Python 3.11 or later, or pin the last release of this SDK that runs on it: dagger module install github.com/dagger/python-sdk@v1.2.0`},
		"older range":               {map[string]string{"pyproject.toml": project(">=3.10,<4")}, "asks for Python 3.10."},
		"older exact":               {map[string]string{"pyproject.toml": project("==3.10.4")}, "asks for Python 3.10.4."},
		"another major":             {map[string]string{"pyproject.toml": project(">=2.7")}, "asks for Python 2.7."},
		"older major only":          {map[string]string{"pyproject.toml": project(">=2")}, "asks for Python 2."},
		"range the runtime ignores": {map[string]string{"pyproject.toml": project("~=3.10")}, ""},
		"no requires-python":        {map[string]string{"pyproject.toml": "[project]\nname = \"app\"\n"}, ""},
		"no pyproject.toml":         {map[string]string{}, ""},
		"older pin": {
			map[string]string{".python-version": "3.10.9\n", "pyproject.toml": project(">=3.14")},
			"this Python SDK needs Python 3.11 or later, and .python-version pins Python 3.10.9. Set it to Python 3.11 or later, or pin the last release",
		},
		"pin over requires-python": {map[string]string{".python-version": "3.13\n", "pyproject.toml": project(">=3.10")}, ""},
		"base image over requires-python": {
			map[string]string{"pyproject.toml": project(">=3.10") + "\n[tool.dagger]\nbase-image = \"python:3.14-slim\"\n"},
			"",
		},
		"base image over pin": {
			map[string]string{".python-version": "3.10\n", "pyproject.toml": "[tool.dagger]\nbase-image = \"python:3.14-slim\"\n"},
			"",
		},
		"unreadable pin": {map[string]string{".python-version": "pypy3.10\n"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pythonRefusal(moduleDir(t, tc.files))
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPythonRefusalOffersTheLastReleaseOnlyWhereItRuns(t *testing.T) {
	for requires, offered := range map[string]bool{">=3.10": true, ">=3.9": false, ">=2.7": false} {
		got, err := pythonRefusal(moduleDir(t, map[string]string{"pyproject.toml": "[project]\nrequires-python = \"" + requires + "\"\n"}))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "python-sdk@v1.2.0") != offered {
			t.Errorf("%s: got %q, want the last release offered: %v", requires, got, offered)
		}
	}
}

func TestRunPythonRefusalTakesADirectory(t *testing.T) {
	dir := moduleDir(t, map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3.10\"\n"})
	if got := printed(t, "python-refusal", dir); !strings.Contains(got, "needs Python 3.11 or later") {
		t.Errorf("got %q", got)
	}
}

func TestFloorRefusal(t *testing.T) {
	lock := "version = 1\n"
	undeclared := "[project]\nname = \"x\"\n"
	pip := "[project]\nrequires-python = \">=3.10\"\n[tool.dagger]\nuse-uv = false\n"
	for _, tc := range []struct {
		files  map[string]string
		module bool
		want   string
	}{
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3.11\"\n", "uv.lock": lock}, true, ""},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3.14,<4\"\n"}, true, ""},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"==3.12.*\"\n"}, true, ""},
		{map[string]string{"pyproject.toml": undeclared}, true, ""},
		{map[string]string{"pyproject.toml": "[tool.uv.workspace]\nmembers = []\n", "uv.lock": lock}, false, ""},
		{map[string]string{}, false, ""},
		{map[string]string{"pyproject.toml": undeclared, "uv.lock": lock}, true, `declares no requires-python and has a uv.lock. Add requires-python = ">=3.14" to [project], which keeps the Python the module builds on`},
		{map[string]string{"pyproject.toml": undeclared + "[tool.dagger]\nbase-image = \"python:3.13-slim\"\n", "uv.lock": lock}, true, `Add requires-python = ">=3.11" to [project]`},
		{map[string]string{"pyproject.toml": undeclared, "uv.lock": lock, ".python-version": "3.13\n"}, true, `Add requires-python = ">=3.11" to [project]`},
		{map[string]string{"pyproject.toml": undeclared, "uv.lock": lock}, false, `Add requires-python = ">=3.11" to [project]`},
		{map[string]string{"pyproject.toml": pip, ".python-version": "3.13\n"}, true, ""},
		{map[string]string{"pyproject.toml": pip, ".python-version": "3.13\n", "uv.lock": lock}, true, `allows Python older than 3.11`},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3.10\"\n", "uv.lock": lock}, true, `requires-python = ">=3.10" allows Python older than 3.11`},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"<3.15\"\n"}, false, `allows Python older than 3.11`},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \">3.10\"\n"}, true, ""},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"~=3.10\"\n"}, true, ""},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"~=3.10\"\n"}, false, `such as requires-python = ">=3.11"`},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"~=3.10\"\n", "uv.lock": lock}, true, `such as requires-python = ">=3.14", which keeps the Python the module builds on by default`},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"~=3.10\"\n", "uv.lock": lock, ".python-version": "3.13\n"}, true, `such as requires-python = ">=3.11"`},
		{map[string]string{"pyproject.toml": "[tool.uv.workspace]\nmembers = [\"libs/*\"]\n", "libs/mylib/pyproject.toml": "[project]\nrequires-python = \">=3.10\"\n"}, false, `the workspace member libs/mylib asks for requires-python = ">=3.10", which allows Python older than 3.11`},
		{map[string]string{"pyproject.toml": "[tool.uv.workspace]\nmembers = [\"libs/*\"]\n", "libs/mylib/pyproject.toml": "[project]\nrequires-python = \">=3.12\"\n", "uv.lock": lock}, false, ""},
		{map[string]string{"pyproject.toml": "[tool.uv.workspace]\nmembers = [\"libs/*\"]\nexclude = [\"libs/legacy\"]\n", "libs/legacy/pyproject.toml": "[project]\nrequires-python = \">=3.8\"\n", "libs/mylib/pyproject.toml": "[project]\nrequires-python = \">=3.12\"\n", "uv.lock": lock}, false, ""},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3\"\n", "uv.lock": lock}, true, `allows Python older than 3.11`},
		{map[string]string{"pyproject.toml": "[project]\nrequires-python = \"==3.*\"\n", "uv.lock": lock}, true, `allows Python older than 3.11`},
	} {
		got, err := floorRefusal(moduleDir(t, tc.files), tc.module)
		if err != nil {
			t.Fatalf("%v: %v", tc.files, err)
		}
		if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("%v (module %v): got %q, want %q", tc.files, tc.module, got, tc.want)
		}
	}
}
