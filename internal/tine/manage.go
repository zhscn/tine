package tine

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
)

// Only edit the simple declaration form written by add. Reparse before writing
// so comments and unrelated tables survive the round trip.
func removeDependency(data []byte, name string) ([]byte, error) {
	m, err := parseManifest(data)
	if err != nil {
		return nil, err
	}
	if _, ok := m.Dependencies[name]; !ok {
		return nil, fmt.Errorf("no direct dependency %q", name)
	}
	delete(m.Dependencies, name)
	header := depsHeader.FindIndex(data)
	if header != nil {
		pattern := regexp.MustCompile("(?m)^[ \\t]*" + regexp.QuoteMeta(name) + "[ \\t]*=[^\\n]*\\n?")
		if loc := pattern.FindIndex(data[header[1]:]); loc != nil {
			result := append(append([]byte{}, data[:header[1]+loc[0]]...), data[header[1]+loc[1]:]...)
			if after, err := parseManifest(result); err == nil && reflect.DeepEqual(after, m) {
				return result, nil
			}
		}
	}
	return nil, fmt.Errorf("remove %s from %s manually and run tine sync", name, manifestFile)
}

// Prune only recognized package trees after the new cell map is visible.
func prune(l *lockfile) error {
	dirs, err := os.ReadDir(".tine/packages")
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		name := dir.Name()
		if !dir.IsDir() || !validName(name) || l.Packages[name] != nil {
			continue
		}
		path := packageDir(name)
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(entries) != 2 || entries[0].Name() != "key" || !entries[0].Type().IsRegular() || entries[1].Name() != "src" || !entries[1].IsDir() {
			continue
		}
		if key, err := os.ReadFile(filepath.Join(path, "key")); err == nil && sha.Match(key) {
			if err = os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

type override struct {
	Version string `toml:"version" json:"version,omitempty"`
	Path    string `toml:"path" json:"path,omitempty"`
}
type overrides map[string]override

func (o overrides) validate() error {
	for name, v := range o {
		if !validName(name) || (v.Version == "" && v.Path == "") || (v.Version != "" && !ident.MatchString(v.Version)) {
			return fmt.Errorf("invalid override for %q", name)
		}
		if v.Path != "" && (!validPath(v.Path) || strings.ContainsAny(v.Path, " #;[]$\t") || strings.Split(v.Path, "/")[0] == ".tine") {
			return fmt.Errorf("expected a project-relative cell directory for %s", name)
		}
	}
	return nil
}
