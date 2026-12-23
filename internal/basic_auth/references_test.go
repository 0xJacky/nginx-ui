package basic_auth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const usesStaff = "auth_basic x; auth_basic_user_file nginx-ui/auth/staff.htpasswd;\n"

func writeConfig(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	previous := settings.NginxSettings.ConfigPath
	settings.NginxSettings.ConfigPath = filepath.Join(dir, "nginx.conf")
	t.Cleanup(func() { settings.NginxSettings.ConfigPath = previous })
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func TestDeleteFindsEveryUse(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "extra.conf")
	require.NoError(t, os.WriteFile(outside, []byte("server { "+usesStaff+"}"), 0o644))

	for name, c := range map[string]struct {
		files map[string]string
		want  Reference
	}{
		"snippet": {
			map[string]string{"snippets/auth.conf": usesStaff},
			Reference{File: "snippets/auth.conf", Server: -1},
		},
		"server in conf.d": {
			map[string]string{"conf.d/app.conf": "server { server_name a; location /x { " + usesStaff + "} }"},
			Reference{File: "conf.d/app.conf", ServerName: "a", Location: "/x"},
		},
		"http block of nginx.conf": {
			map[string]string{"nginx.conf": "events {}\nhttp { " + usesStaff + "}"},
			Reference{File: "nginx.conf", Server: -1},
		},
		"second server of nginx.conf": {
			map[string]string{"nginx.conf": "http { server { listen 80; } server { " + usesStaff + "} }"},
			Reference{File: "nginx.conf", Server: 1},
		},
		"nested include": {
			map[string]string{
				"sites-available/app": "server { include parts/a.conf; }",
				"parts/a.conf":        "include parts/b/*.conf;",
				"parts/b/auth.conf":   usesStaff,
			},
			Reference{File: "parts/b/auth.conf", Server: -1},
		},
		"include outside the configuration directory": {
			map[string]string{"nginx.conf": "http { include " + outside + "; }"},
			Reference{File: filepath.ToSlash(outside)},
		},
		"unparsable site": {
			map[string]string{"sites-available/broken": "server { location / { " + usesStaff},
			Reference{File: "sites-available/broken", Site: "broken", Server: -1},
		},
		"unparsable include": {
			map[string]string{
				"nginx.conf":     "http { include parts/*.conf; }",
				"parts/bad.conf": "} " + usesStaff,
			},
			Reference{File: "parts/bad.conf", Server: -1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := setup(t)
			file := create(t, "staff")
			create(t, "other")
			writeConfig(t, dir, c.files)

			c.want.Slug = "staff"
			assert.Equal(t, []Reference{c.want}, ScanUsage().References)
			assertErrCode(t, Delete(file.ID), ErrFileInUse)
			assert.FileExists(t, FilePath("staff"))
		})
	}
}

func TestReferencesAreReportedOnce(t *testing.T) {
	dir := setup(t)
	writeConfig(t, dir, map[string]string{
		"nginx.conf":          "http { include conf.d/*.conf; include sites-enabled/*; }",
		"conf.d/loop.conf":    "include conf.d/*.conf;",
		"sites-available/app": "server { include snippets/auth.conf; " + usesStaff + "}",
		"sites-available/two": "server { include snippets/auth.conf; }",
		"snippets/auth.conf":  usesStaff,
	})
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sites-enabled"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(dir, "sites-available/app"), filepath.Join(dir, "sites-enabled/app")))

	refs := ScanUsage().References
	assert.ElementsMatch(t, []Reference{
		{File: "sites-available/app", Site: "app", Slug: "staff"},
		{File: "snippets/auth.conf", Server: -1, Slug: "staff"},
	}, refs)
	assert.Equal(t, "site app, file snippets/auth.conf", describeReferences(refs))
}

func TestUnrelatedFilesDoNotBlockTheDeletion(t *testing.T) {
	dir := setup(t)
	file := create(t, "staff")
	writeConfig(t, dir, map[string]string{
		"nginx.conf":          "http { include conf.d/*.conf; include missing/*.conf; }",
		"conf.d/other.conf":   "server { auth_basic x; auth_basic_user_file /srv/other/nginx-ui/auth/staff.htpasswd; }",
		"conf.d/comment.conf": "# auth_basic_user_file nginx-ui/auth/staff.htpasswd;\n",
		"sites-available/bad": "server { auth_basic_user_file nginx-ui/auth/staff-2.htpasswd;",
	})
	assert.Empty(t, ScanUsage().SitesUsing("staff"))
	require.NoError(t, Delete(file.ID))
}

func TestSitesUseFilesThroughTheirIncludes(t *testing.T) {
	dir := setup(t)
	writeConfig(t, dir, map[string]string{
		"sites-available/direct":   "server { " + usesStaff + "}",
		"sites-available/included": "server { include snippets/auth.conf; }",
		"sites-available/broken":   "server { " + usesStaff,
		"sites-available/none":     "server { listen 80; }",
		"snippets/auth.conf":       "include snippets/more.conf;",
		"snippets/more.conf":       usesStaff,
	})
	assert.ElementsMatch(t, []string{"direct", "included", "broken"}, ScanUsage().SitesUsing("staff"))
	assert.Equal(t, []string{"staff"}, Slugs("server { include snippets/auth.conf; }"))
	assert.Equal(t, []string{"staff"}, Slugs("server { "+usesStaff))
	assert.Empty(t, Slugs("server { listen 80; }"))
}

func TestReadFilesReportsUnreadableFiles(t *testing.T) {
	setup(t)
	create(t, "staff")
	require.NoError(t, os.Mkdir(FilePath("broken"), 0o755))

	files, err := ReadFiles([]string{"staff", "gone", "broken", "../x"})
	assert.Equal(t, map[string]string{DirectivePath("staff"): ""}, files)
	assertErrCode(t, err, ErrReadFile)
}

func TestIsDeletedNeedsTheRecordGone(t *testing.T) {
	setup(t)
	file := create(t, "staff")
	isDeleted := func() bool {
		deleted, err := IsDeleted("staff")
		require.NoError(t, err)
		return deleted
	}
	assert.False(t, isDeleted())
	require.NoError(t, os.Remove(FilePath("staff")))
	assert.False(t, isDeleted(), "the file is only missing")
	require.NoError(t, Delete(file.ID))
	assert.True(t, isDeleted())
}

func TestDeleteRefusesWhenAFileCannotBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	dir := setup(t)
	file := create(t, "staff")
	writeConfig(t, dir, map[string]string{"sites-available/app": "server { " + usesStaff + "}"})
	site := filepath.Join(dir, "sites-available/app")
	require.NoError(t, os.Chmod(site, 0))
	assertErrCode(t, Delete(file.ID), ErrScanUsage)
	assert.FileExists(t, FilePath("staff"))

	require.NoError(t, os.Chmod(site, 0o644))
	assertErrCode(t, Delete(file.ID), ErrFileInUse)
}

func TestDeleteRefusesWhenAnIncludeCannotBeResolved(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every directory")
	}
	for _, pattern := range []string{"private/*.conf", "private/a.conf"} {
		t.Run(pattern, func(t *testing.T) {
			dir := setup(t)
			file := create(t, "staff")
			writeConfig(t, dir, map[string]string{
				"nginx.conf":     "http { include " + pattern + "; }",
				"private/a.conf": usesStaff,
			})
			private := filepath.Join(dir, "private")
			require.NoError(t, os.Chmod(private, 0))
			t.Cleanup(func() { _ = os.Chmod(private, 0o755) })
			assertErrCode(t, Delete(file.ID), ErrScanUsage)
		})
	}
}

func TestHarmlessEntriesDoNotBlockTheDeletion(t *testing.T) {
	dir := setup(t)
	file := create(t, "staff")
	writeConfig(t, dir, map[string]string{
		"nginx.conf":      "http { include parts/*/*.conf; }",
		"parts/file":      "gzip on;",
		"parts/on/a.conf": "gzip on;",
		"conf.d/a.conf":   "gzip on;",
	})
	require.NoError(t, os.Symlink("loop", filepath.Join(dir, "conf.d/loop")))
	require.NoError(t, os.Symlink("gone", filepath.Join(dir, "conf.d/gone")))
	require.NoError(t, os.Symlink(dir, filepath.Join(dir, "conf.d/dir")))
	require.NoError(t, ScanUsage().Err())
	require.NoError(t, Delete(file.ID))
}

func TestASiteIncludedByAnotherSiteIsStillASite(t *testing.T) {
	dir := setup(t)
	writeConfig(t, dir, map[string]string{
		"sites-available/a": "include sites-available/b;",
		"sites-available/b": "server { " + usesStaff + "}",
	})
	usage := ScanUsage()
	assert.Equal(t, []Reference{{File: "sites-available/b", Site: "b", Slug: "staff"}}, usage.References)
	assert.Equal(t, []string{"a", "b"}, usage.SitesUsing("staff"))
}
