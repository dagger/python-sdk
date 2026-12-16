package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// pythonFloor is the oldest Python the SDK runs on. A test holds it to the
// requires-python of sdk/pyproject.toml.
const pythonFloor = "3.11"

// lastReleaseBelowPythonFloor is the last release of this SDK, whose floor
// was lastReleasePythonFloor. A refusal offers it only to a Python that
// release runs on.
const (
	lastReleaseBelowPythonFloor = "v1.2.0"
	lastReleasePythonFloor      = "3.10"
)

var pythonVersion = regexp.MustCompile(`^(\d+)(?:\.(\d+)(?:\.(\d+))?)?(a|b|rc|\.?dev)?`)

// below reports whether v names a Python older than floor: an older major or
// minor, or a prerelease of the floor's first release. A version it cannot
// read is not below, so an unexpected format never blocks.
func below(v, floor string) bool {
	m := pythonVersion.FindStringSubmatch(v)
	if m == nil {
		return false
	}
	f := pythonVersion.FindStringSubmatch(floor)
	major, floorMajor := atoi(m[1]), atoi(f[1])
	if major != floorMajor || m[2] == "" {
		return major < floorMajor
	}
	minor, floorMinor := atoi(m[2]), atoi(f[2])
	if minor != floorMinor {
		return minor < floorMinor
	}
	return m[4] != "" && (m[3] == "" || m[3] == "0")
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// pythonRefusal says why the module in dir cannot run this SDK, or returns ""
// when it can. uv locks the module to the SDK's floor, but the runtime builds
// it on the Python the module asks for, where the install then fails.
//
// The Python is read the way runtime/workspace_reader.py and baseImageFor in
// runtime/build.dang pick the base image; keep them in step.
func pythonRefusal(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	doc, err := load(data)
	if err != nil {
		return "", err
	}
	if getBaseImage(doc) != "" {
		return "", nil
	}

	pin, err := os.ReadFile(filepath.Join(dir, ".python-version"))
	if err == nil {
		v := strings.TrimSpace(string(pin))
		if !below(v, pythonFloor) {
			return "", nil
		}
		return fmt.Sprintf("this Python SDK needs Python %s or later, and .python-version pins Python %s. %s", pythonFloor, v, remedy("Set it to Python "+pythonFloor+" or later", v)), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	rp, _ := table(doc, "project")["requires-python"].(string)
	rp = strings.TrimSpace(rp)
	for _, op := range []string{">=", "=="} {
		v, ok := strings.CutPrefix(rp, op)
		lowest, _, _ := strings.Cut(v, ",")
		lowest = strings.TrimSpace(lowest)
		if ok && below(lowest, pythonFloor) {
			return fmt.Sprintf("this Python SDK needs Python %s or later, and requires-python = %q asks for Python %s. %s", pythonFloor, rp, lowest, remedy("Ask for Python "+pythonFloor+" or later", lowest)), nil
		}
	}
	return "", nil
}

func remedy(fix, v string) string {
	if below(v, lastReleasePythonFloor) {
		return fix
	}
	return fix + ", or pin the last release of this SDK that runs on it: dagger module install github.com/dagger/python-sdk@" + lastReleaseBelowPythonFloor
}

// floorRefusal says why the scope in dir cannot depend on the published
// dagger-io, or returns "" when it can. That library asks for pythonFloor,
// where the one generated into a scope gave the workspace its floor, so a
// lower floor no longer resolves, and a uv.lock without one is locked for the
// Python generation runs on. Without a lock, a module installs for the one
// Python it builds on, so its floor rules out nothing.
func floorRefusal(dir string, module bool) (string, error) {
	doc, err := readProject(dir, ".")
	if doc == nil || err != nil {
		return "", wrapped("pyproject.toml", err)
	}
	project := table(doc, "project")
	if project == nil {
		return memberFloorRefusal(dir, doc)
	}
	_, err = os.Stat(filepath.Join(dir, "uv.lock"))
	locked := err == nil
	_, err = os.Stat(filepath.Join(dir, ".python-version"))
	// The module build reads its image from the floor: a lower one moves it.
	floor, keeps := ">="+pythonFloor, ""
	if module && getBaseImage(doc) == "" && errors.Is(err, fs.ErrNotExist) {
		floor, keeps = ">=3.14", ", which keeps the Python the module builds on by default"
	}
	rp, _ := project["requires-python"].(string)
	if strings.TrimSpace(rp) == "" {
		if !locked {
			return "", nil
		}
		return fmt.Sprintf("pyproject.toml declares no requires-python and has a uv.lock. Add requires-python = %q to [project]%s, then run dagger generate again", floor, keeps), nil
	}
	if module && !locked || !allowsBelow(rp, pythonFloor) {
		return "", nil
	}
	return fmt.Sprintf("requires-python = %q allows Python older than %s, which dagger-io needs. Ask for Python %s or later, such as requires-python = %q%s, then run dagger generate again", rp, pythonFloor, pythonFloor, floor, keeps), nil
}

// memberFloorRefusal says why a scope with no [project], whose members give
// the workspace its floor, cannot depend on the published dagger-io.
func memberFloorRefusal(dir string, doc map[string]any) (string, error) {
	members, err := workspaceMembers(dir, ".", doc)
	if err != nil {
		return "", err
	}
	for _, rel := range members {
		member, err := readProject(dir, rel)
		if err != nil {
			return "", wrapped(filepath.Join(rel, "pyproject.toml"), err)
		}
		rp, _ := table(member, "project")["requires-python"].(string)
		if strings.TrimSpace(rp) != "" && allowsBelow(rp, pythonFloor) {
			return fmt.Sprintf("the workspace member %s asks for requires-python = %q, which allows Python older than %s, which dagger-io needs. Ask for Python %s or later there, then run dagger generate again", rel, rp, pythonFloor, pythonFloor), nil
		}
	}
	return "", nil
}

func wrapped(path string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s %w", path, err)
}

// allowsBelow reports whether a requires-python specifier admits a Python
// older than floor: none of its clauses bounds it from below at floor or later.
func allowsBelow(specifier, floor string) bool {
	for _, clause := range strings.Split(specifier, ",") {
		clause = strings.TrimSpace(clause)
		for _, op := range []string{"===", "==", "~=", ">=", ">"} {
			v, ok := strings.CutPrefix(clause, op)
			if !ok {
				continue
			}
			v = strings.TrimSuffix(strings.TrimSpace(v), ".*")
			if !strings.Contains(v, ".") {
				v += ".0"
			}
			if !below(v, floor) {
				return false
			}
			break
		}
	}
	return true
}
