package helper

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
)

func UnTar(dst, src string) (err error) {
	fr, err := os.Open(src)
	if err != nil {
		return errors.Wrap(err, "unTar open src error")
	}
	defer fr.Close()

	gr, err := gzip.NewReader(fr)
	if err != nil {
		return errors.Wrap(err, "unTar gzip.NewReader error")
	}
	defer gr.Close()

	cleanDst, err := filepath.Abs(dst)
	if err != nil {
		return errors.Wrap(err, "unTar resolve dst error")
	}
	cleanDst = filepath.Clean(cleanDst)
	tr := tar.NewReader(gr)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.Wrap(err, "unTar tr.Next() error")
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
				return errors.Wrap(err, "unTar os.MkdirAll error")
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
		return errors.Wrap(err, "unTar os.MkdirAll error")
	}
	mode := hdr.FileInfo().Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	file, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_TRUNC|os.O_CREATE, mode)
	if err != nil {
		return errors.Wrap(err, "unTar os.OpenFile error")
	}
	if _, err = io.Copy(file, tr); err != nil {
		_ = file.Close()
		return errors.Wrap(err, "unTar io.Copy error")
	}
	if err = file.Close(); err != nil {
		return errors.Wrap(err, "unTar file.Close error")
	}
	return nil
}

func ExistDir(dirname string) bool {
	fi, err := os.Stat(dirname)
	return (err == nil || os.IsExist(err)) && fi.IsDir()
}
