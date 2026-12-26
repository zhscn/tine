package tine

import (
	"slices"
	"strings"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Fatalf("want error containing %q, got %v", sub, err)
	}
}

func unit(name string, rev int) release {
	return release{Name: name, Version: "1", Revision: rev, Source: source{URL: "https://example.org/src.tar.gz", SHA256: digest(nil)}}
}

func TestProductDiamond(t *testing.T) {
	a, b, fmtlib := unit("a", 1), unit("b", 1), unit("formats", 1)
	a.Products = map[string]product{"a": {Dependencies: deps{"formats": {Version: "1"}}}}
	b.Products = map[string]product{"b": {Dependencies: deps{"formats": {Version: "1", Products: []string{"yaml"}}}}}
	fmtlib.Default = "json"
	fmtlib.Products = map[string]product{"json": {}, "yaml": {Dependencies: deps{"yaml": {Version: "1"}}}}
	idx := index{schema, []release{a, b, fmtlib, unit("yaml", 1)}}
	c, err := idx.catalog()
	must(t, err)
	root := deps{"a": {Version: "1"}}
	first, err := overrides(nil).resolve(root, c, nil)
	must(t, err)
	if len(first.Packages) != 2 || first.Packages["yaml"] != nil {
		t.Fatal("unused product selected")
	}
	root["b"] = request{Version: "1"}
	both, err := overrides(nil).resolve(root, c, first)
	must(t, err)
	if len(both.Packages) != 4 || !slices.Equal(both.Packages["formats"].Selected, []string{"json", "yaml"}) {
		t.Fatal("diamond did not merge")
	}
	b.Products["b"] = product{Dependencies: deps{"formats": {Version: "2"}}}
	_, err = overrides(nil).resolve(root, c, nil)
	wantErr(t, err, "a@1:a -> formats@1")
	wantErr(t, err, "b@1:b -> formats@2")
	b.Products["b"] = product{Dependencies: deps{"b": {Version: "1"}}}
	_, err = overrides(nil).resolve(root, c, nil)
	wantErr(t, err, "cycle")
}

func TestManifest(t *testing.T) {
	data := []byte("# comment\n[dependencies] # kept\nfmt = '1'\n")
	b, err := addDependency(data, Options{Add: "wrapper@2", Products: []string{"yaml", "json"}})
	must(t, err)
	if !strings.Contains(string(b), "# kept") {
		t.Fatal("comment lost")
	}
	m, err := parseManifest(b)
	must(t, err)
	if !slices.Equal(m.Dependencies["wrapper"].Products, []string{"json", "yaml"}) {
		t.Fatal(m)
	}
	for _, bad := range []string{"[dependncies]\na='1'", "[dependencies]\nroot='2'", "[dependencies]\nbad=nan", "[dependencies]\na={version='1',product=['x']}", "[dependencies]\na='../bad'"} {
		if _, err = parseManifest([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRejectBadRelease(t *testing.T) {
	for _, url := range []string{"file:///etc/passwd", "../outside", "/abs", "https://name:secret@example.org/pkg", "%2e%2e/escape"} {
		r := unit("foo", 1)
		r.Source.URL = url
		wantErr(t, r.validate(), "invalid source")
	}
	r := unit("foo", 1)
	r.CellPath = "../foo"
	wantErr(t, r.validate(), "cell_path")
	r = unit("foo", 1)
	r.Source.Prefix = "foo/../escape"
	wantErr(t, r.validate(), "strip_prefix")
}
