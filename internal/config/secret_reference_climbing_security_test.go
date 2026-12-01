package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A variable assigned a value with a ".." element climbs out of the
// directories written before it, so only the text after it bounds the files
// the path opens. Variables the configuration never assigns, and validated
// host names, keep the narrow pattern.
func TestSecretFileReferencesWidenVariablesThatClimb(t *testing.T) {
	for _, tt := range []struct {
		name    string
		http    string
		server  string
		secrets []string
		public  []string
	}{
		{
			name:    "set with a relative value",
			server:  "set $realm ../shared; auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users", "auth/corp/users", "html/users"},
			public:  []string{"shared/notes.txt"},
		},
		{
			name:    "map entry with a relative value",
			http:    "map $host $realm { default corp; legacy.example ../shared; }",
			server:  "auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users", "auth/corp/users"},
			public:  []string{"shared/notes.txt"},
		},
		{
			name:    "map default with a relative value",
			http:    "map $host $realm { default ../../outside; }",
			server:  "auth_basic_user_file /srv/auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "value assigned through another variable",
			server:  "set $parent ../shared; set $realm $parent; auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "variable name written in another case",
			server:  "set $REALM ../shared; auth_basic_user_file auth/${Realm}/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "two values that join into ..",
			server:  "set $a .; set $b .; auth_basic_user_file auth/$a$b/users;",
			secrets: []string{"users"},
		},
		{
			name:    "regex capture of a value that climbs",
			server:  `set $source ../shared; if ($source ~ ^(?<realm>.+)$) { } auth_basic_user_file auth/$realm/users;`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "numbered capture of a map source that climbs",
			http:    `map "../$host" $realm { ~^(.+)$ $1; }`,
			server:  "auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "value computed by a Lua block",
			server:  `set_by_lua_block $realm { return "../shared" } auth_basic_user_file auth/$realm/users;`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "variable a module defines",
			http:    "keyval_zone zone=realms:1m; keyval $host $realm zone=realms;",
			server:  "auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "value computed by code",
			server:  "js_set $realm main.realm; auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "value that code may assign",
			server:  `set $realm corp; access_by_lua_block { ngx.var.realm = "../shared" } auth_basic_user_file auth/$realm/users;`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "certificate key after a climbing variable",
			server:  "set $tenant ../vault; ssl_certificate_key ssl/$tenant/site.der;",
			secrets: []string{"vault/site.der"},
			public:  []string{"vault/site.crt"},
		},
		{
			name:    "a later variable that does not climb",
			server:  "set $realm ../shared; auth_basic_user_file auth/$realm/$host.users;",
			secrets: []string{"shared/example.com.users"},
			public:  []string{"shared/users"},
		},
		{
			name:    "module variable with a default set elsewhere",
			http:    "keyval_zone zone=realms:1m; keyval $host $realm zone=realms;",
			server:  `if ($realm = "") { set $realm corp; } auth_basic_user_file auth/$realm/users;`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "variable a geoip2 block assigns",
			http:    "geoip2 /usr/share/GeoIP/realms.mmdb { $realm default=corp source=$remote_addr realm name; }",
			server:  "set $realm corp; auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "server name capture that code may assign",
			server:  `server_name ~^(?<realm>.+)\.example\.com$; access_by_lua_block { ngx.var.realm = "../shared" } auth_basic_user_file auth/$realm/users;`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "value that mruby code may assign",
			server:  "set $realm corp; access_by_mruby /etc/nginx/realm.rb; auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "value read from an upstream response",
			server:  "auth_request /realm; auth_request_set $realm $upstream_http_x_realm; auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "map entry with a relative value read from an include",
			http:    "map $host $realm { default corp; include climbing.map; }",
			server:  "auth_basic_user_file auth/$realm/users;",
			secrets: []string{"shared/users"},
		},
		{
			name:    "URI capture after a rewrite that climbs",
			server:  `rewrite ^/legacy/(.*)$ /../$1 last; location ~ ^/(.+)/ { auth_basic_user_file auth/$1/users; }`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "value with a backslash separator",
			server:  `set $realm ..\shared; auth_basic_user_file auth/$realm/users;`,
			secrets: []string{"shared/users"},
		},
		{
			name:    "map entries read from an include keep the narrow pattern",
			http:    "map $host $realm { default corp; include realms.map; }",
			server:  "auth_basic_user_file htpasswd/$realm;",
			secrets: []string{"htpasswd/corp"},
			public:  []string{"shared/users", "sites-available/disabled.conf"},
		},
		{
			name:    "URI capture next to a regex on the file name keeps the narrow pattern",
			server:  `if ($request_filename ~* \.php$) { } rewrite ^/old/(.*)$ /new/$1 permanent; location ~ ^/(\w+)/ { auth_basic_user_file htpasswd/$1; }`,
			secrets: []string{"htpasswd/corp"},
			public:  []string{"shared/users", "sites-available/disabled.conf"},
		},
		{
			name:    "server name capture keeps the narrow pattern",
			server:  `server_name ~^(?<sub>.+)\.example\.com$; auth_basic_user_file htpasswd/$sub;`,
			secrets: []string{"htpasswd/corp"},
			public:  []string{"shared/users", "sites-available/disabled.conf"},
		},
		{
			name:    "URI capture keeps the narrow pattern",
			server:  `location ~ ^/(\w+)/ { auth_basic_user_file htpasswd/$1; }`,
			secrets: []string{"htpasswd/corp"},
			public:  []string{"shared/users", "sites-available/disabled.conf"},
		},
		{
			name:    "map keys that look like scripting directives",
			http:    `map $uri $is_lua { ~*\.lua$ 1; js_x 2; perl_y 3; }`,
			server:  "set $realm corp; auth_basic_user_file htpasswd/$realm;",
			secrets: []string{"htpasswd/corp"},
			public:  []string{"shared/users", "sites-available/disabled.conf"},
		},
		{
			name:    "Lua settings that run no code",
			http:    "lua_shared_dict cache 1m; lua_package_path '/usr/lib/lua/?.lua';",
			server:  "set $realm corp; auth_basic_user_file htpasswd/$realm;",
			secrets: []string{"htpasswd/corp"},
			public:  []string{"shared/users", "sites-available/disabled.conf"},
		},
		{
			name:    "host names keep the narrow pattern",
			server:  "auth_basic_user_file auth/$host/users;",
			secrets: []string{"auth/example.com/users"},
			public:  []string{"shared/users", "html/users"},
		},
		{
			name:   "host name written in another case",
			server: "auth_basic_user_file auth/$HOST/users;",
			public: []string{"shared/users"},
		},
		{
			name:   "request data keeps the narrow pattern",
			server: "auth_basic_user_file auth/$arg_realm/users;",
			public: []string{"shared/users"},
		},
		{
			name:    "values without .. keep the narrow pattern",
			http:    "map $host $realm { default corp; b.example sales/east; c.example .hidden; }",
			server:  "set $tenant $arg_tenant; auth_basic_user_file auth/$realm/$tenant/users;",
			secrets: []string{"auth/corp/users", "auth/sales/east/x/users"},
			public:  []string{"shared/users"},
		},
		{
			name:   "server name keeps the narrow pattern",
			server: "server_name example.com .example.org; auth_basic_user_file auth/$server_name/users;",
			public: []string{"shared/users"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, write := secretReferenceFixture(t)
			write("nginx.conf", "events {}\nhttp {\n\t"+tt.http+"\n\tserver {\n\t\t"+tt.server+"\n\t}\n}\n")
			write("realms.map", "default corp;\nb.example sales;\n")
			write("climbing.map", "legacy.example ../shared;\n")
			var secrets, public []string
			for _, name := range tt.secrets {
				secrets = append(secrets, write(name, "admin:hash"))
			}
			for _, name := range tt.public {
				public = append(public, write(name, "public"))
			}
			public = append(public, filepath.Join(root, "nginx.conf"))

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

// A value assigned in any scanned file counts, including one Nginx does not
// load, such as a disabled site, and one read after the file that uses it.
func TestSecretFileReferencesWidenWithValuesFromEveryScannedFile(t *testing.T) {
	root, write := secretReferenceFixture(t)
	write("nginx.conf", "events {}\nhttp { include conf.d/*.conf; }\n")
	write("conf.d/a-site.conf", "server { auth_basic_user_file auth/$realm/users; }\n")
	write("conf.d/z-realms.conf", "map $host $realm { default corp; }\n")
	write("sites-available/disabled", "server { set $realm ../shared; }\n")
	secret := write("shared/users", "admin:hash")
	public := write("shared/notes.txt", "public")

	references := SecretFileReferences()
	require.True(t, IsSecretFile(secret, nil, references))
	require.False(t, IsSecretFile(public, nil, references))
	require.False(t, IsSecretFile(filepath.Join(root, "conf.d", "z-realms.conf"), nil, references))
}

func TestWidenClimbingVariables(t *testing.T) {
	climbs := func(name string) bool { return name == "up" || name == "" }
	for _, tt := range []struct {
		value, widened string
		ok             bool
	}{
		{value: "auth/$up/users", widened: "${}/users", ok: true},
		{value: "auth/${up}/$host/users", widened: "${}/$host/users", ok: true},
		{value: "auth/$up/$up.key", widened: "${}.key", ok: true},
		{value: "auth/$host/users"},
		{value: "$up/users"},
		{value: "${}.der"},
	} {
		t.Run(tt.value, func(t *testing.T) {
			widened, ok := widenClimbingVariables(tt.value, climbs)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.widened, widened)
		})
	}
}

func TestVariableClimbingReadsAssignedValues(t *testing.T) {
	definitions := map[string][]variableDefinition{}
	define := func(name, value string, kind definitionKind) {
		definitions[name] = append(definitions[name], variableDefinition{name: name, value: value, kind: kind})
	}
	define("plain", "corp", definitionValue)
	define("nested", "a/b/c", definitionValue)
	define("dotted", ".htpasswd", definitionValue)
	define("parent", "../x", definitionValue)
	define("inner", "a/../b", definitionValue)
	define("dot", ".", definitionValue)
	define("trailing", "a/.", definitionValue)
	define("computed", "", definitionComputed)
	define("mixed", "corp", definitionValue)
	define("mixed", "x/..", definitionValue)
	define("fromrequest", "$arg_x", definitionValue)
	define("fromparent", "pre-$parent", definitionValue)
	define("self", "$self/a", definitionValue)
	define("sub", "", definitionHostnameCapture)
	define("captured", "", definitionCapture)

	climbing := variableClimbing{definitions: definitions, memo: map[string]bool{}}
	for name, climbs := range map[string]bool{
		"plain": false, "nested": false, "dotted": false, "fromrequest": false,
		"host": false, "ssl_server_name": false, "arg_x": false, "uri": false,
		"http_x_realm": false, "sub": false, "captured": false, "1": false,
		"parent": true, "inner": true, "dot": true, "trailing": true, "computed": true,
		"mixed": true, "fromparent": true, "self": true, "": true, "document_root": false,
		"module_variable": true, "upstream_http_x_realm": true,
	} {
		require.Equal(t, climbs, climbing.climbs(name), name)
	}

	// A regex matched against a value that climbs captures one.
	subjects := variableClimbing{definitions: definitions, regexSubjects: []string{"$uri", "$parent"}, memo: map[string]bool{}}
	require.True(t, subjects.climbs("1"))
	require.True(t, subjects.climbs("captured"))
	require.False(t, subjects.climbs("sub"))

	// A rewrite that writes ".." into the URI makes the URI and its captures
	// climb; one that only copies captures does not.
	copying := variableClimbing{definitions: definitions, rewrites: []string{"/new/$1", "/$sub/index.php?$args"}, memo: map[string]bool{}}
	require.False(t, copying.climbs("uri"))
	require.False(t, copying.climbs("1"))
	climbingRewrite := variableClimbing{definitions: definitions, rewrites: []string{"/../shared/$1"}, memo: map[string]bool{}}
	require.True(t, climbingRewrite.climbs("uri"))
	require.True(t, climbingRewrite.climbs("1"))

	// Code may assign any declared variable, captures included, but not one
	// read from a directive.
	define("server_name", "example.com", definitionValue)
	scripted := variableClimbing{definitions: definitions, scripting: true, memo: map[string]bool{}}
	require.True(t, scripted.climbs("plain"))
	require.True(t, scripted.climbs("sub"))
	require.False(t, scripted.climbs("arg_x"))
	require.False(t, scripted.climbs("server_name"))
}
