package settings

import "testing"

func TestGetCertRenewalInterval(t *testing.T) {
	tests := []struct {
		name     string
		value    int
		expected int
	}{
		{name: "minimum", value: 0, expected: 1},
		{name: "configured threshold", value: 30, expected: 30},
		{name: "maximum", value: 91, expected: 90},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			settings := &Cert{RenewalInterval: test.value}
			if got := settings.GetCertRenewalInterval(); got != test.expected {
				t.Fatalf("GetCertRenewalInterval() = %d, want %d", got, test.expected)
			}
		})
	}
}

func TestGetRenewAfterIssuanceDays(t *testing.T) {
	if got := CertSettings.RenewAfterIssuanceDays; got != 0 {
		t.Fatalf("default = %d, want 0 (off)", got)
	}
	for value, want := range map[int]int{-1: 0, 0: 0, 1: 1, 15: 15, 365: 365, 366: 365} {
		s := &Cert{RenewAfterIssuanceDays: value}
		if got := s.GetRenewAfterIssuanceDays(); got != want {
			t.Errorf("GetRenewAfterIssuanceDays() for %d = %d, want %d", value, got, want)
		}
	}
}

func TestNormalizeHTTPChallengePort(t *testing.T) {
	valid := map[string]string{
		"":        "9180",
		"  ":      "9180",
		"9180":    "9180",
		"1":       "1",
		"65535":   "65535",
		" 9181 ":  "9181",
		"09181":   "9181",
		"00080":   "80",
		"\t443\n": "443",
	}
	for raw, want := range valid {
		if got, ok := NormalizeHTTPChallengePort(raw); !ok || got != want {
			t.Errorf("NormalizeHTTPChallengePort(%q) = %q, %v, want %q", raw, got, ok, want)
		}
	}

	invalid := []string{
		"0",
		"65536",
		"99999",
		"000080",
		"-1",
		"+80",
		"0x50",
		"80.0",
		"80 81",
		"9180;",
		"9180; return 200",
		"9180\n}\nserver {",
		"$server_port",
		"127.0.0.1:9180",
		"nine",
		"９１８０",
	}
	for _, raw := range invalid {
		if got, ok := NormalizeHTTPChallengePort(raw); ok {
			t.Errorf("NormalizeHTTPChallengePort(%q) = %q, want it refused", raw, got)
		}
	}
}

// A stored port that is not a TCP port, from app.ini, the environment or an
// older version, falls back to the default wherever it is used.
func TestCert_GetHTTPChallengePort(t *testing.T) {
	for raw, want := range map[string]string{
		"":                    "9180",
		"9181":                "9181",
		" 9182 ":              "9182",
		"0":                   "9180",
		"9180;\n}\nserver {}": "9180",
	} {
		s := &Cert{HTTPChallengePort: raw}
		if got := s.GetHTTPChallengePort(); got != want {
			t.Errorf("GetHTTPChallengePort() for %q = %q, want %q", raw, got, want)
		}
	}
}
