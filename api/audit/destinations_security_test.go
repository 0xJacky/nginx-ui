package audit

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
	"github.com/uozi-tech/cosy/logintake"
	cosySettings "github.com/uozi-tech/cosy/settings"
)

// auditDestinationsEnv lists the destinations the test process sets up.
const auditDestinationsEnv = "NGINX_UI_TEST_AUDIT_DESTINATIONS"

// TestAuditRecordsAreRedactedForEveryDestination runs each set of destinations
// in a process of its own: cosy reads their settings from goroutines that
// outlive a test, so they must not change while a process runs.
func TestAuditRecordsAreRedactedForEveryDestination(t *testing.T) {
	executable, err := os.Executable()
	require.NoError(t, err)
	for _, destinations := range []string{"none", "intake", "sls", "sls+intake", "registered"} {
		t.Run(destinations, func(t *testing.T) {
			t.Parallel()
			command := exec.Command(executable, "-test.run=^TestAuditDestinationProcess$", "-test.v", "-test.timeout=2m")
			command.Env = append(os.Environ(), auditDestinationsEnv+"="+destinations)
			output, err := command.CombinedOutput()
			require.NoError(t, err, string(output))
			require.Contains(t, string(output), "--- PASS: TestAuditDestinationProcess")
		})
	}
}

// logReceiver stands in for the remote services and keeps, by service, the
// text of the API audit records they get.
type logReceiver struct {
	mu      sync.Mutex
	records map[string]string
}

func (r *logReceiver) add(service, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records[service] += text
}

func (r *logReceiver) get(service string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.records[service]
}

func (r *logReceiver) serveIntake(w http.ResponseWriter, request *http.Request) {
	reader, err := gzip.NewReader(request.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var batch logintake.Batch
	if err = json.NewDecoder(reader).Decode(&batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if batch.LogStoreID == "api" {
		for _, line := range batch.Lines {
			for _, field := range line.Fields {
				r.add("intake", field[0]+"="+field[1]+"\n")
			}
		}
	}
	_ = json.NewEncoder(w).Encode(logintake.Response{Inserted: len(batch.Lines)})
}

// RoundTrip answers the requests cosy sends to SLS.
func (r *logReceiver) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Host != "project.sls.test" {
		return (&http.Transport{}).RoundTrip(request)
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	if request.URL.Path == "/logstores/api/shards/lb" {
		r.add("sls", string(decompressLZ4Block(body)))
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{}, Request: request,
		Body: io.NopCloser(strings.NewReader(`{}`)),
	}, nil
}

// decompressLZ4Block undoes the compression of the SLS client.
func decompressLZ4Block(block []byte) []byte {
	var out []byte
	length := func(nibble byte) int {
		n := int(nibble)
		for next := byte(255); nibble == 15 && next == 255; {
			next, block = block[0], block[1:]
			n += int(next)
		}
		return n
	}
	for len(block) > 0 {
		token := block[0]
		block = block[1:]
		literals := length(token >> 4)
		out = append(out, block[:literals]...)
		if block = block[literals:]; len(block) == 0 {
			break
		}
		offset := int(block[0]) | int(block[1])<<8
		block = block[2:]
		for range length(token&15) + 4 {
			out = append(out, out[len(out)-offset])
		}
	}
	return out
}

// Send makes the receiver a destination this package knows nothing about.
func (r *logReceiver) Send(_ time.Time, fields [][2]string) {
	for _, field := range fields {
		r.add("registered", field[0]+"="+field[1]+"\n")
	}
}

func (r *logReceiver) Close(context.Context) error { return nil }

func TestAuditDestinationProcess(t *testing.T) {
	configured := os.Getenv(auditDestinationsEnv)
	if configured == "" {
		t.Skip("runs in a process of its own")
	}
	destinations := strings.Split(configured, "+")
	useTempNginxConf(t)

	receiver := &logReceiver{records: map[string]string{}}
	intake := httptest.NewServer(http.HandlerFunc(receiver.serveIntake))
	t.Cleanup(intake.Close)
	http.DefaultTransport = receiver
	for _, destination := range destinations {
		switch destination {
		case "intake":
			*cosySettings.LogIntakeSettings = cosySettings.LogIntake{
				URL: intake.URL, Token: "token", Service: "nginx-ui", APILogStoreID: "api",
			}
		case "sls":
			*cosySettings.SLSSettings = cosySettings.SLS{
				AccessKeyId: "id", AccessKeySecret: "secret", EndPoint: "http://sls.test",
				ProjectName: "project", APILogStoreName: "api", DefaultLogStoreName: "default",
			}
		case "registered":
			logger.RegisterDestination(logger.KindAudit, receiver)
		}
	}
	// What cosy and internal/kernel do at startup.
	logger.Init(gin.ReleaseMode)
	if cosySettings.SLSSettings.Enable() {
		require.NoError(t, logger.InitAuditSLSProducer(t.Context()))
	}

	const ordinary = "ordinary-marker"
	keyFile := `{"name":"site.key","content":"` + syntheticFileSecret + `","filepath":"ssl/site.key"}`
	ordinaryFile := `{"name":"public.conf","content":"` + ordinary + `","filepath":"conf.d/public.conf"}`
	settingsBody := `{"openai":{"x":"` + syntheticFileSecret + `"}}`
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(LoggingMiddleware())
	engine.GET("/api/config", func(c *gin.Context) {
		body := ordinaryFile
		if c.Query("path") == "ssl/site.key" {
			body = keyFile
		}
		c.Data(http.StatusOK, "application/json", []byte(body))
	})
	engine.POST("/api/settings", func(c *gin.Context) {
		_, _ = io.Copy(io.Discard, c.Request.Body)
		c.JSON(http.StatusOK, gin.H{"message": "ok"})
	})
	request := func(method, target, body string) string {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(installSecretHeaderName, syntheticFileSecret)
		started := time.Now()
		engine.ServeHTTP(recorder, req)
		assert.Less(t, time.Since(started), auditContextHoldTimeout/2)
		require.Equal(t, http.StatusOK, recorder.Code)
		return recorder.Body.String()
	}
	// Callers get what the handler answers.
	assert.Equal(t, keyFile, request(http.MethodGet, "/api/config?path=ssl/site.key", ""))
	assert.Equal(t, ordinaryFile, request(http.MethodGet, "/api/config?path=conf.d/public.conf", ""))
	request(http.MethodPost, "/api/settings", settingsBody)
	logger.Sync()

	for _, service := range []string{"intake", "sls", "registered"} {
		records := receiver.get(service)
		if !strings.Contains("+"+configured+"+", "+"+service+"+") {
			assert.Empty(t, records, service)
			continue
		}
		assert.Contains(t, records, "/api/config", service)
		assert.Contains(t, records, "/api/settings", service)
		assert.NotContains(t, records, syntheticFileSecret, service)
		if service == "registered" {
			assert.NotContains(t, records, ordinary, service)
		} else {
			assert.Contains(t, records, ordinary, service)
		}
	}
}
