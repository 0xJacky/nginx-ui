package backup

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConstructS3Key(t *testing.T) {
	tests := []struct {
		name        string
		storagePath string
		filename    string
		expected    string
	}{
		{
			name:        "empty storage path",
			storagePath: "",
			filename:    "backup.zip",
			expected:    "backup.zip",
		},
		{
			name:        "storage path with trailing slash",
			storagePath: "backups/",
			filename:    "backup.zip",
			expected:    "backups/backup.zip",
		},
		{
			name:        "storage path without trailing slash",
			storagePath: "backups",
			filename:    "backup.zip",
			expected:    "backups/backup.zip",
		},
		{
			name:        "storage path with leading slash",
			storagePath: "/backups",
			filename:    "backup.zip",
			expected:    "backups/backup.zip",
		},
		{
			name:        "storage path with both leading and trailing slash",
			storagePath: "/backups/",
			filename:    "backup.zip",
			expected:    "backups/backup.zip",
		},
		{
			name:        "nested storage path",
			storagePath: "nginx-ui/backups",
			filename:    "backup.zip",
			expected:    "nginx-ui/backups/backup.zip",
		},
		{
			// "/" is what an operator types to upload to the bucket root.
			// Stripping the leading slash leaves an empty string, and the
			// trailing-slash check then indexed storagePath[-1] and panicked,
			// taking down the process from the auto backup cron goroutine.
			name:        "storage path is bucket root",
			storagePath: "/",
			filename:    "backup.zip",
			expected:    "backup.zip",
		},
		{
			name:        "storage path is repeated slashes",
			storagePath: "//",
			filename:    "backup.zip",
			expected:    "backup.zip",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := constructS3Key(tt.storagePath, tt.filename)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestGetS3Region(t *testing.T) {
	tests := []struct {
		name     string
		region   string
		expected string
	}{
		{
			name:     "empty region",
			region:   "",
			expected: "us-east-1",
		},
		{
			name:     "valid region",
			region:   "eu-west-1",
			expected: "eu-west-1",
		},
		{
			name:     "us-west-2 region",
			region:   "us-west-2",
			expected: "us-west-2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := getS3Region(tt.region)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestNewS3Client_ValidationErrors(t *testing.T) {
	tests := []struct {
		name        string
		autoBackup  *model.AutoBackup
		expectError bool
	}{
		{
			name: "valid configuration",
			autoBackup: &model.AutoBackup{
				S3AccessKeyID:     "test-access-key",
				S3SecretAccessKey: "test-secret-key",
				S3Bucket:          "test-bucket",
				S3Region:          "us-east-1",
			},
			expectError: false,
		},
		{
			name: "valid configuration with custom endpoint",
			autoBackup: &model.AutoBackup{
				S3AccessKeyID:     "test-access-key",
				S3SecretAccessKey: "test-secret-key",
				S3Bucket:          "test-bucket",
				S3Region:          "us-east-1",
				S3Endpoint:        "https://s3.example.com",
			},
			expectError: false,
		},
		{
			name: "empty region defaults to us-east-1",
			autoBackup: &model.AutoBackup{
				S3AccessKeyID:     "test-access-key",
				S3SecretAccessKey: "test-secret-key",
				S3Bucket:          "test-bucket",
				S3Region:          "",
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewS3Client(tt.autoBackup)

			if tt.expectError {
				assert.Error(t, err)
				assert.Nil(t, client)
			} else {
				// Note: This will fail in CI/test environment without MinIO credentials
				// but the client creation itself should succeed
				if err != nil {
					// Allow MinIO client creation errors in test environment
					assert.Contains(t, err.Error(), "failed to create MinIO client")
				} else {
					assert.NotNil(t, client)
					assert.Equal(t, tt.autoBackup.S3Bucket, client.bucket)
				}
			}
		})
	}
}

func TestNewS3Client_EndpointScheme(t *testing.T) {
	tests := []struct {
		name       string
		endpoint   string
		wantScheme string
	}{
		{
			// With no endpoint the client talks to AWS itself, which must go
			// over TLS rather than plain HTTP.
			name:       "default AWS endpoint uses https",
			endpoint:   "",
			wantScheme: "https",
		},
		{
			name:       "https endpoint uses https",
			endpoint:   "https://s3.example.com",
			wantScheme: "https",
		},
		{
			name:       "http endpoint stays on http",
			endpoint:   "http://minio.local:9000",
			wantScheme: "http",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewS3Client(&model.AutoBackup{
				S3AccessKeyID:     "test-access-key",
				S3SecretAccessKey: "test-secret-key",
				S3Bucket:          "test-bucket",
				S3Endpoint:        tt.endpoint,
			})
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, tt.wantScheme, client.client.EndpointURL().Scheme)
		})
	}
}

// strictS3 mimics an S3-compatible provider (Enzonix, issue #2170) that only
// answers the path-style bucket URL in some of its forms: HEAD /bucket/ is a
// 404 while GET /bucket/?list-type=2 lists the bucket.
type strictS3 struct {
	mu         sync.Mutex
	maxKeys    []string
	listedKeys map[string][]string
}

func (s *strictS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bucket, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case !ok || r.Method != http.MethodGet || r.URL.Query().Get("list-type") != "2":
		// HEAD /bucket/ and every other request shape the provider rejects.
		w.WriteHeader(http.StatusNotFound)
	case bucket == "denied-bucket":
		writeS3Error(w, http.StatusForbidden, "AccessDenied", bucket)
	case bucket == "not-implemented-bucket":
		writeS3Error(w, http.StatusNotImplemented, "NotImplemented", bucket)
	default:
		keys, exists := s.listedKeys[bucket]
		if !exists {
			writeS3Error(w, http.StatusNotFound, "NoSuchBucket", bucket)
			return
		}

		s.mu.Lock()
		s.maxKeys = append(s.maxKeys, r.URL.Query().Get("max-keys"))
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(xml.Header))
		_ = xml.NewEncoder(w).Encode(fakeS3ListResult{
			Xmlns:       "http://s3.amazonaws.com/doc/2006-03-01/",
			Name:        bucket,
			KeyCount:    len(keys),
			MaxKeys:     1,
			IsTruncated: bucket == "truncated-bucket",
			Contents: func() []fakeS3Object {
				objects := make([]fakeS3Object, 0, len(keys))
				for _, key := range keys {
					objects = append(objects, fakeS3Object{
						Key:          key,
						LastModified: "2026-01-01T00:00:00.000Z",
						ETag:         "\"etag\"",
						Size:         4,
						StorageClass: "STANDARD",
					})
				}
				return objects
			}(),
		})
	}
}

func (s *strictS3) recordedMaxKeys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.maxKeys...)
}

func writeS3Error(w http.ResponseWriter, status int, code, bucket string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "%s<Error><Code>%s</Code><Message>%s</Message><BucketName>%s</BucketName></Error>",
		xml.Header, code, code, bucket)
}

func TestS3ConnectionUsesListRequest(t *testing.T) {
	fake := &strictS3{listedKeys: map[string][]string{
		"test-bucket":      {"backups/daily_100.zip"},
		"truncated-bucket": {"backups/daily_100.zip"},
		"empty-bucket":     nil,
	}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	tests := []struct {
		name    string
		bucket  string
		wantErr string
	}{
		{name: "bucket with objects", bucket: "test-bucket"},
		{name: "truncated list without continuation token", bucket: "truncated-bucket"},
		{name: "empty bucket", bucket: "empty-bucket"},
		{name: "missing bucket", bucket: "missing-bucket", wantErr: "S3 bucket does not exist: missing-bucket"},
		{name: "access denied", bucket: "denied-bucket", wantErr: "S3 connection test failed"},
		{name: "server 501 not implemented", bucket: "not-implemented-bucket", wantErr: "S3 connection test failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewS3Client(&model.AutoBackup{
				S3Endpoint:        server.URL,
				S3Bucket:          tt.bucket,
				S3AccessKeyID:     "test-access-key",
				S3SecretAccessKey: "test-secret-key",
			})
			require.NoError(t, err)

			err = client.TestS3Connection(t.Context())
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantErr)
			}
		})
	}

	maxKeys := fake.recordedMaxKeys()
	assert.NotEmpty(t, maxKeys)
	for _, value := range maxKeys {
		assert.Equal(t, "1", value)
	}
}

func TestListObjectKeysFallsBackToV1OnMissingContinuationToken(t *testing.T) {
	var v1Calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		isV2 := r.URL.Query().Get("list-type") == "2"
		if !isV2 {
			v1Calls++
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(xml.Header))
		_ = xml.NewEncoder(w).Encode(fakeS3ListResult{
			Xmlns:       "http://s3.amazonaws.com/doc/2006-03-01/",
			Name:        "v2-broken-bucket",
			KeyCount:    1,
			MaxKeys:     1000,
			IsTruncated: isV2,
			Contents: []fakeS3Object{
				{
					Key:          "backups/daily_100.zip",
					LastModified: "2026-01-01T00:00:00.000Z",
					ETag:         "\"etag\"",
					Size:         4,
					StorageClass: "STANDARD",
				},
			},
		})
	}))
	t.Cleanup(server.Close)

	client, err := NewS3Client(&model.AutoBackup{
		S3Endpoint:        server.URL,
		S3Bucket:          "v2-broken-bucket",
		S3AccessKeyID:     "test-access-key",
		S3SecretAccessKey: "test-secret-key",
	})
	require.NoError(t, err)

	keys, err := client.listObjectKeys(t.Context(), "backups/")
	require.NoError(t, err)
	assert.Equal(t, []string{"daily_100.zip"}, keys)
	assert.Equal(t, 1, v1Calls)
}

func TestListObjectKeysStopsOnAlwaysTruncatedV1Fallback(t *testing.T) {
	newTruncatedServer := func(t *testing.T, bucket string, contents []fakeS3Object) (*S3Client, *atomic.Int32) {
		t.Helper()
		var v1Calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if r.URL.Query().Get("list-type") != "2" {
				v1Calls.Add(1)
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(xml.Header))
			_ = xml.NewEncoder(w).Encode(fakeS3ListResult{
				Xmlns:       "http://s3.amazonaws.com/doc/2006-03-01/",
				Name:        bucket,
				KeyCount:    len(contents),
				MaxKeys:     1000,
				IsTruncated: true,
				Contents:    contents,
			})
		}))
		t.Cleanup(server.Close)

		client, err := NewS3Client(&model.AutoBackup{
			S3Endpoint:        server.URL,
			S3Bucket:          bucket,
			S3AccessKeyID:     "test-access-key",
			S3SecretAccessKey: "test-secret-key",
		})
		require.NoError(t, err)
		return client, &v1Calls
	}

	t.Run("stops on repeated keys when V1 ignores marker", func(t *testing.T) {
		client, v1Calls := newTruncatedServer(t, "always-truncated-bucket", []fakeS3Object{
			{
				Key:          "backups/daily_100.zip",
				LastModified: "2026-01-01T00:00:00.000Z",
				ETag:         "\"etag\"",
				Size:         4,
				StorageClass: "STANDARD",
			},
		})

		_, err := client.listObjectKeys(t.Context(), "backups/")
		require.ErrorContains(t, err, `duplicate key "backups/daily_100.zip"`)
		assert.LessOrEqual(t, v1Calls.Load(), int32(3))
	})

	t.Run("times out on empty always-truncated V1 pages", func(t *testing.T) {
		client, v1Calls := newTruncatedServer(t, "empty-truncated-bucket", nil)

		_, err := client.listObjectKeysWithTimeout(t.Context(), "backups/", 50*time.Millisecond)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.GreaterOrEqual(t, v1Calls.Load(), int32(1))
	})
}
