package helper

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildTarGz(t *testing.T, writeFn func(tw *tar.Writer, gw *gzip.Writer)) string {
	t.Helper()
	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	tw := tar.NewWriter(gw)
	writeFn(tw, gw)
	src := filepath.Join(t.TempDir(), "archive.tar.gz")
	if err := os.WriteFile(src, gz.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestUnTarReturnsErrorOnTruncatedArchiveWithoutHanging(t *testing.T) {
	src := buildTarGz(t, func(tw *tar.Writer, gw *gzip.Writer) {
		if err := tw.WriteHeader(&tar.Header{
			Name:     "nginx-ui",
			Mode:     0o755,
			Size:     1024,
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		// Write fewer bytes than header.Size and close gzip without tar trailer.
		_, _ = tw.Write([]byte("partial"))
		_ = gw.Close()
	})

	done := make(chan error, 1)
	go func() { done <- UnTar(t.TempDir(), src) }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error for truncated archive, got nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("UnTar hung in infinite loop on truncated tar.gz archive")
	}
}

func TestUnTarCreatesMissingParentDirsAndHandlesDoubleDotFilename(t *testing.T) {
	payload := []byte("binary-data")
	src := buildTarGz(t, func(tw *tar.Writer, gw *gzip.Writer) {
		for _, name := range []string{"nested/bin/nginx-ui", "release/v1..2.txt"} {
			if err := tw.WriteHeader(&tar.Header{
				Name:     name,
				Mode:     0o644,
				Size:     int64(len(payload)),
				Typeflag: tar.TypeReg,
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(payload); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
	})

	dst := t.TempDir()
	if err := UnTar(dst, src); err != nil {
		t.Fatalf("UnTar failed: %v", err)
	}
	for _, rel := range []string{filepath.Join("nested", "bin", "nginx-ui"), filepath.Join("release", "v1..2.txt")} {
		got, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("expected extracted %s=%q, got %q (err=%v)", rel, payload, got, err)
		}
	}
}

func TestUnTarSkipsPathTraversalEntries(t *testing.T) {
	parent := t.TempDir()
	dst := filepath.Join(parent, "dst")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	src := buildTarGz(t, func(tw *tar.Writer, gw *gzip.Writer) {
		entries := map[string][]byte{
			"../escaped.txt": []byte("bad"),
			"ok.txt":         []byte("good"),
		}
		for name, data := range entries {
			if err := tw.WriteHeader(&tar.Header{
				Name:     name,
				Mode:     0o644,
				Size:     int64(len(data)),
				Typeflag: tar.TypeReg,
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
	})

	if err := UnTar(dst, src); err != nil {
		t.Fatalf("UnTar failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "escaped.txt")); !os.IsNotExist(err) {
		t.Fatalf("path traversal entry escaped destination: err=%v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "ok.txt"))
	if err != nil || string(got) != "good" {
		t.Fatalf("expected ok.txt=good, got %q (err=%v)", got, err)
	}
}

func TestUnTarSurfacesExtractionErrors(t *testing.T) {
	dst := t.TempDir()
	// Pre-create a directory at the exact path where the archive tries to write a regular file.
	if err := os.Mkdir(filepath.Join(dst, "occupied"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := buildTarGz(t, func(tw *tar.Writer, gw *gzip.Writer) {
		payload := []byte("data")
		if err := tw.WriteHeader(&tar.Header{
			Name:     "occupied",
			Mode:     0o644,
			Size:     int64(len(payload)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(payload); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
	})

	if err := UnTar(dst, src); err == nil {
		t.Fatal("expected extraction error when target file path is a directory, got nil")
	}
}
