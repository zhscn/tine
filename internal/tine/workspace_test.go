package tine

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return string(b)
}

func tarball(t *testing.T, name string, kind byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	tw := tar.NewWriter(w)
	h := tar.Header{Name: name, Mode: 0644, Typeflag: kind}
	if kind == tar.TypeReg {
		h.Size = 4
	} else {
		h.Linkname = "../../escape"
	}
	must(t, tw.WriteHeader(&h))
	if h.Size > 0 {
		_, err := tw.Write([]byte("one\n"))
		must(t, err)
	}
	must(t, tw.Close())
	must(t, w.Close())
	return b.Bytes()
}

func TestArchiveSafety(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, h := range []struct {
		name string
		kind byte
	}{
		{"../bad", tar.TypeReg}, {"/abs", tar.TypeReg}, {"dir/../../bad", tar.TypeReg},
		{".git/config", tar.TypeReg}, {"link", tar.TypeSymlink}, {"hard", tar.TypeLink},
	} {
		must(t, writeFile("archive", tarball(t, h.name, h.kind)))
		if err := extract("archive", t.TempDir(), "", false); err == nil {
			t.Fatalf("accepted %s", h.name)
		}
	}
}

func port(t *testing.T, revision int, text string) release {
	t.Helper()
	r := unit("foo", revision)
	blob := tarball(t, "src/input", tar.TypeReg)
	r.Source = source{URL: "foo.tgz", SHA256: digest(blob), Prefix: "src"}
	base := filepath.Join("ports", r.id())
	must(t, writeFile("registry/foo.tgz", blob))
	must(t, writeFile(filepath.Join(base, "release.json"), encoded(r)))
	must(t, writeFile(filepath.Join(base, "overlay/files/BUCK"), []byte(text)))
	for _, p := range []struct{ name, from, to string }{{"01", "one", "two"}, {"02", "two", "three"}} {
		patch := "--- a/input\n+++ b/input\n@@ -1 +1 @@\n-" + p.from + "\n+" + p.to + "\n"
		must(t, writeFile(filepath.Join(base, "overlay/patches", p.name+".patch"), []byte(patch)))
	}
	return r
}

func workspace(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("TINE_CACHE", "cache")
	must(t, Run("init", Options{}))
}

func fooCell(t *testing.T) string {
	for line := range strings.SplitSeq(read(t, cellFile), "\n") {
		if dir, ok := strings.CutPrefix(line, "foo = "); ok {
			return dir
		}
	}
	t.Fatal("no foo cell")
	return ""
}

func TestRegistryAndReplay(t *testing.T) {
	workspace(t)
	r := port(t, 1, "first")
	must(t, BuildRegistry("ports", "registry"))
	before := read(t, "registry/latest.json")
	must(t, BuildRegistry("ports", "registry"))
	if read(t, "registry/latest.json") != before {
		t.Fatal("registry is not reproducible")
	}
	var hits atomic.Int32
	files := http.FileServer(http.Dir("registry"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	opts := Options{Registry: srv.URL, Add: "foo@1"}
	must(t, Run("add", opts))
	if hits.Load() != 4 {
		t.Fatalf("got %d requests, want pointer, snapshot, archive, overlay", hits.Load())
	}
	cell := fooCell(t)
	if !strings.Contains(read(t, cellFile), "[tine.products]\nfoo = foo\n") {
		t.Fatal("missing product projection")
	}
	if read(t, cell+"/input") != "three\n" || read(t, cell+"/BUCK") != "first" {
		t.Fatal("wrong overlay order")
	}
	locked := read(t, lockFile)
	stamp := time.Unix(1000000000, 0)
	for _, p := range []string{cellFile, lockFile, cell + "/input"} {
		must(t, os.Chtimes(p, stamp, stamp))
	}
	must(t, Run("sync", Options{Registry: srv.URL, Locked: true}))
	for _, p := range []string{cellFile, lockFile, cell + "/input"} {
		st, err := os.Stat(p)
		must(t, err)
		if !st.ModTime().Equal(stamp) {
			t.Fatalf("%s changed", p)
		}
	}
	must(t, os.Rename(".tine", "old"))
	must(t, Run("sync", Options{Registry: srv.URL, Locked: true, Offline: true}))
	if hits.Load() != 4 || read(t, cell+"/input") != "three\n" {
		t.Fatal("offline replay failed")
	}
	must(t, os.Rename(".tine", "old2"))
	must(t, os.Rename("registry/latest.json", "pointer"))
	must(t, Run("sync", Options{Registry: srv.URL, Locked: true}))
	if hits.Load() != 4 {
		t.Fatal("locked sync contacted index")
	}
	must(t, os.Rename("cache", "old-cache"))
	must(t, os.Rename(".tine", "old3"))
	must(t, Run("sync", Options{Registry: srv.URL, Locked: true}))
	if hits.Load() != 6 || read(t, lockFile) != locked {
		t.Fatal("cold locked replay must need only the two archives")
	}
	must(t, os.Rename("pointer", "registry/latest.json"))
	port(t, 2, "second")
	must(t, BuildRegistry("ports", "registry"))
	must(t, Run("sync", opts))
	if fooCell(t) != cell || read(t, cell+"/BUCK") != "first" {
		t.Fatal("implicit upgrade")
	}
	must(t, Run("update", opts))
	if fooCell(t) != cell || read(t, cell+"/BUCK") != "second" {
		t.Fatal("revision isolation")
	}
	if hits.Load() != 9 {
		t.Fatalf("expected one new overlay, got %d total requests", hits.Load())
	}
	must(t, os.Rename(".tine", "old4"))
	must(t, writeFile(filepath.Join("cache/sha256", r.Source.SHA256), []byte("bad")))
	wantErr(t, Run("sync", Options{Registry: srv.URL, Offline: true}), "SHA-256 mismatch")
	must(t, Run("sync", opts))
	if hits.Load() != 10 {
		t.Fatal("corrupt archive was not fetched again")
	}
}

func TestFailuresPreserveWorkspace(t *testing.T) {
	workspace(t)
	port(t, 1, "good")
	must(t, BuildRegistry("ports", "registry"))
	opts := Options{Registry: "registry", Add: "foo@1"}
	must(t, Run("add", opts))
	old := map[string]string{}
	for _, p := range []string{manifestFile, lockFile, cellFile} {
		old[p] = read(t, p)
	}
	opts.Add = "missing@1"
	wantErr(t, Run("add", opts), "release not found")
	r := port(t, 2, "bad")
	must(t, writeFile(filepath.Join("ports", r.id(), "overlay/patches/03.patch"), []byte("invalid")))
	must(t, BuildRegistry("ports", "registry"))
	wantErr(t, Run("update", opts), "03.patch")
	port(t, 1, "replaced")
	wantErr(t, BuildRegistry("ports", "registry"), "keep published")
	for p, v := range old {
		if read(t, p) != v {
			t.Fatalf("changed %s", p)
		}
	}
	must(t, writeFile(manifestFile, []byte("[dependencies]\nfoo='2'\n")))
	wantErr(t, Run("check", Options{}), "stale")
	wantErr(t, Run("sync", Options{Locked: true}), "stale")
}

func TestLockOnlyAndCollision(t *testing.T) {
	workspace(t)
	port(t, 1, "good")
	must(t, BuildRegistry("ports", "registry"))
	must(t, writeFile(manifestFile, []byte("[registry]\nurl='registry'\n[dependencies]\nfoo='1'\n")))
	must(t, Run("lock", Options{}))
	must(t, Run("check", Options{}))
	if _, err := os.Stat(".tine"); !os.IsNotExist(err) {
		t.Fatal("lock prepared cells")
	}
	must(t, writeFile(".buckconfig", []byte("[cells]\nfoo = vendored\n")))
	wantErr(t, Run("sync", Options{}), "already configured")
	must(t, writeFile(cellFile, []byte("# mine")))
	wantErr(t, Run("sync", Options{}), "unmanaged")
}

func TestRemoveAndOverride(t *testing.T) {
	workspace(t)
	r := port(t, 1, "echo 1")
	file := filepath.Join("ports", r.id(), "overlay/files/helper")
	must(t, os.WriteFile(file, []byte("echo ok"), 0755))
	must(t, BuildRegistry("ports", "registry"))
	opts := Options{Registry: "registry", Add: "foo@1"}
	must(t, Run("add", opts))
	st, err := os.Stat(fooCell(t) + "/helper")
	must(t, err)
	if st.Mode().Perm() != 0755 {
		t.Fatal(st.Mode())
	}
	must(t, os.Mkdir("local", 0755))
	origin := read(t, manifestFile)
	must(t, writeFile(manifestFile, []byte(origin+"\n[overrides]\nfoo = {path='local'}\n")))
	wantErr(t, Run("sync", Options{Locked: true}), "stale")
	must(t, Run("sync", opts))
	if fooCell(t) != "local" {
		t.Fatal("override missing")
	}
	must(t, writeFile(manifestFile, []byte(origin)))
	must(t, Run("sync", opts))
	must(t, os.Mkdir(".tine/packages/manual", 0755))
	must(t, Run("remove", Options{Add: "foo"}))
	if _, err = os.Stat(packageDir("foo")); !os.IsNotExist(err) {
		t.Fatal("stale tree")
	}
	for _, dir := range []string{"local", ".tine/packages/manual"} {
		_, err = os.Stat(dir)
		must(t, err)
	}
	must(t, Run("check", Options{}))
}
