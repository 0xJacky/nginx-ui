package sites

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/go-acme/lego/v5/certcrypto"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAutoCertTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Cert{}); err != nil {
		t.Fatal(err)
	}
	model.Use(db)
	t.Cleanup(func() { model.Use(nil) })

	return db
}

func TestPersistAutoCertOptionsWritesCommonNameAndClearsBooleans(t *testing.T) {
	db := setupAutoCertTestDB(t)
	certModel := &model.Cert{
		Name:             "203.0.113.8",
		Filename:         "default.conf",
		KeyType:          certcrypto.RSA2048,
		MustStaple:       true,
		ChallengeConfig:  map[string]any{"disable_cname": true},
		EnableCommonName: true,
		RevokeOld:        true,
		Profile:          "shortlived",
	}
	if err := db.Create(certModel).Error; err != nil {
		t.Fatal(err)
	}
	found, err := model.FirstOrCreateCert("default.conf", certcrypto.RSA2048)
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != certModel.ID {
		t.Fatalf("FirstOrCreateCert created duplicate ID %d, want %d", found.ID, certModel.ID)
	}

	err = persistAutoCertOptions(certModel, "default.conf", autoCertRequest{
		Domains:         []string{"203.0.113.8"},
		ChallengeMethod: model.CertChallengeMethodHTTP01,
		KeyType:         certcrypto.EC256,
		DnsCredentialID: 10,
		ACMEUserID:      20,
	})
	if err != nil {
		t.Fatal(err)
	}

	var got model.Cert
	if err := db.First(&got, certModel.ID).Error; err != nil {
		t.Fatal(err)
	}

	if got.EnableCommonName {
		t.Fatalf("EnableCommonName = true, want false")
	}
	if got.MustStaple {
		t.Fatalf("MustStaple = true, want false")
	}
	if len(got.ChallengeConfig) != 0 {
		t.Fatalf("ChallengeConfig = %#v, want cleared", got.ChallengeConfig)
	}
	if got.RevokeOld {
		t.Fatalf("RevokeOld = true, want false")
	}
	if got.Profile != "shortlived" {
		t.Fatalf("Profile = %q, want preserved shortlived", got.Profile)
	}
	if got.Name != "203.0.113.8" || got.Filename != "default.conf" {
		t.Fatalf("Name/Filename = %q/%q, want IP/config association", got.Name, got.Filename)
	}
	if got.KeyType != certcrypto.EC256 {
		t.Fatalf("KeyType = %s, want %s", got.KeyType, certcrypto.EC256)
	}
	if len(got.Domains) != 1 || got.Domains[0] != "203.0.113.8" {
		t.Fatalf("Domains = %#v, want IP identifier", got.Domains)
	}
}

func TestPersistAutoCertOptionsWritesChallengeConfig(t *testing.T) {
	db := setupAutoCertTestDB(t)
	certModel := &model.Cert{
		Name:     "example.com",
		Filename: "example.conf",
		KeyType:  certcrypto.EC256,
	}
	if err := db.Create(certModel).Error; err != nil {
		t.Fatal(err)
	}

	err := persistAutoCertOptions(certModel, "example.conf", autoCertRequest{
		Domains:         []string{"example.com"},
		ChallengeMethod: model.CertChallengeMethodDNS01,
		KeyType:         certcrypto.EC256,
		DnsCredentialID: 10,
		ChallengeConfig: map[string]any{
			"credential_id":                        "10",
			"disable_authoritative_ns_propagation": true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var got model.Cert
	if err := db.First(&got, certModel.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.ChallengeConfig["credential_id"] != "10" {
		t.Fatalf("ChallengeConfig[credential_id] = %#v, want \"10\"", got.ChallengeConfig["credential_id"])
	}
	if got.ChallengeConfig["disable_authoritative_ns_propagation"] != true {
		t.Fatalf("ChallengeConfig = %#v, want the dns01 option persisted", got.ChallengeConfig)
	}
}

func TestAddDomainToAutoCertRefusesMaskedChallengeConfig(t *testing.T) {
	db := setupAutoCertTestDB(t)
	if err := db.AutoMigrate(&model.Site{}, &model.Namespace{}); err != nil {
		t.Fatal(err)
	}
	query.Use(db)
	query.SetDefault(db)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/auto_cert/:name", AddDomainToAutoCert)

	post := func(pin string) int {
		body := `{"domains":["example.com"],"challenge_method":"dns01","key_type":"P256",` +
			`"challenge_config":{"credential_id":"10","nested":[{"pin":"` + pin + `"}]}}`
		request := httptest.NewRequest(http.MethodPost, "/auto_cert/example.com", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder.Code
	}

	if code := post(settings.RedactedSensitiveValue); code == http.StatusOK {
		t.Fatal("masked challenge options were accepted")
	}
	var count int64
	if err := db.Model(&model.Cert{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("records = %d, err = %v, want none", count, err)
	}
	if code := post("1234"); code != http.StatusOK {
		t.Fatalf("status = %d, want the unmasked options accepted", code)
	}
}
