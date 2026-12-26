package tine

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
)

func extract(archive, dir, prefix string, overlay bool) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	magic, err := br.Peek(4)
	if err != nil {
		return err
	}
	var stream io.Reader = br
	switch {
	case string(magic[:2]) == "\x1f\x8b":
		gz, err := gzip.NewReader(br)
		if err != nil {
			return err
		}
		defer gz.Close()
		stream = gz
	case string(magic) == "\x28\xb5\x2f\xfd":
		z, err := zstd.NewReader(br, zstd.WithDecoderMaxMemory(256<<20))
		if err != nil {
			return err
		}
		defer z.Close()
		stream = z
	}
	tr := tar.NewReader(stream)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	count := 0
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
		if (name == "." || name == "") && h.Typeflag == tar.TypeDir {
			continue
		}
		if !validPath(name) {
			return fmt.Errorf("unsafe archive path %q", h.Name)
		}
		if prefix != "" {
			if !strings.HasPrefix(name, prefix+"/") {
				continue
			}
			name = strings.TrimPrefix(name, prefix+"/")
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || overlay && !overlayPath(name) {
			return fmt.Errorf("unsupported archive entry %q", name)
		}
		count++
		if count > 500000 || h.Size > (8<<30)-total {
			return fmt.Errorf("archive too large")
		}
		total += h.Size
		if err = root.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if h.Mode&0111 != 0 {
			mode = 0755
		}
		dest, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(dest, tr)
		if closeErr := dest.Close(); err != nil {
			return err
		} else if closeErr != nil {
			return closeErr
		}
	}
	if count == 0 {
		return fmt.Errorf("no files under strip_prefix %q", prefix)
	}
	return nil
}

func applyOverlay(tree, overlay string) error {
	patches, err := os.ReadDir(filepath.Join(overlay, "patches"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, patch := range patches {
		file := filepath.Join(overlay, "patches", patch.Name())
		cmd := exec.Command("git", "apply", "--no-index", "--whitespace=nowarn", "-p1", file)
		cmd.Dir = tree
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(tree)}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", filepath.Base(file), err, out)
		}
		if err := filepath.WalkDir(tree, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 || d.Name() == ".git" {
				return fmt.Errorf("unsupported patched path %q", path)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	files := filepath.Join(overlay, "files")
	if _, err := os.Stat(files); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return fs.WalkDir(os.DirFS(files), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(filepath.Join(files, name))
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		dest := filepath.Join(tree, name)
		if err = writeFile(dest, data); err != nil {
			return err
		}
		return os.Chmod(dest, info.Mode().Perm())
	})
}

func (s store) stage(r release, dir string) error {
	archive, err := s.object(r.Source.URL, r.Source.SHA256)
	if err != nil {
		return err
	}
	tree := filepath.Join(dir, "tree")
	if err = os.MkdirAll(tree, 0755); err != nil {
		return err
	}
	if err = extract(archive, tree, r.Source.Prefix, false); err != nil {
		return err
	}
	if r.Overlay != "" {
		file, err := s.object("overlays/"+r.Overlay+".tar.zst", r.Overlay)
		if err != nil {
			return err
		}
		overlay := filepath.Join(dir, "overlay")
		if err = os.Mkdir(overlay, 0755); err != nil {
			return err
		}
		if err = extract(file, overlay, "", true); err != nil {
			return err
		}
		if err = applyOverlay(tree, overlay); err != nil {
			return err
		}
	}
	cell := filepath.Join(tree, r.CellPath)
	if st, err := os.Stat(cell); err != nil || !st.IsDir() {
		return fmt.Errorf("cell_path %q is not a directory", r.CellPath)
	}
	prepared := filepath.Join(dir, "ready")
	if err = os.Mkdir(prepared, 0755); err != nil {
		return err
	}
	if err = os.Rename(cell, filepath.Join(prepared, "src")); err != nil {
		return err
	}
	return writeFile(filepath.Join(prepared, "key"), []byte(r.treeKey()))
}

func (r release) treeKey() string {
	return digest(encoded([]string{"v1", r.Source.SHA256, r.Source.Prefix, r.Overlay, r.CellPath}))
}
