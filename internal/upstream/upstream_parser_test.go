package upstream

import (
	"slices"
	"testing"
)

func TestParseProxyTargetsFromRawContent(t *testing.T) {
	config := `map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}
upstream api-1 {
    server 127.0.0.1:9000;
    server 127.0.0.1:443;
}
upstream api-2 {
    server 127.0.0.1:9003;
    server 127.0.0.1:9005;
}
server {
    listen 80;
    listen [::]:80;
    server_name test.jackyu.cn;
    location / {
        # First attempt to serve request as file, then
        # as directory, then fall back to displaying a 404.
        index index.html;
        try_files $uri $uri/ /index.html;
    }
    location /admin {
        index admin.html;
        try_files $uri $uri/ /admin.html;
    }
    location /user {
        index user.html;
        try_files $uri $uri/ /user.html;
    }
    location /api/ {
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_pass http://api-1/;
        proxy_redirect off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        client_max_body_size 1000m;
    }
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name test.jackyu.cn;
    ssl_certificate /etc/nginx/ssl/test.jackyu.cn_P256/fullchain.cer;
    ssl_certificate_key /etc/nginx/ssl/test.jackyu.cn_P256/private.key;
    root /var/www/ibeta/html;
    index index.html;
    http2 on;
    access_log /var/log/nginx/test.jackyu.cn.log main;
    location / {
        # First attempt to serve request as file, then
        # as directory, then fall back to displaying a 404.
        index index.html;
        try_files $uri $uri/ /index.html;
    }
    location /admin {
        index admin.html;
        try_files $uri $uri/ /admin.html;
    }
    location /user {
        index user.html;
        try_files $uri $uri/ /user.html;
    }
    location /api/ {
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_pass http://api-1/;
        proxy_redirect off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        client_max_body_size 100m;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expected targets: 4 upstream servers (2 from api-1, 2 from api-2)
	// proxy_pass http://api-1/ should be ignored since it references an upstream
	expectedTargets := []ProxyTarget{
		{Host: "127.0.0.1", Port: "9000", Type: "upstream"},
		{Host: "127.0.0.1", Port: "443", Type: "upstream"},
		{Host: "127.0.0.1", Port: "9003", Type: "upstream"},
		{Host: "127.0.0.1", Port: "9005", Type: "upstream"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := target.Host + ":" + target.Port + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := expected.Host + ":" + expected.Port + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

// nginx compares upstream names without regard to case, so "proxy_pass http://Backend"
// uses the upstream declared as "backend".
func TestIsUpstreamReferenceIgnoresCase(t *testing.T) {
	upstreamNames := map[string]bool{"backend": true, "myUpStr": true}

	tests := []struct {
		proxyPass string
		expected  bool
	}{
		{"http://BACKEND", true},
		{"https://Backend/path", true},
		{"https://MYUPSTR$request_uri", true},
		{"backend", true},
		{"BACKEND", true},
		{"http://Other", false},
	}

	for _, test := range tests {
		if got := isUpstreamReference(test.proxyPass, upstreamNames); got != test.expected {
			t.Errorf("isUpstreamReference(%q) = %v, expected %v", test.proxyPass, got, test.expected)
		}
	}
}

func TestParseProxyTargetsUpstreamNameCase(t *testing.T) {
	config := `upstream backend {
    server 10.0.0.1:8080;
}
server {
    location / {
        proxy_pass https://BACKEND;
    }
}`

	result := ParseProxyTargetsAndUpstreamsFromRawContent(config)

	// BACKEND is the upstream, not a host of its own to probe on port 443.
	if len(result.ProxyTargets) != 1 {
		t.Fatalf("expected only the upstream server as a target, got %+v", result.ProxyTargets)
	}
	target := result.ProxyTargets[0]
	if target.Host != "10.0.0.1" || target.Port != "8080" || target.Type != "upstream" {
		t.Errorf("unexpected target %+v", target)
	}
	// The https pass directive still tells how to probe the upstream's servers.
	if target.Scheme != "https" {
		t.Errorf("expected the upstream server to take the https scheme, got %q", target.Scheme)
	}
	if servers := result.Upstreams["backend"]; len(servers) != 1 || servers[0].Scheme != "https" {
		t.Errorf("expected the backend upstream to keep its https server, got %+v", result.Upstreams)
	}
}

func TestParseProxyTargetsStreamUpstreamNameCase(t *testing.T) {
	config := `stream {
    upstream dns {
        server 10.0.0.2:53;
    }
    server {
        listen 53;
        proxy_pass DNS;
    }
}`

	result := ParseProxyTargetsAndUpstreamsFromRawContent(config)

	if len(result.ProxyTargets) != 1 || result.ProxyTargets[0].Host != "10.0.0.2" {
		t.Errorf("expected only the upstream server as a target, got %+v", result.ProxyTargets)
	}
}

func TestIsUpstreamReference(t *testing.T) {
	upstreamNames := map[string]bool{
		"api-1":   true,
		"api-2":   true,
		"backend": true,
		"myUpStr": true,
	}

	tests := []struct {
		proxyPass string
		expected  bool
	}{
		{"http://api-1/", true},
		{"http://api-1", true},
		{"https://api-2/path", true},
		{"http://backend", true},
		{"http://127.0.0.1:8080", false},
		{"https://example.com", false},
		{"http://unknown-upstream", false},
		// Test cases for nginx variables
		{"https://myUpStr$request_uri", true},
		{"http://api-1$request_uri", true},
		{"https://backend$server_name", true},
		{"http://unknown-upstream$request_uri", false},
		{"https://example.com$request_uri", false},
		// Test cases for URLs with variables and paths
		{"https://myUpStr/api$request_uri", true},
		{"http://api-1:8080$request_uri", true},
	}

	for _, test := range tests {
		result := isUpstreamReference(test.proxyPass, upstreamNames)
		if result != test.expected {
			t.Errorf("isUpstreamReference(%q) = %v, expected %v", test.proxyPass, result, test.expected)
		}
	}
}

func TestParseProxyTargetsWithDirectProxyPass(t *testing.T) {
	config := `upstream api-1 {
    server 127.0.0.1:9000;
    server 127.0.0.1:443;
}
server {
    listen 80;
    server_name test.jackyu.cn;
    location /api/ {
        proxy_pass http://api-1/;
    }
    location /external/ {
        proxy_pass http://external.example.com:8080/;
    }
    location /another/ {
        proxy_pass https://another.example.com/;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expected targets:
	// - 2 upstream servers from api-1
	// - 2 direct proxy_pass targets (external.example.com:8080, another.example.com:443)
	// - proxy_pass http://api-1/ should be ignored since it references an upstream
	expectedTargets := []ProxyTarget{
		{Host: "127.0.0.1", Port: "9000", Type: "upstream"},
		{Host: "127.0.0.1", Port: "443", Type: "upstream"},
		{Host: "external.example.com", Port: "8080", Type: "proxy_pass"},
		{Host: "another.example.com", Port: "443", Type: "proxy_pass"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := formatSocketAddress(target.Host, target.Port) + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := formatSocketAddress(expected.Host, expected.Port) + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestParseProxyTargetsFromStreamConfig(t *testing.T) {
	config := `upstream backend {
    server 127.0.0.1:9000;
    server 127.0.0.1:9001;
}

server {
    listen 12345;
    proxy_pass backend;
}

server {
    listen 12346;
    proxy_pass 192.168.1.100:8080;
}

server {
    listen 12347;
    proxy_pass example.com:3306;
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expected targets:
	// - 2 upstream servers from backend
	// - 2 direct proxy_pass targets (192.168.1.100:8080, example.com:3306)
	// - proxy_pass backend should be ignored since it references an upstream
	expectedTargets := []ProxyTarget{
		{Host: "127.0.0.1", Port: "9000", Type: "upstream"},
		{Host: "127.0.0.1", Port: "9001", Type: "upstream"},
		{Host: "192.168.1.100", Port: "8080", Type: "proxy_pass"},
		{Host: "example.com", Port: "3306", Type: "proxy_pass"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := formatSocketAddress(target.Host, target.Port) + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := formatSocketAddress(expected.Host, expected.Port) + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestParseProxyTargetsFromMixedConfig(t *testing.T) {
	config := `upstream web_backend {
    server web1.example.com:80;
    server web2.example.com:80;
}

upstream stream_backend {
    server stream1.example.com:12345;
    server stream2.example.com:12345;
}

# HTTP server block
server {
    listen 80;
    server_name example.com;
    location / {
        proxy_pass http://web_backend/;
    }
    location /api {
        proxy_pass http://api.example.com:8080/;
    }
}

# Stream server blocks
server {
    listen 12345;
    proxy_pass stream_backend;
}

server {
    listen 3306;
    proxy_pass mysql.example.com:3306;
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expected targets:
	// - 2 upstream servers from web_backend
	// - 2 upstream servers from stream_backend
	// - 1 direct HTTP proxy_pass (api.example.com:8080)
	// - 1 direct stream proxy_pass (mysql.example.com:3306)
	// - proxy_pass http://web_backend/ and proxy_pass stream_backend should be ignored
	expectedTargets := []ProxyTarget{
		{Host: "web1.example.com", Port: "80", Type: "upstream"},
		{Host: "web2.example.com", Port: "80", Type: "upstream"},
		{Host: "stream1.example.com", Port: "12345", Type: "upstream"},
		{Host: "stream2.example.com", Port: "12345", Type: "upstream"},
		{Host: "api.example.com", Port: "8080", Type: "proxy_pass"},
		{Host: "mysql.example.com", Port: "3306", Type: "proxy_pass"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := formatSocketAddress(target.Host, target.Port) + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := formatSocketAddress(expected.Host, expected.Port) + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestParseProxyTargetsFromUserConfig(t *testing.T) {
	config := `upstream my-tcp {
    server 127.0.0.1:9000;
}
server {
    listen 1234-1236;
    resolver 8.8.8.8 valid=1s;
    proxy_pass example.com:$server_port;
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Print actual results for debugging
	t.Logf("Found %d targets:", len(targets))
	for i, target := range targets {
		t.Logf("Target %d: Host=%s, Port=%s, Type=%s", i+1, target.Host, target.Port, target.Type)
	}

	// Expected targets:
	// - 1 upstream server from my-tcp
	// - proxy_pass example.com:$server_port should be filtered out due to Nginx variable
	expectedTargets := []ProxyTarget{
		{Host: "127.0.0.1", Port: "9000", Type: "upstream"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := target.Host + ":" + target.Port + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := expected.Host + ":" + expected.Port + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestParseProxyTargetsWithNginxVariables(t *testing.T) {
	config := `map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}
upstream myUpStr {
    keepalive 32;
    keepalive_timeout 600s;
    server 192.168.1.100:8080;
}
server {
    listen 80;
    listen [::]:80;
    server_name my.domain.tld;
    return 307 https://$server_name$request_uri;
}
server {
    listen 443 ssl http2;
    listen [::]:443 ssl http2;
    server_name my.domain.tld;
    ssl_certificate /path/to/cert;
    ssl_certificate_key /path/to/key;
    location / {
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        client_max_body_size 1000m;
        proxy_redirect off;
        add_header X-Served-By $host;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Scheme $scheme;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-Host $host:$server_port;
        proxy_set_header X-Forwarded-Server $host;
        proxy_pass https://myUpStr$request_uri;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expected targets:
	// - 1 upstream server from myUpStr
	// - proxy_pass https://myUpStr$request_uri should be ignored since it references an upstream
	expectedTargets := []ProxyTarget{
		{Host: "192.168.1.100", Port: "8080", Type: "upstream"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := target.Host + ":" + target.Port + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := expected.Host + ":" + expected.Port + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestParseProxyTargetsWithComplexNginxVariables(t *testing.T) {
	config := `upstream backend_api {
    server api1.example.com:8080;
    server api2.example.com:8080;
}

upstream backend_ws {
    server ws1.example.com:9000;
    server ws2.example.com:9000;
}

server {
    listen 80;
    server_name example.com;

    location /api/ {
        proxy_pass http://backend_api$request_uri;
    }

    location /ws/ {
        proxy_pass http://backend_ws/websocket$request_uri;
    }

    location /external/ {
        proxy_pass https://external.example.com:8443$request_uri;
    }

    location /static/ {
        proxy_pass http://static.example.com$uri;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expected targets:
	// - 2 upstream servers from backend_api
	// - 2 upstream servers from backend_ws
	// - proxy_pass with upstream references should be ignored
	// - proxy_pass with variables should be filtered out
	expectedTargets := []ProxyTarget{
		{Host: "api1.example.com", Port: "8080", Type: "upstream"},
		{Host: "api2.example.com", Port: "8080", Type: "upstream"},
		{Host: "ws1.example.com", Port: "9000", Type: "upstream"},
		{Host: "ws2.example.com", Port: "9000", Type: "upstream"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := target.Host + ":" + target.Port + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := expected.Host + ":" + expected.Port + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestFilterNginxVariables(t *testing.T) {
	config := `upstream backend {
    server 192.168.1.100:8080;
    server api.example.com:$custom_port;  # Should be filtered out
    server $backend_host:9000;            # Should be filtered out
}

server {
    listen 80;
    location /api {
        proxy_pass http://api.example.com:$server_port/;  # Should be filtered out
    }
    location /static {
        proxy_pass http://static.example.com:8080/;       # Should be kept
    }
}

server {
    listen 3306;
    proxy_pass mysql.$domain:3306;        # Should be filtered out
}

server {
    listen 5432;
    proxy_pass postgres.example.com:5432; # Should be kept
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Print actual results for debugging
	t.Logf("Found %d targets:", len(targets))
	for i, target := range targets {
		t.Logf("Target %d: Host=%s, Port=%s, Type=%s", i+1, target.Host, target.Port, target.Type)
	}

	// Expected targets: only those without Nginx variables
	expectedTargets := []ProxyTarget{
		{Host: "192.168.1.100", Port: "8080", Type: "upstream"},
		{Host: "static.example.com", Port: "8080", Type: "proxy_pass"},
		{Host: "postgres.example.com", Port: "5432", Type: "proxy_pass"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		return
	}

	// Create a map for easier comparison
	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := target.Host + ":" + target.Port + ":" + target.Type
		targetMap[key] = target
	}

	for _, expected := range expectedTargets {
		key := expected.Host + ":" + expected.Port + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}

	// Verify that targets with variables are filtered out
	variableTargets := []string{
		"api.example.com:$custom_port:upstream",
		"$backend_host:9000:upstream",
		"api.example.com:$server_port:proxy_pass",
		"mysql.$domain:3306:proxy_pass",
	}

	for _, varTarget := range variableTargets {
		if _, found := targetMap[varTarget]; found {
			t.Errorf("Variable target should have been filtered out but was found: %s", varTarget)
		}
	}
}

func TestParseGrpcPassDirectives(t *testing.T) {
	config := `
upstream grpc-backend {
    server 127.0.0.1:9090;
    server 127.0.0.1:9091;
}

server {
    listen 80 http2;
    server_name grpc.example.com;

    location /api.v1.Service/ {
        grpc_pass grpc://127.0.0.1:9090;
    }

    location /api.v2.Service/ {
        grpc_pass grpcs://secure-grpc.example.com:443;
    }

    location /upstream-service/ {
        grpc_pass grpc://grpc-backend;
    }

    location /direct-service/ {
        grpc_pass 192.168.1.100:9090;
    }
}
`

	targets := ParseProxyTargetsFromRawContent(config)

	// Verify we found the expected targets
	expected := []struct {
		host string
		port string
		typ  string
	}{
		{"127.0.0.1", "9090", "upstream"},
		{"127.0.0.1", "9091", "upstream"},
		{"127.0.0.1", "9090", "grpc_pass"},
		{"secure-grpc.example.com", "443", "grpc_pass"},
		{"192.168.1.100", "9090", "grpc_pass"},
	}

	if len(targets) < len(expected) {
		t.Errorf("Expected at least %d targets, got %d", len(expected), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: Host=%s, Port=%s, Type=%s", i+1, target.Host, target.Port, target.Type)
		}
		return
	}

	// Count targets by type
	grpcPassCount := 0
	upstreamCount := 0
	for _, target := range targets {
		switch target.Type {
		case "grpc_pass":
			grpcPassCount++
		case "upstream":
			upstreamCount++
		}
	}

	if grpcPassCount != 3 {
		t.Errorf("Expected 3 grpc_pass targets, got %d", grpcPassCount)
	}
	if upstreamCount != 2 {
		t.Errorf("Expected 2 upstream targets, got %d", upstreamCount)
	}

	// Verify specific targets exist
	found := make(map[string]bool)
	for _, target := range targets {
		key := formatSocketAddress(target.Host, target.Port) + ":" + target.Type
		found[key] = true
	}

	expectedKeys := []string{
		"127.0.0.1:9090:upstream",
		"127.0.0.1:9091:upstream",
		"127.0.0.1:9090:grpc_pass",
		"secure-grpc.example.com:443:grpc_pass",
		"192.168.1.100:9090:grpc_pass",
	}

	for _, key := range expectedKeys {
		if !found[key] {
			t.Errorf("Expected to find target: %s", key)
		}
	}
}

func TestGrpcPassPortDefaults(t *testing.T) {
	tests := []struct {
		name         string
		grpcPassURL  string
		expectedHost string
		expectedPort string
		expectedType string
	}{
		{
			name:         "grpc:// without port should default to 80",
			grpcPassURL:  "grpc://api.example.com",
			expectedHost: "api.example.com",
			expectedPort: "80",
			expectedType: "grpc_pass",
		},
		{
			name:         "grpcs:// without port should default to 443",
			grpcPassURL:  "grpcs://secure-api.example.com",
			expectedHost: "secure-api.example.com",
			expectedPort: "443",
			expectedType: "grpc_pass",
		},
		{
			name:         "grpc:// with explicit port",
			grpcPassURL:  "grpc://api.example.com:9090",
			expectedHost: "api.example.com",
			expectedPort: "9090",
			expectedType: "grpc_pass",
		},
		{
			name:         "grpcs:// with explicit port",
			grpcPassURL:  "grpcs://secure-api.example.com:9443",
			expectedHost: "secure-api.example.com",
			expectedPort: "9443",
			expectedType: "grpc_pass",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := parseProxyPassURL(tt.grpcPassURL, "grpc_pass")

			if target.Host != tt.expectedHost {
				t.Errorf("Expected host %s, got %s", tt.expectedHost, target.Host)
			}
			if target.Port != tt.expectedPort {
				t.Errorf("Expected port %s, got %s", tt.expectedPort, target.Port)
			}
			if target.Type != tt.expectedType {
				t.Errorf("Expected type %s, got %s", tt.expectedType, target.Type)
			}
		})
	}
}

func TestProxyPassInlineUnixSocket(t *testing.T) {
	tests := []struct {
		name         string
		passURL      string
		expectedHost string
		expectedPort string
		expectedType string
	}{
		{
			name:         "path closed by a colon",
			passURL:      "http://unix:/run/app.sock:",
			expectedHost: "unix",
			expectedPort: "/run/app.sock",
			expectedType: "proxy_pass",
		},
		{
			name:         "URI after the path",
			passURL:      "http://unix:/run/app.sock:/api/",
			expectedHost: "unix",
			expectedPort: "/run/app.sock",
			expectedType: "proxy_pass",
		},
		{
			name:         "no closing colon",
			passURL:      "http://unix:/run/app.sock",
			expectedHost: "unix",
			expectedPort: "/run/app.sock",
			expectedType: "proxy_pass",
		},
		{
			name:         "https",
			passURL:      "https://unix:/run/app.sock:",
			expectedHost: "unix",
			expectedPort: "/run/app.sock",
			expectedType: "proxy_pass",
		},
		{
			name:         "space in the path",
			passURL:      "http://unix:/run/my app.sock:",
			expectedHost: "unix",
			expectedPort: "/run/my app.sock",
			expectedType: "proxy_pass",
		},
		{
			name:         "no path is skipped",
			passURL:      "http://unix:",
			expectedHost: "",
			expectedPort: "",
			expectedType: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := parseProxyPassURL(tt.passURL, "proxy_pass")

			if target.Host != tt.expectedHost {
				t.Errorf("Expected host %s, got %s", tt.expectedHost, target.Host)
			}
			if target.Port != tt.expectedPort {
				t.Errorf("Expected port %s, got %s", tt.expectedPort, target.Port)
			}
			if target.Type != tt.expectedType {
				t.Errorf("Expected type %s, got %s", tt.expectedType, target.Type)
			}
		})
	}
}

func TestParseProxyTargetsWithDirectivesOnOneLine(t *testing.T) {
	config := `upstream app { server 10.0.0.1:8080; server 10.0.0.2:8080 backup; }
server {
    listen 80;
    location /app/ { proxy_pass http://app; }
    location /api/ { proxy_pass http://10.0.0.3:3000; }
    location /ws/ {
        proxy_set_header Host $host; proxy_pass http://10.0.0.4:4000;
    }
    location /grpc/ { grpc_pass grpc://10.0.0.5:5000; }
    location /set/ { set $backend http://10.0.0.6:6000; proxy_pass $backend; }
    # location /old/ { proxy_pass http://10.0.0.7:7000; }
    location /hash/ { proxy_pass http://10.0.0.8:8000/a#b; } # proxy_pass http://10.0.0.9:9000;
    location /quoted/ { add_header X-Note "a # b; proxy_pass http://10.0.0.10:10000;"; }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	expected := map[string]bool{
		"10.0.0.1:8080:upstream":   true,
		"10.0.0.2:8080:upstream":   true,
		"10.0.0.3:3000:proxy_pass": true,
		"10.0.0.4:4000:proxy_pass": true,
		"10.0.0.5:5000:grpc_pass":  true,
		"10.0.0.6:6000:proxy_pass": true,
		"10.0.0.8:8000:proxy_pass": true,
	}

	got := make(map[string]bool)
	for _, target := range targets {
		got[formatSocketAddress(target.Host, target.Port)+":"+target.Type] = true
	}
	for key := range expected {
		if !got[key] {
			t.Errorf("Expected target not found: %s", key)
		}
	}
	for key := range got {
		if !expected[key] {
			t.Errorf("Unexpected target: %s", key)
		}
	}
}

func TestSplitDirectives(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "block on one line",
			content: "location / { proxy_pass http://a; }",
			want:    "location / {\nproxy_pass http://a;\n}\n",
		},
		{
			name:    "comment at token start",
			content: "a b; # c; d;\ne f;",
			want:    "a b;\ne f;\n",
		},
		{
			name:    "hash inside a token",
			content: "a b#c;",
			want:    "a b#c;\n",
		},
		{
			name:    "quoted text",
			content: `a "b; #c {}";`,
			want:    "a \"b; #c {}\";\n",
		},
		{
			name:    "variable in braces",
			content: "a http://${host}:80;",
			want:    "a http://${host}:80;\n",
		},
		{
			name:    "lua block omits body",
			content: `content_by_lua_block { ngx.say("proxy_pass http://evil:8080;") } proxy_pass http://good:8080;`,
			want:    "content_by_lua_block {\n}\nproxy_pass http://good:8080;\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := splitDirectives(tt.content); got != tt.want {
				t.Errorf("splitDirectives(%q) = %q, want %q", tt.content, got, tt.want)
			}
		})
	}
}

// New tests covering `set $var ...;` with proxy_pass/grpc_pass
func TestSetVariableProxyPass_HTTP(t *testing.T) {
	config := `
server {
    listen 80;
    set $target http://example.com;
    location / {
        proxy_pass $target;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	expected := ProxyTarget{Host: "example.com", Port: "80", Type: "proxy_pass", Scheme: "http"}
	if len(targets) != 1 {
		t.Fatalf("Expected 1 target, got %d", len(targets))
	}
	got := targets[0]
	if got.Host != expected.Host || got.Port != expected.Port || got.Type != expected.Type || got.Scheme != expected.Scheme {
		t.Errorf("Unexpected target: got=%+v expected=%+v", got, expected)
	}
}

func TestSetVariableProxyPass_HTTPS(t *testing.T) {
	config := `
server {
    listen 80;
    set $target https://example.com;
    location / {
        proxy_pass $target;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	expected := ProxyTarget{Host: "example.com", Port: "443", Type: "proxy_pass", Scheme: "https"}
	if len(targets) != 1 {
		t.Fatalf("Expected 1 target, got %d", len(targets))
	}
	got := targets[0]
	if got.Host != expected.Host || got.Port != expected.Port || got.Type != expected.Type || got.Scheme != expected.Scheme {
		t.Errorf("Unexpected target: got=%+v expected=%+v", got, expected)
	}
}

func TestSetVariableProxyPass_QuotedValue(t *testing.T) {
	config := `
server {
    listen 80;
    set $target "http://example.com:9090";
    location / {
        proxy_pass $target;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	expected := ProxyTarget{Host: "example.com", Port: "9090", Type: "proxy_pass", Scheme: "http"}
	if len(targets) != 1 {
		t.Fatalf("Expected 1 target, got %d", len(targets))
	}
	got := targets[0]
	if got.Host != expected.Host || got.Port != expected.Port || got.Type != expected.Type || got.Scheme != expected.Scheme {
		t.Errorf("Unexpected target: got=%+v expected=%+v", got, expected)
	}
}

func TestSetVariableProxyPass_UnresolvableIgnored(t *testing.T) {
	config := `
server {
    listen 80;
    set $target http://example.com$request_uri;
    location / {
        proxy_pass $target;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Because the variable value contains nginx variables, it should be ignored
	if len(targets) != 0 {
		t.Errorf("Expected 0 targets, got %d", len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
	}
}

func TestSetVariableProxyPass_UpstreamReferenceIgnored(t *testing.T) {
	config := `
upstream api-1 {
    server 127.0.0.1:9000;
    keepalive 16;
}
server {
    listen 80;
    set $target http://api-1/;
    location / {
        proxy_pass $target;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	// Expect only upstream servers, and proxy_pass via $target should be ignored
	expectedTargets := []ProxyTarget{
		{Host: "127.0.0.1", Port: "9000", Type: "upstream"},
	}

	if len(targets) != len(expectedTargets) {
		t.Errorf("Expected %d targets, got %d", len(expectedTargets), len(targets))
		for i, target := range targets {
			t.Logf("Target %d: %+v", i, target)
		}
		return
	}

	targetMap := make(map[string]ProxyTarget)
	for _, target := range targets {
		key := formatSocketAddress(target.Host, target.Port) + ":" + target.Type
		targetMap[key] = target
	}
	for _, expected := range expectedTargets {
		key := formatSocketAddress(expected.Host, expected.Port) + ":" + expected.Type
		if _, found := targetMap[key]; !found {
			t.Errorf("Expected target not found: %+v", expected)
		}
	}
}

func TestSetVariableGrpcPass(t *testing.T) {
	config := `
server {
    listen 80 http2;
    set $g grpc://127.0.0.1:9090;
    location /svc/ {
        grpc_pass $g;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)

	expected := ProxyTarget{Host: "127.0.0.1", Port: "9090", Type: "grpc_pass", Scheme: "grpc"}
	if len(targets) != 1 {
		t.Fatalf("Expected 1 target, got %d", len(targets))
	}
	got := targets[0]
	if got.Host != expected.Host || got.Port != expected.Port || got.Type != expected.Type || got.Scheme != expected.Scheme {
		t.Errorf("Unexpected target: got=%+v expected=%+v", got, expected)
	}
}

// A variable has the value of the block the pass directive stands in, so the
// same name can lead to another target in every location.
func TestSetVariableScopes(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   []string
	}{
		{
			name: "two locations",
			config: `server {
    location /a { set $backend http://10.0.0.1:8001; proxy_pass $backend; }
    location /b { set $backend http://10.0.0.2:8002; proxy_pass $backend; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "two servers",
			config: `server { set $backend http://10.0.0.1:8001; location / { proxy_pass $backend; } }
server { set $backend http://10.0.0.2:8002; location / { proxy_pass $backend; } }`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "proxy_pass and grpc_pass",
			config: `server {
    location /a { set $backend grpc://10.0.0.1:8001; grpc_pass $backend; }
    location /b { set $backend http://10.0.0.2:8002; proxy_pass $backend; }
}`,
			want: []string{"10.0.0.2:8002 proxy_pass", "10.0.0.1:8001 grpc_pass"},
		},
		{
			name: "set again in the location",
			config: `server {
    set $backend http://10.0.0.1:8001;
    location / { set $backend http://10.0.0.2:8002; proxy_pass $backend; }
}`,
			want: []string{"10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "set again to a URL with a variable",
			config: `server {
    set $backend http://10.0.0.1:8001;
    location / { set $backend http://10.0.0.2:8002$request_uri; proxy_pass $backend; }
}`,
			want: nil,
		},
		{
			name: "set in an if",
			config: `server {
    location / {
        set $backend http://10.0.0.1:8001;
        if ($cookie_beta) { set $backend http://10.0.0.2:8002; }
        proxy_pass $backend;
    }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "set in an if over a value of the server",
			config: `server {
    set $backend http://10.0.0.1:8001;
    location / {
        if ($cookie_beta) { set $backend http://10.0.0.2:8002; }
        proxy_pass $backend;
    }
}`,
			want: []string{"10.0.0.2:8002 proxy_pass", "10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "variable of a variable",
			config: `server {
    location /a { set $app http://10.0.0.1:8001; set $backend $app; proxy_pass $backend; }
    location /b { set $app http://10.0.0.2:8002; set $backend $app; proxy_pass $backend; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "internal redirect to a named location",
			config: `server {
    location /a { set $backend http://10.0.0.1:8001; try_files $uri @app; }
    location /b { set $backend http://10.0.0.2:8002; try_files $uri @app; }
    location @app { proxy_pass $backend; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "internal redirect with a variable of a variable",
			config: `server {
    location / { set $app http://10.0.0.1:8001; try_files $uri @app; }
    location @app { set $backend $app; proxy_pass $backend; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "internal redirect to a location with a set in an if",
			config: `server {
    location @app {
        if ($cookie_beta) { set $backend http://10.0.0.2:8002; }
        proxy_pass $backend;
    }
    location / { set $backend http://10.0.0.1:8001; try_files $uri @app; }
}`,
			want: []string{"10.0.0.2:8002 proxy_pass", "10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "internal redirect after a location changes the value of the server",
			config: `server {
    set $backend http://10.0.0.1:8001;
    location / { set $backend http://10.0.0.2:8002; try_files $uri @app; }
    location @app { proxy_pass $backend; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "internal redirect with a chain of variables in any order",
			config: `server {
    location @app { set $backend $app; proxy_pass $backend; }
    location /a { set $app $base; try_files $uri @app; }
    location / { set $base http://10.0.0.1:8001; rewrite ^ /a last; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "set again to a variable without a value in the file",
			config: `server {
    set $backend http://10.0.0.1:8001;
    location / { set $backend $arg_target; proxy_pass $backend; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "set again to a value built from itself",
			config: `server {
    location / { set $b http://10.0.0.1:8001; set $b $b$request_uri; proxy_pass $b; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "set again to a value built from the value of the server",
			config: `server {
    set $b http://10.0.0.1:8001;
    location / { set $b $b$request_uri; proxy_pass $b; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "set again to a value built from itself in braces",
			config: `server {
    location / { set $b http://10.0.0.1:8001; set $b ${b}$request_uri; proxy_pass $b; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass"},
		},
		{
			name: "set again to a value built from itself after an if",
			config: `server {
    location / {
        set $b http://10.0.0.1:8001;
        if ($cookie_beta) { set $b http://10.0.0.2:8002; }
        set $b $b$request_uri;
        proxy_pass $b;
    }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "internal redirect to a location with a value built from itself",
			config: `server {
    set $b http://10.0.0.1:8001;
    location / { set $b http://10.0.0.2:8002; try_files $uri @app; }
    location @app { set $b $b$request_uri; proxy_pass $b; }
}`,
			want: []string{"10.0.0.1:8001 proxy_pass", "10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "set again after a value built from itself",
			config: `server {
    location / {
        set $b http://10.0.0.1:8001;
        set $b $b$request_uri;
        set $b http://10.0.0.2:8002;
        proxy_pass $b;
    }
}`,
			want: []string{"10.0.0.2:8002 proxy_pass"},
		},
		{
			name: "set again to a value built from a variable with a longer name",
			config: `server {
    location / { set $b http://10.0.0.1:8001; set $b $backend$request_uri; proxy_pass $b; }
}`,
			want: nil,
		},
		{
			name: "set again to a value built from a variable with a longer name in braces",
			config: `server {
    location / { set $b http://10.0.0.1:8001; set $b ${backend}$request_uri; proxy_pass $b; }
}`,
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, target := range ParseProxyTargetsFromRawContent(tt.config) {
				got = append(got, formatSocketAddress(target.Host, target.Port)+" "+target.Type)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("targets = %q, want %q", got, tt.want)
			}
		})
	}
}

// A value must not be listed twice, or a few of these blocks fill the memory.
func TestSetVariableToItselfKeepsOneValue(t *testing.T) {
	passes := parsePassDirectives(`location / {
    set $backend http://10.0.0.1:8001;
    if ($cookie_a) { set $backend $backend; }
    if ($cookie_b) { set $backend $backend; }
    proxy_pass $backend;
}`)
	if got, want := passes["proxy_pass"], []string{"http://10.0.0.1:8001"}; !slices.Equal(got, want) {
		t.Errorf("proxy_pass values = %q, want %q", got, want)
	}
}

func TestParseProxyTargetsIgnoresLuaBlockStrings(t *testing.T) {
	config := `
server {
    listen 80;
    location /lua {
        content_by_lua_block {
            local s = [[
                proxy_pass http://evil:8080;
            ]]
            ngx.say("proxy_pass http://evil2:8080;")
        }
    }
    location /real {
        proxy_pass http://127.0.0.1:8080;
    }
}`

	targets := ParseProxyTargetsFromRawContent(config)
	if len(targets) != 1 {
		t.Fatalf("Expected 1 target, got %d: %+v", len(targets), targets)
	}
	if targets[0].Host != "127.0.0.1" || targets[0].Port != "8080" || targets[0].Type != "proxy_pass" {
		t.Errorf("Unexpected target: %+v", targets[0])
	}
}
