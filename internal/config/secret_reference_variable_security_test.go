package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

func TestSecretPathPatternsMatchWhatAVariableCanHold(t *testing.T) {
	const base = "/etc/nginx"
	for _, tt := range []struct {
		name    string
		value   string
		match   []string
		noMatch []string
	}{
		{
			name:    "one variable element",
			value:   "auth/$realm/users",
			match:   []string{"/etc/nginx/auth/corp/users", "/etc/nginx/auth/$realm/users"},
			noMatch: []string{"/etc/nginx/auth/corp/users.bak", "/etc/nginx/html/corp/users", "/etc/nginx/auth/corp/notes"},
		},
		{
			name:  "a variable holding several elements",
			value: "auth/$realm/users",
			match: []string{"/etc/nginx/auth/a/b/users", "/etc/nginx/auth/a/b/c/users"},
		},
		{
			name:  "an empty variable between two slashes",
			value: "auth/$realm/users",
			match: []string{"/etc/nginx/auth/users"},
		},
		{
			name:    "several variables",
			value:   "auth/$tenant/$realm/users",
			match:   []string{"/etc/nginx/auth/a/b/users", "/etc/nginx/auth/a/users", "/etc/nginx/auth/a/b/c/users"},
			noMatch: []string{"/etc/nginx/users", "/etc/nginx/auth/a/b/users2"},
		},
		{
			name:    "variable inside a file name",
			value:   "ssl/${host}_key.der",
			match:   []string{"/etc/nginx/ssl/example.com_key.der", "/etc/nginx/ssl/sub/example.com_key.der"},
			noMatch: []string{"/etc/nginx/ssl/example.com.crt", "/etc/nginx/ssl/example.com_key.pem"},
		},
		{
			name:    "regex capture",
			value:   "keys/$1.jwk",
			match:   []string{"/etc/nginx/keys/tenant.jwk"},
			noMatch: []string{"/etc/nginx/keys/tenant.json"},
		},
		{
			name:    "adjacent variables",
			value:   "auth/$a$b.users",
			match:   []string{"/etc/nginx/auth/x.users", "/etc/nginx/auth/x/y.users"},
			noMatch: []string{"/etc/nginx/auth/x.user"},
		},
		{
			name:    "absolute path",
			value:   "/srv/htpasswd/$host",
			match:   []string{"/srv/htpasswd/example.com", "/srv/htpasswd/a/b"},
			noMatch: []string{"/etc/nginx/srv/htpasswd/example.com", "/srv/other/example.com"},
		},
		{
			name:    "path that starts with a variable",
			value:   "$document_root/.htpasswd",
			match:   []string{"/var/www/site/.htpasswd", "/etc/nginx/html/.htpasswd"},
			noMatch: []string{"/etc/nginx/html/index.html"},
		},
		{
			name:    "dot elements away from the variables are cleaned",
			value:   "./auth//$realm/./users",
			match:   []string{"/etc/nginx/auth/corp/users"},
			noMatch: []string{"/etc/nginx/./auth/corp/users2"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			patterns, _, ok := secretPathPatterns(base, tt.value)
			require.True(t, ok)
			references := &SecretReferences{patterns: patterns}
			for _, path := range tt.match {
				require.True(t, references.matchesPattern(path), "%q must match %q", tt.value, path)
			}
			for _, path := range tt.noMatch {
				require.False(t, references.matchesPattern(path), "%q must not match %q", tt.value, path)
			}
		})
	}
}

// A path with nothing static to go by, or with a "." or ".." element touching
// a variable, cannot be matched by name, so it is taken to name any file.
func TestSecretPathPatternsRefuseValuesThatCanNameAnyFile(t *testing.T) {
	for _, value := range []string{
		"$file",
		"${file}",
		"$dir/$file",
		"/$file",
		"$a.$b",
		"auth/$realm/../users",
		"auth/$realm/..",
		"auth/$realm./users",
		"auth/.$realm",
		"auth/$a-$b-$c-$d-$e-$f-$g-$h-$i/users",
	} {
		t.Run(value, func(t *testing.T) {
			_, _, ok := secretPathPatterns("/etc/nginx", value)
			require.False(t, ok)
		})
	}
}

// declaredTestVariables assigns the variables the tests build paths from,
// as a working configuration must. Values without ".." keep the narrow
// patterns; a variable no directive assigns comes from a module and may climb.
const declaredTestVariables = "map $host $realm { default corp; } map $host $tenant { default acme; } " +
	"map $host $upstream_name { default api; }"

// variableSecretFixture writes a configuration that loads conf.d/site.conf,
// with the statements given inside its server block, next to files that no
// directive names.
func variableSecretFixture(t *testing.T, statements string) (root string, write func(name, content string) string) {
	t.Helper()
	root, write = secretReferenceFixture(t)
	write("nginx.conf", "events {}\nhttp {\n\t"+declaredTestVariables+"\n\tinclude conf.d/*.conf;\n}\n")
	write("conf.d/site.conf", "server {\n\tlisten 443 ssl;\n\t"+statements+"\n}\n")
	return root, write
}

// auth_basic_user_file, auth_jwt_key_file and the certificate key directives
// evaluate variables, so the file they open is only known per request. Every
// file the path can name is a secret, and the rest stays readable.
func TestSecretFileReferencesTreatVariablePathsAsPatterns(t *testing.T) {
	for _, tt := range []struct {
		name      string
		statement string
		secrets   []string
		public    []string
	}{
		{
			name:      "basic auth file with one variable element",
			statement: "auth_basic_user_file auth/$realm/users;",
			secrets:   []string{"auth/corp/users", "auth/users"},
			public:    []string{"auth/corp/notes.txt", "html/corp/users", "auth/corp/users.bak"},
		},
		{
			name:      "basic auth file with several variables",
			statement: "auth_basic_user_file auth/$tenant/$realm/users;",
			secrets:   []string{"auth/a/b/users", "auth/a/b/c/users"},
			public:    []string{"auth/a/b/readme.txt"},
		},
		{
			name:      "variable holding several elements",
			statement: "auth_basic_user_file auth/$realm/users;",
			secrets:   []string{"auth/a/b/users", "auth/a/b/c/d/users"},
		},
		{
			name:      "JSON Web Key Set",
			statement: "auth_jwt_key_file keys/$tenant.jwk;",
			secrets:   []string{"keys/acme.jwk"},
			public:    []string{"keys/acme.txt"},
		},
		{
			name:      "certificate key named after the server",
			statement: "ssl_certificate ssl/$ssl_server_name.crt; ssl_certificate_key ssl/$ssl_server_name.der;",
			secrets:   []string{"ssl/example.com.der"},
			public:    []string{"ssl/example.com.crt"},
		},
		{
			name:      "upstream client key",
			statement: "location / { proxy_ssl_certificate_key ssl/upstream-$upstream_name.der; }",
			secrets:   []string{"ssl/upstream-api.der"},
			public:    []string{"ssl/api.der"},
		},
		{
			name:      "key read through the OpenSSL store loader",
			statement: "ssl_certificate_key store:file:ssl/$host.der;",
			secrets:   []string{"ssl/example.com.der"},
			public:    []string{"ssl/example.com.crt"},
		},
		{
			name:      "path that starts with a variable",
			statement: "auth_basic_user_file $realm_dir/users;",
			secrets:   []string{"auth/corp/users", "users"},
			public:    []string{"auth/corp/notes.txt"},
		},
		{
			name:      "certificate key whose variable may complete a key source prefix",
			statement: "ssl_certificate_key $source:$path.der;",
			secrets:   []string{"auth/corp/users.der", "keys/site.der"},
			public:    []string{"keys/site.crt"},
		},
		{
			name:      "quoted path",
			statement: `auth_basic_user_file "auth/${realm}-users";`,
			secrets:   []string{"auth/corp-users"},
			public:    []string{"auth/corp"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, write := variableSecretFixture(t, tt.statement)
			var secrets, public []string
			for _, name := range tt.secrets {
				secrets = append(secrets, write(name, "admin:hash"))
			}
			for _, name := range tt.public {
				public = append(public, write(name, "public"))
			}
			public = append(public,
				write("ssl/site.crt", "certificate"),
				write("sites-available/disabled", "server { listen 80; }\n"),
				filepath.Join(root, "nginx.conf"),
				filepath.Join(root, "conf.d", "site.conf"),
			)

			references := SecretFileReferences()
			for _, path := range secrets {
				require.True(t, IsSecretFile(path, []byte("not pem"), references), "%s can be opened as a secret", path)
			}
			for _, path := range public {
				require.False(t, IsSecretFile(path, []byte("not pem"), references), "%s must stay readable", path)
			}
		})
	}
}

// A relative path resolves against the configuration prefix, and an absolute
// one that names the same directory matches the same files.
func TestSecretFileReferencesResolveRelativeVariablePaths(t *testing.T) {
	for _, tt := range []struct{ name, statement string }{
		{"relative", "set $realm corp; auth_basic_user_file auth/$realm/users;"},
		{"absolute", "set $realm corp; auth_basic_user_file {root}/auth/$realm/users;"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, write := secretReferenceFixture(t)
			write("nginx.conf", serverConfig(strings.ReplaceAll(tt.statement, "{root}", root)))
			secret := write("auth/corp/users", "admin:hash")
			public := write("conf.d/auth/corp/users", "public")

			references := SecretFileReferences()
			require.True(t, IsSecretFile(secret, nil, references))
			require.False(t, IsSecretFile(public, nil, references))
		})
	}
}

// Another name for a file a variable path can open is a secret too: a symlink
// to it, a path through a symlinked directory in the variable part, and a hard
// link.
func TestSecretFileReferencesFollowVariablePathsThroughOtherNames(t *testing.T) {
	t.Run("symlink to a matching file", func(t *testing.T) {
		root, write := variableSecretFixture(t, "auth_basic_user_file auth/$realm/users;")
		secret := write("auth/corp/users", "admin:hash")
		alias := filepath.Join(root, "html", "users.txt")
		require.NoError(t, os.MkdirAll(filepath.Dir(alias), 0o755))
		require.NoError(t, os.Symlink(secret, alias))

		require.True(t, IsSecretFile(alias, nil, SecretFileReferences()))
	})

	t.Run("directory symlinked from the variable part", func(t *testing.T) {
		root, write := variableSecretFixture(t, "auth_basic_user_file auth/$realm/users;")
		secret := write("vault/corp/users", "admin:hash")
		require.NoError(t, os.MkdirAll(filepath.Join(root, "auth"), 0o755))
		require.NoError(t, os.Symlink(filepath.Join(root, "vault"), filepath.Join(root, "auth", "tenants")))

		require.True(t, IsSecretFile(secret, nil, SecretFileReferences()),
			"nginx opens vault/corp/users as auth/tenants/corp/users")
	})

	t.Run("directory symlinked from outside the root", func(t *testing.T) {
		root, write := secretReferenceFixture(t)
		outside := t.TempDir()
		write("nginx.conf", serverConfig("auth_basic_user_file "+outside+"/$realm/users;"))
		secret := write("vault/corp/users", "admin:hash")
		require.NoError(t, os.Symlink(filepath.Join(root, "vault"), filepath.Join(outside, "tenants")))

		require.True(t, IsSecretFile(secret, nil, SecretFileReferences()))
	})

	t.Run("symlinked directory cycle", func(t *testing.T) {
		root, write := variableSecretFixture(t, "auth_basic_user_file auth/$realm/users;")
		secret := write("auth/corp/users", "admin:hash")
		require.NoError(t, os.Symlink(filepath.Join(root, "auth"), filepath.Join(root, "auth", "corp", "loop")))

		references := SecretFileReferences()
		require.True(t, IsSecretFile(secret, nil, references))
		require.False(t, references.anyFile, "a cycle must not exhaust the search")
	})

	// On a file system that ignores letter case or Unicode normalization,
	// nginx opens the file stored under another spelling.
	for _, tt := range []struct{ name, statement, stored, requested string }{
		{"letter case of the file", "auth_basic_user_file auth/$realm/users;", "auth/corp/Users", "auth/corp/users"},
		{"letter case of the variable part", "auth_basic_user_file auth/$realm/users;", "auth/CORP/users", "auth/corp/users"},
		{"decomposed characters", "auth_basic_user_file auth/$realm/us\u00e9rs;", "auth/corp/use\u0301rs", "auth/corp/us\u00e9rs"},
	} {
		t.Run("stored with other "+tt.name, func(t *testing.T) {
			root, write := variableSecretFixture(t, tt.statement)
			stored := write(tt.stored, "admin:hash")
			requested := filepath.Join(root, tt.requested)
			original, err := os.Stat(stored)
			require.NoError(t, err)
			if variant, err := os.Stat(requested); err != nil || !os.SameFile(original, variant) {
				t.Skip("file system keeps these spellings apart")
			}

			references := SecretFileReferences()
			require.True(t, IsSecretFile(stored, nil, references), "nginx opens %s for %s", tt.stored, tt.requested)
			require.True(t, IsSecretFile(requested, nil, references))
		})
	}

	t.Run("directory symlinked from above the root", func(t *testing.T) {
		parent := t.TempDir()
		root := filepath.Join(parent, "nginx")
		useSecretReferenceRoot(t, root)
		require.NoError(t, os.MkdirAll(filepath.Join(root, "htpasswd"), 0o755))
		secret := filepath.Join(root, "htpasswd", "corp")
		require.NoError(t, os.WriteFile(secret, []byte("admin:hash"), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(parent, "realms", "corp"), 0o755))
		require.NoError(t, os.Symlink(secret, filepath.Join(parent, "realms", "corp", "users")))
		require.NoError(t, os.WriteFile(filepath.Join(root, "nginx.conf"),
			[]byte(serverConfig("auth_basic_user_file "+parent+"/$realm/users;")), 0o600))

		references := SecretFileReferences()
		require.True(t, IsSecretFile(secret, nil, references))
		require.False(t, IsSecretFile(filepath.Join(root, "nginx.conf"), nil, references))
	})

	t.Run("hard link", func(t *testing.T) {
		root, write := variableSecretFixture(t, "auth_basic_user_file auth/$realm/users;")
		secret := write("auth/corp/users", "admin:hash")
		link := filepath.Join(root, "html", "notes.txt")
		require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
		if err := os.Link(secret, link); err != nil {
			t.Skipf("file system does not support hard links: %v", err)
		}
		copied := write("html/copy.txt", "admin:hash")

		references := SecretFileReferences()
		require.True(t, IsSecretFile(link, nil, references))
		require.False(t, IsSecretFile(copied, nil, references))
	})
}

// When the path can name any file, every file Nginx does not load as
// configuration is a secret, and the configuration itself stays readable.
func TestSecretFileReferencesFailClosedWhenAVariableCanNameAnyFile(t *testing.T) {
	for _, statement := range []string{
		"auth_basic_user_file $user_file;",
		`auth_basic_user_file "${user_file}";`,
		"auth_jwt_key_file $jwks;",
		"ssl_certificate_key $key;",
		"ssl_certificate_key store:$key;",
		"proxy_ssl_certificate_key $upstream_key;",
		"auth_basic_user_file $dir/$file;",
		"auth_basic_user_file /$file;",
		"auth_basic_user_file auth/$realm/../users;",
		// A variable may complete the store: or file: prefix, which is then
		// not part of the name of the file opened.
		"ssl_certificate_key $scheme_part:$path;",
		"ssl_certificate_key st$rest;",
		"ssl_certificate_key store:$a:$b;",
		"ssl_certificate_key store:fi$rest;",
		"ssl_certificate_key store:FILE://local$rest;",
		"auth_basic_user_file /$dir/users;",
	} {
		t.Run(statement, func(t *testing.T) {
			root, write := variableSecretFixture(t, statement)
			write("sites-enabled/app.conf", "server { listen 81; }\n")
			write("nginx.conf", "events {}\nhttp { include conf.d/*.conf; include sites-enabled/*; }\n")
			enabledTarget := write("sites-available/linked", "server { listen 82; }\n")
			require.NoError(t, os.Symlink(enabledTarget, filepath.Join(root, "sites-enabled", "linked")))

			secrets := []string{
				write("auth/users", "admin:hash"),
				write("anything.txt", "admin:hash"),
				write("sites-available/disabled", "server { listen 83; }\n"),
				filepath.Join(root, "missing"),
			}
			loaded := []string{
				filepath.Join(root, "nginx.conf"),
				filepath.Join(root, "conf.d", "site.conf"),
				filepath.Join(root, "sites-enabled", "app.conf"),
				filepath.Join(root, "sites-enabled", "linked"),
				enabledTarget,
			}

			references := SecretFileReferences()
			for _, path := range secrets {
				require.True(t, IsSecretFile(path, nil, references), "%s may be what the variable names", path)
			}
			for _, path := range loaded {
				require.False(t, IsSecretFile(path, nil, references), "%s is loaded as configuration", path)
			}
		})
	}
}

// A configuration that Nginx loads through an include the scan budget skipped
// is still configuration.
func TestSecretFileReferencesFailClosedKeepsIncludesPastTheBudgetReadable(t *testing.T) {
	root, write := secretReferenceFixture(t)
	main := write("nginx.conf", "events {}\nhttp { include conf.d/*.conf; auth_basic_user_file $user_file; }\n")
	large := write("conf.d/large.conf", strings.Repeat("#", 4096)+"\n")
	scan := secretReferenceScan{
		confRoot:   root,
		bases:      []string{root},
		references: &SecretReferences{files: map[string]os.FileInfo{}, patternFiles: map[string]os.FileInfo{}, loaded: map[string]os.FileInfo{}},
		scanned:    map[string]struct{}{},
		included:   map[string]struct{}{},
		resolved:   map[string]string{},
		patterns:   map[string]struct{}{},
		walks:      map[secretPatternWalk][]secretPathPattern{},
		budget:     1024,
		walkBudget: maxSecretPatternWalkEntries,
	}
	scan.followIncludes = true
	scan.file(main, 0, true)

	require.True(t, scan.references.anyFile)
	require.False(t, IsSecretFile(large, nil, scan.references))
	require.True(t, IsSecretFile(write("conf.d/notes.txt", "notes"), nil, scan.references))
}

// The search for files a variable path names is bounded. Past the bound any
// file may be one, so the reference fails closed.
func TestSecretFileReferencesFailClosedWhenTheSearchIsTooLarge(t *testing.T) {
	root, write := secretReferenceFixture(t)
	for _, name := range []string{"a", "b", "c"} {
		write(filepath.Join("auth", name, "readme.txt"), "public")
	}
	scan := secretReferenceScan{
		confRoot:   root,
		bases:      []string{root},
		references: &SecretReferences{files: map[string]os.FileInfo{}, patternFiles: map[string]os.FileInfo{}, loaded: map[string]os.FileInfo{}},
		resolved:   map[string]string{},
		patterns:   map[string]struct{}{},
		walks:      map[secretPatternWalk][]secretPathPattern{},
		walkBudget: 2,
	}
	scan.variableReference(root, "auth/$realm/users")
	scan.matchVariableReferences()
	require.True(t, scan.references.anyFile)
}

// Directives that do not evaluate variables open the name as written, '$'
// included, so they name exactly one file and never fail closed.
func TestSecretFileReferencesKeepLiteralDollarDirectivesExact(t *testing.T) {
	for _, directive := range []string{"ssl_session_ticket_key", "quic_host_key", "ssl_ech_file", "ssl_password_file", "ssl_key_log"} {
		t.Run(directive, func(t *testing.T) {
			_, write := variableSecretFixture(t, directive+" ssl/$name.bin;")
			secret := write("ssl/$name.bin", "secret material")
			public := []string{
				write("ssl/other.bin", "public"),
				write("ssl/$name.bin.bak", "public"),
				write("notes.txt", "public"),
			}

			references := SecretFileReferences()
			require.True(t, IsSecretFile(secret, nil, references))
			for _, path := range public {
				require.False(t, IsSecretFile(path, nil, references), path)
			}
			require.Empty(t, references.patterns)
			require.False(t, references.anyFile)
		})
	}

	t.Run("whole argument is a dollar name", func(t *testing.T) {
		_, write := variableSecretFixture(t, "ssl_session_ticket_key $ticket;")
		secret := write("$ticket", "secret material")
		public := write("notes.txt", "public")

		references := SecretFileReferences()
		require.True(t, IsSecretFile(secret, nil, references))
		require.False(t, IsSecretFile(public, nil, references))
	})
}

// A static reference names exactly one file, as before.
func TestSecretFileReferencesKeepStaticReferencesExact(t *testing.T) {
	_, write := variableSecretFixture(t, "auth_basic_user_file auth/users;")
	secret := write("auth/users", "admin:hash")
	public := []string{
		write("auth/users2", "public"),
		write("auth/corp/users", "public"),
		write("html/users", "public"),
	}

	references := SecretFileReferences()
	require.True(t, IsSecretFile(secret, nil, references))
	for _, path := range public {
		require.False(t, IsSecretFile(path, nil, references), path)
	}
	require.Empty(t, references.patterns)
	require.False(t, references.anyFile)
}

// Configuration history follows the same rule as file reads.
func TestSecretBackupRedactorCoversVariablePaths(t *testing.T) {
	root, write := variableSecretFixture(t, "auth_basic_user_file auth/$realm/users;")
	write("auth/corp/users", "admin:hash")
	redact := SecretBackupRedactor(SecretFileReferences())

	secret := &model.ConfigBackup{Name: "users", FilePath: filepath.Join(root, "auth", "corp", "users"), Content: "admin:hash"}
	require.Equal(t, settings.RedactedSensitiveValue, redact(secret).Content)

	site := &model.ConfigBackup{Name: "site.conf", FilePath: filepath.Join(root, "conf.d", "site.conf"), Content: "server {}\n"}
	require.Equal(t, "server {}\n", redact(site).Content)
}

// A variable may complete the store: or file: prefix of a certificate key and
// leave the rest of that prefix in the static text after it. That text is not
// part of the name of the file opened.
func TestSecretFileReferencesDropKeySourcePrefixesAfterAVariable(t *testing.T) {
	// Subtests are numbered: a test name ends up in the temporary root, and
	// a '$' there would add variables to the argument.
	for i, argument := range []string{
		"${p}:{root}/keys/site.bin",
		"${p}:file:{root}/keys/site.bin",
		"${p}:FILE://{root}/keys/site.bin",
		"${p}e:{root}/keys/site.bin",
		"${p}//localhost{root}/keys/site.bin",
		"store:${p}ile:{root}/keys/site.bin",
		"store:${p}localhost{root}/keys/site.bin",
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			root, write := variableSecretFixture(t, "")
			write("conf.d/site.conf", "server {\n\tssl_certificate_key "+strings.ReplaceAll(argument, "{root}", root)+";\n}\n")
			secret := write("keys/site.bin", "binary key")

			references := SecretFileReferences()
			require.True(t, IsSecretFile(secret, nil, references))
			require.False(t, IsSecretFile(filepath.Join(root, "conf.d", "site.conf"), nil, references))
		})
	}
}

// Nginx would refuse a configuration file as a password list or key, so a
// variable path never makes a file Nginx loads as configuration a secret,
// even where its pattern matches it.
func TestSecretFileReferencesKeepLoadedConfigurationReadableUnderPatterns(t *testing.T) {
	for i, tt := range []struct{ statement, secret string }{
		{"auth_basic_user_file conf.d/$realm;", "conf.d/users"},
		{"auth_basic_user_file {root}/$realm;", "users"},
		{"auth_basic_user_file $realm.conf;", "auth/users.conf"},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			root, write := variableSecretFixture(t, "")
			write("conf.d/site.conf", "server {\n\t"+strings.ReplaceAll(tt.statement, "{root}", root)+"\n}\n")
			secret := write(tt.secret, "admin:hash")

			references := SecretFileReferences()
			require.False(t, references.anyFile)
			require.True(t, IsSecretFile(secret, nil, references), "a file the pattern matches that nginx does not load")
			require.False(t, IsSecretFile(filepath.Join(root, "conf.d", "site.conf"), nil, references))
			require.False(t, IsSecretFile(filepath.Join(root, "nginx.conf"), nil, references))
		})
	}
}
