package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func writeIncludeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func collectIncludedStatements(path, content string) []string {
	var statements []string
	VisitStatementsWithIncludes(path, []byte(content), func(statement []string, depth int) {
		statements = append(statements, fmt.Sprintf("%d:%s", depth, strings.Join(statement, " ")))
	})
	return statements
}

func TestVisitStatementsWithIncludesSplicesIncludedFilesInPlace(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "a.conf"), "ssl_certificate a.cer;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "b.conf"), "include snippets/nested.inc;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "nested.inc"), "ssl_certificate_key \"b.key\";\n")

	content := `server {
    listen 443 ssl;
    include snippets/*.conf;
    include missing.d/*.conf;
    include missing.conf;
    include $variable.conf;
    server_name example.com;
}`
	got := collectIncludedStatements("", content)
	want := []string{
		"0:server",
		"0:listen 443 ssl",
		"0:include snippets/*.conf",
		"1:ssl_certificate a.cer",
		"1:include snippets/nested.inc",
		"2:ssl_certificate_key b.key",
		"0:include missing.d/*.conf",
		"0:include missing.conf",
		"0:include $variable.conf",
		"0:server_name example.com",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}
}

func TestVisitStatementsWithIncludesStopsAtCyclesAndDepth(t *testing.T) {
	root := useDataValidationRoot(t)
	sitePath := filepath.Join(root, "sites-available", "example")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "a.conf"), "include snippets/b.conf;\nssl_certificate a.cer;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "b.conf"), "include snippets/a.conf;\ninclude sites-available/example;\n")
	siteContent := "include snippets/a.conf;\n"
	writeIncludeTestFile(t, sitePath, siteContent)

	got := collectIncludedStatements(sitePath, siteContent)
	want := []string{
		"0:include snippets/a.conf",
		"1:include snippets/b.conf",
		"2:include snippets/a.conf",
		"2:include sites-available/example",
		"1:ssl_certificate a.cer",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}

	for i := 0; i < maxConfigIncludeDepth+2; i++ {
		writeIncludeTestFile(t, filepath.Join(root, fmt.Sprintf("depth%d.conf", i)),
			fmt.Sprintf("include depth%d.conf;", i+1))
	}
	deepest := 0
	VisitStatementsWithIncludes("", []byte("include depth0.conf;"), func(_ []string, depth int) {
		deepest = max(deepest, depth)
	})
	if deepest != maxConfigIncludeDepth {
		t.Fatalf("deepest include level = %d, want %d", deepest, maxConfigIncludeDepth)
	}
}

func collectIncludedBlocks(walk IncludeWalk, path, content string) []string {
	var statements []string
	walk.Visit = func(statement []string, block string, depth int) {
		statements = append(statements, fmt.Sprintf("%d:%s:%s", depth, block, strings.Join(statement, " ")))
	}
	walk.Run(path, []byte(content))
	return statements
}

func TestIncludeWalkReportsTheBlockOfEachStatement(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "names.conf"), "server_name included.test;\n")
	// A file that closes more blocks than it opens, and one that leaves a
	// block open, must not change the blocks of the file that includes them.
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "closing.conf"), "}\n}\nlisten 81;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "open.conf"), "location / {\nreturn 204;\n")

	content := `map $host $backend {
    server_name one;
}
server {
    include snippets/names.conf;
    content_by_lua_block {
        local closing = "}"
        ngx.say("server_name lua.test;")
    }
    location / {
        if ($request_method = POST) {
            return 405;
        }
        proxy_pass http://127.0.0.1;
    }
    include snippets/closing.conf;
    include snippets/open.conf;
    server_name example.test;
}
listen 80;`
	got := collectIncludedBlocks(IncludeWalk{}, "", content)
	want := []string{
		"0::map $host $backend",
		"0:map:server_name one",
		"0::server",
		"0:server:include snippets/names.conf",
		"1:server:server_name included.test",
		"0:server:content_by_lua_block",
		"0:server:location /",
		"0:location:if ($request_method = POST)",
		"0:if:return 405",
		"0:location:proxy_pass http://127.0.0.1",
		"0:server:include snippets/closing.conf",
		"1:server:listen 81",
		"0:server:include snippets/open.conf",
		"1:server:location /",
		"1:location:return 204",
		"0:server:server_name example.test",
		"0::listen 80",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}
}

func TestIncludeWalkSkipsTheFilesAllowRefuses(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "a.conf"), "listen 80;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "b.conf"), "listen 81;\ninclude snippets/c.inc;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "c.inc"), "listen 82;\n")

	var asked []string
	walk := IncludeWalk{Allow: func(path string) (string, bool) {
		asked = append(asked, filepath.Base(path))
		return path, filepath.Base(path) != "b.conf"
	}}
	got := collectIncludedBlocks(walk, "", "include snippets/*.conf;\nlisten 83;\n")
	want := []string{
		"0::include snippets/*.conf",
		"1::listen 80",
		"0::listen 83",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}
	// The refused file is never read, so neither is what it includes.
	if want := []string{"a.conf", "b.conf"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("asked = %#v, want %#v", asked, want)
	}
}

// TestIncludeWalkReadsThePathAllowReturns asserts that a file is read by the
// path Allow hands back, not by the one the include matched, so the file
// read is the one Allow checked.
func TestIncludeWalkReadsThePathAllowReturns(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "matched.conf"), "listen 80;\n")
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "checked.conf"), "listen 81;\n")

	walk := IncludeWalk{Allow: func(path string) (string, bool) {
		return filepath.Join(filepath.Dir(path), "checked.conf"), filepath.Base(path) == "matched.conf"
	}}
	got := collectIncludedBlocks(walk, "", "include snippets/matched.conf;\n")
	want := []string{
		"0::include snippets/matched.conf",
		"1::listen 81",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}
}

// TestIncludeWalkListsOnlyTheDirectoriesAllowDirAccepts asserts that a glob
// never lists a directory AllowDir refuses, so nothing it holds is matched.
func TestIncludeWalkListsOnlyTheDirectoriesAllowDirAccepts(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "a", "x.conf"), "listen 80;\n")
	writeIncludeTestFile(t, filepath.Join(root, "b", "x.conf"), "listen 81;\n")

	var asked []string
	walk := IncludeWalk{AllowDir: func(dir string) bool {
		asked = append(asked, filepath.Base(dir))
		return filepath.Base(dir) != "b"
	}}
	got := collectIncludedBlocks(walk, "", "include */*.conf;\n")
	want := []string{
		"0::include */*.conf",
		"1::listen 80",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}
	if !slices.Contains(asked, filepath.Base(root)) || !slices.Contains(asked, "b") {
		t.Fatalf("asked = %#v, want the conf dir and b among them", asked)
	}
}

// TestIncludeWalkFollowsOnlyTheIncludesFollowAccepts asserts that Follow
// decides, by block, which includes are expanded.
func TestIncludeWalkFollowsOnlyTheIncludesFollowAccepts(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "snippets", "a.conf"), "listen 80;\n")

	walk := IncludeWalk{Follow: func(block string) bool { return block != "location" }}
	got := collectIncludedBlocks(walk, "", "server {\n    include snippets/a.conf;\n    location / {\n        include snippets/a.conf;\n    }\n}\n")
	want := []string{
		"0::server",
		"0:server:include snippets/a.conf",
		"1:server:listen 80",
		"0:server:location /",
		"0:location:include snippets/a.conf",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements = %#v, want %#v", got, want)
	}
}
