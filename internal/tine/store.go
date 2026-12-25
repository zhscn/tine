package tine

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

func tempFor(path string) (*os.File, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	// Buck2 reads every file in .buckconfig.d, including transient files.
	if path == cellFile {
		dir = "."
	}
	return os.CreateTemp(dir, ".tmp-")
}

// Preserve inode and timestamps on a no-op sync.
func writeFile(path string, data []byte) error {
	old, err := os.ReadFile(path)
	if err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := tempFor(path)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

type store struct {
	registry, cache string
	offline         bool
}

func remote(path string) bool {
	return strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://")
}

func (s store) open(ref string) (io.ReadCloser, error) {
	if !remote(ref) {
		if s.registry == "" {
			return nil, fmt.Errorf("set TINE_REGISTRY or [registry].url in tine.toml to fetch %s", ref)
		}
		if !remote(s.registry) {
			return os.Open(filepath.Join(s.registry, ref))
		}
		ref = strings.TrimRight(s.registry, "/") + "/" + ref
	}
	if s.offline {
		return nil, fmt.Errorf("offline: missing %s", ref)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Get(ref)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", ref, resp.Status)
	}
	return resp.Body, nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (s store) object(ref, sum string) (string, error) {
	if !sha.MatchString(sum) {
		return "", fmt.Errorf("invalid digest for %s", ref)
	}
	path := filepath.Join(s.cache, "sha256", sum)
	if actual, err := fileSum(path); err == nil {
		if actual == sum {
			return path, nil
		}
		if s.offline {
			return "", fmt.Errorf("cached SHA-256 mismatch for %s", ref)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	src, err := s.open(ref)
	if err != nil {
		return "", err
	}
	defer src.Close()
	f, err := tempFor(path)
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), src)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if actual := fmt.Sprintf("%x", h.Sum(nil)); actual != sum {
		return "", fmt.Errorf("%s: SHA-256 mismatch: expected %s, got %s", ref, sum, actual)
	}
	return path, os.Rename(f.Name(), path)
}

type pointer struct {
	Schema   int    `json:"schema"`
	Snapshot string `json:"snapshot"`
}

func readLimited(r io.Reader, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, n+1))
	if int64(len(b)) > n {
		return nil, fmt.Errorf("data exceeds %d bytes", n)
	}
	return b, err
}

func (s store) index() (index, error) {
	var idx index
	key := filepath.Join(s.cache, "registries", digest([]byte(s.registry)), "latest.json")
	var data []byte
	var err error
	if s.offline && remote(s.registry) {
		data, err = os.ReadFile(key)
		if err != nil {
			return idx, fmt.Errorf("offline registry pointer: %w", err)
		}
	} else {
		f, err := s.open("latest.json")
		if err != nil {
			return idx, err
		}
		defer f.Close()
		data, err = readLimited(f, 4096)
		if err != nil {
			return idx, err
		}
	}
	var p pointer
	if err = decode(data, &p); err != nil {
		return idx, fmt.Errorf("latest.json: %w", err)
	}
	sum, ok := strings.CutPrefix(p.Snapshot, "sha256:")
	if !ok || p.Schema != schema || !sha.MatchString(sum) {
		return idx, fmt.Errorf("invalid latest.json")
	}
	path, err := s.object("snapshots/"+sum+".json.zst", sum)
	if err != nil {
		return idx, err
	}
	f, err := os.Open(path)
	if err != nil {
		return idx, err
	}
	defer f.Close()
	reader, err := zstd.NewReader(f, zstd.WithDecoderMaxMemory(128<<20))
	if err != nil {
		return idx, err
	}
	defer reader.Close()
	body, err := readLimited(reader, 128<<20)
	if err != nil {
		return idx, err
	}
	if err = decode(body, &idx); err != nil {
		return idx, fmt.Errorf("registry snapshot: %w", err)
	}
	if _, err = idx.catalog(); err != nil {
		return idx, err
	}
	if remote(s.registry) && !s.offline {
		err = writeFile(key, data)
	}
	return idx, err
}
