package config

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/uozi-tech/cosy/logger"
)

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// compareConfigs compares two entries by key alone. It returns 0 for equal
// values and for an unknown key.
func compareConfigs(a, b Config, key string) int {
	switch key {
	case "name":
		return cmp.Compare(a.Name, b.Name)
	case "modified_at":
		return a.ModifiedAt.Compare(b.ModifiedAt)
	case "status":
		return cmp.Compare(a.Status, b.Status)
	case "namespace_id":
		return cmp.Compare(a.NamespaceID, b.NamespaceID)
	case "index":
		return cmp.Compare(a.Index, b.Index)
	}
	return 0
}

// Sort sorts configs in place by key, ascending when order is "asc" and
// descending otherwise. Folders and files stay apart: folders come first in
// ascending order and last in descending order. Entries with equal values are
// listed by name, A to Z in both directions.
func Sort(key string, order string, configs []Config) []Config {
	slices.SortStableFunc(configs, func(a, b Config) int {
		result := cmp.Or(
			boolToInt(b.IsDir)-boolToInt(a.IsDir),
			compareConfigs(a, b, key),
		)
		if order != "asc" {
			result = -result
		}
		return cmp.Or(result, cmp.Compare(a.Name, b.Name))
	})
	return configs
}

func GetConfigList(relativePath string, filter func(file os.FileInfo) bool) ([]Config, error) {
	resolvedPath, err := ResolveConfPath(relativePath)
	if err != nil {
		return nil, err
	}

	configFiles, err := nginx.ReadDir(resolvedPath)
	if err != nil {
		return nil, err
	}

	configs := make([]Config, 0)

	for i := range configFiles {
		file := configFiles[i]
		fileInfo, err := file.Info()
		if err != nil {
			logger.Error("Get File Info Error", file.Name(), err)
			continue
		}

		if filter != nil && !filter(fileInfo) {
			continue
		}

		switch mode := fileInfo.Mode(); {
		case mode.IsRegular(): // regular file, not a hidden file
			if "." == file.Name()[0:1] {
				continue
			}
		case mode&os.ModeSymlink != 0: // is a symbol
			var targetPath string
			targetPath, err = nginx.Readlink(filepath.Join(resolvedPath, file.Name()))
			if err != nil {
				logger.Error("Read Symlink Error", targetPath, err)
				continue
			}
			// a relative target (sites-enabled/foo.conf -> ../sites-available/foo.conf)
			// is relative to the symlink's directory, not to the working directory
			if !filepath.IsAbs(targetPath) {
				targetPath = filepath.Join(resolvedPath, targetPath)
			}

			var targetInfo os.FileInfo
			targetInfo, err = nginx.Stat(targetPath)
			if err != nil {
				logger.Error("Stat Error", targetPath, err)
				continue
			}
			// hide the file if it's target file is a directory
			if targetInfo.IsDir() {
				continue
			}
		}

		configs = append(configs, Config{
			Name:       file.Name(),
			ModifiedAt: fileInfo.ModTime(),
			Size:       fileInfo.Size(),
			IsDir:      fileInfo.IsDir(),
		})
	}

	return configs, nil
}
