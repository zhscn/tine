// Package cache locates the shared package and developer tool cache.
package cache

import (
	"os"
	"path/filepath"
)

func Dir() (string, error) {
	if root := os.Getenv("TINE_CACHE"); root != "" {
		return filepath.Abs(root)
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tine"), nil
}
