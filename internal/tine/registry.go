package tine

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

func compress(data []byte) ([]byte, error) {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer enc.Close()
	return enc.EncodeAll(data, nil), nil
}

func overlayPath(name string) bool {
	return strings.HasPrefix(name, "files/") || (strings.HasPrefix(name, "patches/") && strings.Count(name, "/") == 1 && strings.HasSuffix(name, ".patch"))
}

// Sorted names, normalized modes and zero timestamps make adapter revisions
// independent of the checkout location, owner and modification times.
func packOverlay(dir string) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || !validPath(path) || !overlayPath(path) {
			return fmt.Errorf("invalid overlay path %q", path)
		}
		data, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			return err
		}
		mode := int64(0644)
		if strings.HasPrefix(path, "files/") {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.Mode()&0111 != 0 {
				mode = 0755
			}
		}
		if err = tw.WriteHeader(&tar.Header{Name: path, Mode: mode, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err = tw.Close(); err != nil {
		return nil, err
	}
	return compress(buf.Bytes())
}

func readPort(file, out string) (release, error) {
	var r release
	data, err := os.ReadFile(file)
	if err != nil {
		return r, err
	}
	if err = decode(data, &r); err != nil {
		return r, err
	}
	if r.Overlay != "" {
		return r, fmt.Errorf("overlay digest is generated from the overlay directory")
	}
	dir := filepath.Join(filepath.Dir(file), "overlay")
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return r, fmt.Errorf("%s must be a directory", dir)
		}
		archive, err := packOverlay(dir)
		if err != nil {
			return r, err
		}
		r.Overlay = digest(archive)
		if err = writeFile(filepath.Join(out, "overlays", r.Overlay+".tar.zst"), archive); err != nil {
			return r, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return r, err
	}
	return r, r.validate()
}

// BuildRegistry writes a static registry. Publish latest.json last.
func BuildRegistry(ports, out string) error {
	idx := index{Schema: schema}
	err := filepath.WalkDir(ports, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "overlay" {
			return fs.SkipDir
		}
		if d.Name() != "release.json" || d.IsDir() {
			return nil
		}
		r, err := readPort(path, out)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		idx.Releases = append(idx.Releases, r)
		return nil
	})
	if err != nil {
		return err
	}
	if len(idx.Releases) == 0 {
		return fmt.Errorf("no release.json under %s", ports)
	}
	if _, err = idx.catalog(); err != nil {
		return err
	}
	slices.SortFunc(idx.Releases, func(a, b release) int { return strings.Compare(a.id(), b.id()) })
	if _, err = os.Stat(filepath.Join(out, "latest.json")); err == nil {
		tmp, err := os.MkdirTemp("", "tine-registry-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		old, err := (store{registry: out, cache: tmp}).index()
		if err != nil {
			return err
		}
		byID := map[string]release{}
		for _, r := range idx.Releases {
			byID[r.id()] = r
		}
		for _, r := range old.Releases {
			if !reflect.DeepEqual(r, byID[r.id()]) {
				return fmt.Errorf("keep published %s unchanged and add a revision", r.id())
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	body, err := compress(encoded(idx))
	if err != nil {
		return err
	}
	sum := digest(body)
	if err = writeFile(filepath.Join(out, "snapshots", sum+".json.zst"), body); err != nil {
		return err
	}
	return writeFile(filepath.Join(out, "latest.json"), encoded(pointer{Schema: schema, Snapshot: "sha256:" + sum}))
}
