package helper

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func UnTar(dst, src string) (err error) {
	fr, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("unTar open src error: %w", err)
	}
	defer fr.Close()

	gr, err := gzip.NewReader(fr)
	if err != nil {
		return fmt.Errorf("unTar gzip.NewReader error: %w", err)
	}
	defer gr.Close()

	cleanDst, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf("unTar resolve dst error: %w", err)
	}
	cleanDst = filepath.Clean(cleanDst)
	tr := tar.NewReader(gr)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("unTar tr.Next() error: %w", err)
		}
		if hdr == nil {
			continue
		}

		dstFileDir, ok := safeTarTargetPath(cleanDst, hdr.Name)
		if !ok {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err = os.MkdirAll(dstFileDir, 0o755); err != nil {
				return fmt.Errorf("unTar os.MkdirAll error: %w", err)
			}
		case tar.TypeReg:
			if err = extractTarRegFile(dstFileDir, hdr, tr); err != nil {
				return err
			}
		}
	}
}

func safeTarTargetPath(cleanDst, entryName string) (string, bool) {
	// Normalize Windows-style separators so traversal entries are rejected on all platforms.
	normalized := filepath.FromSlash(strings.ReplaceAll(entryName, "\\", "/"))
	if !filepath.IsLocal(normalized) {
		return "", false
	}
	target := filepath.Join(cleanDst, normalized)
	prefix := cleanDst
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if target != cleanDst && !strings.HasPrefix(target, prefix) {
		return "", false
	}
	return target, true
}

func extractTarRegFile(dstPath string, hdr *tar.Header, tr *tar.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("unTar os.MkdirAll error: %w", err)
	}
	mode := hdr.FileInfo().Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	file, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_TRUNC|os.O_CREATE, mode)
	if err != nil {
		return fmt.Errorf("unTar os.OpenFile error: %w", err)
	}
	if _, err = io.Copy(file, tr); err != nil {
		_ = file.Close()
		return fmt.Errorf("unTar io.Copy error: %w", err)
	}
	if err = file.Close(); err != nil {
		return fmt.Errorf("unTar file.Close error: %w", err)
	}
	return nil
}

func ExistDir(dirname string) bool {
	fi, err := os.Stat(dirname)
	return (err == nil || os.IsExist(err)) && fi.IsDir()
}
