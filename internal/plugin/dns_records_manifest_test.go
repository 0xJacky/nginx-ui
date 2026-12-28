package plugin

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
)

func TestDNSRecordsManifestValidation(t *testing.T) {
	manifest := pluginManifest("com.example.records")
	manifest.Capabilities = []string{protocol.CapabilityDNSRecords}
	manifest.DNSRecords = &protocol.ManifestDNSRecords{Providers: manifest.DNS01.Providers}
	manifest.DNS01 = nil
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("record-only manifest: %v", err)
	}
	manifest.DNSRecords.Providers[0].Code = "invalid_code"
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("invalid provider code accepted")
	}
	manifest.DNSRecords = nil
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("missing record providers accepted")
	}
}
