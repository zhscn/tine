package tine

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const schema = 1

var (
	cellName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	ident    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)
	sha      = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type request struct {
	Version  string   `json:"version"`
	Products []string `json:"products,omitempty"`
}

type deps map[string]request
type manifest struct {
	Overrides overrides
	Toolchain *toolchain
	Registry  struct {
		URL string `toml:"url"`
	} `toml:"registry"`
	Dependencies deps `toml:"-"`
}

func parseManifest(data []byte) (manifest, error) {
	var raw struct {
		Overrides overrides  `toml:"overrides"`
		Toolchain *toolchain `toml:"toolchain"`
		Registry  struct {
			URL string `toml:"url"`
		} `toml:"registry"`
		Dependencies map[string]any `toml:"dependencies"`
	}
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&raw); err != nil {
		return manifest{}, fmt.Errorf("tine.toml: %w", err)
	}
	if err := raw.Overrides.validate(); err != nil {
		return manifest{}, err
	}
	if len(raw.Overrides) == 0 {
		raw.Overrides = nil
	}
	m := manifest{Overrides: raw.Overrides, Toolchain: raw.Toolchain, Registry: raw.Registry, Dependencies: deps{}}
	for name, v := range raw.Dependencies {
		var r request
		if version, ok := v.(string); ok {
			r.Version = version
		} else {
			data, err := json.Marshal(v)
			if err != nil {
				return m, fmt.Errorf("dependency %q: %w", name, err)
			}
			if err := decode(data, &r); err != nil {
				return m, fmt.Errorf("dependency %q: %w", name, err)
			}
		}
		slices.Sort(r.Products)
		m.Dependencies[name] = r
	}
	return m, validateDeps(m.Dependencies)
}

type source struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Prefix string `json:"strip_prefix,omitempty"`
}

type product struct {
	Dependencies deps `json:"dependencies,omitempty"`
}

type release struct {
	Name     string             `json:"name"`
	Version  string             `json:"version"`
	Revision int                `json:"revision"`
	Source   source             `json:"source"`
	Overlay  string             `json:"overlay,omitempty"`
	CellPath string             `json:"cell_path,omitempty"`
	Default  string             `json:"default,omitempty"`
	Products map[string]product `json:"products,omitempty"`
}

type index struct {
	Schema   int       `json:"schema"`
	Releases []release `json:"releases"`
}

type entry struct {
	release
	Selected []string `json:"selected"`
}

type lockfile struct {
	Overrides overrides         `json:"overrides,omitempty"`
	SDK       *sdkLock          `json:"toolchain,omitempty"`
	Schema    int               `json:"schema"`
	Manifest  string            `json:"manifest_sha256"`
	Packages  map[string]*entry `json:"packages"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func encoded(v any) []byte {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(data, '\n')
}

func decode(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("unexpected trailing JSON")
	}
	return nil
}

func keys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func validName(s string) bool {
	switch s {
	case "root", "prelude", "toolchains", "tine_store":
		return false
	}
	return cellName.MatchString(s)
}

func validPath(s string) bool {
	return s != "." && fs.ValidPath(s) && !strings.ContainsAny(s, "\\\x00\r\n") && !slices.Contains(strings.Split(s, "/"), ".git")
}

func validSourceURL(ref string) bool {
	u, err := url.Parse(ref)
	if err != nil {
		return false
	}
	if remote(ref) {
		return u.Hostname() != "" && u.User == nil && u.Fragment == ""
	}
	return u.Scheme == "" && u.Host == "" && validPath(u.Path) && u.Path == ref
}

func validateDeps(d deps) error {
	for _, n := range keys(d) {
		r := d[n]
		if !validName(n) || !ident.MatchString(r.Version) {
			return fmt.Errorf("invalid or reserved dependency %q with version %q", n, r.Version)
		}
		for _, p := range r.Products {
			if !ident.MatchString(p) {
				return fmt.Errorf("%s: invalid product %q", n, p)
			}
		}
	}
	return nil
}

func (r release) id() string { return fmt.Sprintf("%s@%s#%d", r.Name, r.Version, r.Revision) }

func (r release) defaultName() string {
	if r.Default != "" {
		return r.Default
	}
	return r.Name
}

func (r release) validate() error {
	if !validName(r.Name) || !ident.MatchString(r.Version) || r.Revision < 1 {
		return fmt.Errorf("invalid release %s", r.id())
	}
	s := r.Source
	if !validSourceURL(s.URL) {
		return fmt.Errorf("%s: invalid source URL %q", r.id(), s.URL)
	}
	if !sha.MatchString(s.SHA256) || r.Overlay != "" && !sha.MatchString(r.Overlay) {
		return fmt.Errorf("%s: invalid SHA-256", r.id())
	}
	if s.Prefix != "" && !validPath(s.Prefix) {
		return fmt.Errorf("%s: invalid strip_prefix", r.id())
	}
	for part := range strings.SplitSeq(r.CellPath, "/") {
		if r.CellPath != "" && !ident.MatchString(part) {
			return fmt.Errorf("%s: invalid cell_path", r.id())
		}
	}
	if r.Products != nil || r.Default != "" {
		if _, ok := r.Products[r.defaultName()]; !ok {
			return fmt.Errorf("%s: missing default product %q", r.id(), r.defaultName())
		}
	}
	for p, prod := range r.Products {
		if !ident.MatchString(p) {
			return fmt.Errorf("invalid product %q", p)
		}
		if err := validateDeps(prod.Dependencies); err != nil {
			return fmt.Errorf("%s:%s: %w", r.id(), p, err)
		}
	}
	return nil
}

type catalog map[string][]release

func (idx index) catalog() (catalog, error) {
	if idx.Schema != schema {
		return nil, fmt.Errorf("unsupported index schema %d", idx.Schema)
	}
	c := catalog{}
	seen := map[string]bool{}
	for _, r := range idx.Releases {
		if err := r.validate(); err != nil {
			return nil, err
		}
		if seen[r.id()] {
			return nil, fmt.Errorf("duplicate %s", r.id())
		}
		seen[r.id()] = true
		c[r.Name] = append(c[r.Name], r)
	}
	return c, nil
}

// Each (package, product) expands once. A second path may add products,
// but all paths must agree on one version and adapter revision.
func (o overrides) resolve(root deps, c catalog, prefer *lockfile) (*lockfile, error) {
	l := &lockfile{Overrides: o, Schema: schema, Manifest: digest(encoded(root)), Packages: map[string]*entry{}}
	paths := map[string]string{}
	active := map[string]bool{}
	var visit func(string, request, string) error
	visit = func(name string, req request, from string) error {
		if v := o[name].Version; v != "" {
			req.Version = v
		}
		via := from + " -> " + name + "@" + req.Version
		e := l.Packages[name]
		if e == nil {
			var chosen release
			for _, r := range c[name] {
				if r.Version == req.Version && r.Revision > chosen.Revision {
					chosen = r
				}
			}
			if prefer != nil {
				if pin := prefer.Packages[name]; pin != nil && pin.Version == req.Version {
					if c != nil && !slices.ContainsFunc(c[name], func(r release) bool { return reflect.DeepEqual(r, pin.release) }) {
						return fmt.Errorf("registry does not contain locked %s with identical inputs", pin.id())
					}
					chosen = pin.release
				}
			}
			if chosen.Revision == 0 {
				return fmt.Errorf("release not found: %s", via)
			}
			e = &entry{release: chosen}
			l.Packages[name] = e
			paths[name] = via
		} else if e.Version != req.Version {
			return fmt.Errorf("conflicting versions of %s:\n  %s\n  %s", name, paths[name], via)
		}
		products := req.Products
		if len(products) == 0 {
			products = []string{e.defaultName()}
		}
		for _, p := range products {
			key := name + ":" + p
			if active[key] {
				return fmt.Errorf("dependency cycle: %s:%s", via, p)
			}
			if slices.Contains(e.Selected, p) {
				continue
			}
			prod, ok := e.Products[p]
			if !ok && !(e.Products == nil && p == name) {
				return fmt.Errorf("%s has no product %q", via, p)
			}
			active[key] = true
			for _, child := range keys(prod.Dependencies) {
				if err := visit(child, prod.Dependencies[child], via+":"+p); err != nil {
					return err
				}
			}
			delete(active, key)
			e.Selected = append(e.Selected, p)
		}
		slices.Sort(e.Selected)
		return nil
	}
	for _, n := range keys(root) {
		if err := visit(n, root[n], "workspace"); err != nil {
			return nil, err
		}
	}
	for name := range o {
		if l.Packages[name] == nil {
			return nil, fmt.Errorf("override for unused package %s", name)
		}
	}
	return l, nil
}
