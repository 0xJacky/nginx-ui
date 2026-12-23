package settings

import (
	"testing"
	"time"
)

func TestInspectGettersFallBackToDefaults(t *testing.T) {
	s := &Inspect{MaxBodyBytes: -1}

	if got := s.GetListenAddress(); got != DefaultInspectListenAddress {
		t.Fatalf("listen address = %q", got)
	}
	if got := s.GetRetention(); got != DefaultInspectRetentionHours*time.Hour {
		t.Fatalf("retention = %v", got)
	}
	if got := s.GetFindingRetention(); got != DefaultInspectFindingRetentionDays*24*time.Hour {
		t.Fatalf("finding retention = %v", got)
	}
	if got := s.GetMaxDatabaseBytes(); got != DefaultInspectMaxDatabaseMB<<20 {
		t.Fatalf("max database bytes = %d", got)
	}
	if got := s.GetMaxEventsPerSecond(); got != DefaultInspectMaxEventsPerSecond {
		t.Fatalf("max events per second = %d", got)
	}
	if got := s.GetMaxBodyBytes(); got != 0 {
		t.Fatalf("a negative body limit must store no body, got %d", got)
	}
	if s.IsEnforcing() {
		t.Fatal("an empty mode must only observe")
	}
	if got := s.GetAutoBlockScore(); got != DefaultInspectAutoBlockScore {
		t.Fatalf("auto block score = %v", got)
	}
	if got := s.GetAutoBlockDuration(); got != DefaultInspectAutoBlockMinutes*time.Minute {
		t.Fatalf("auto block duration = %v", got)
	}
}

func TestInspectGettersKeepConfiguredValues(t *testing.T) {
	s := &Inspect{
		ListenAddress:        " 127.0.0.1:6000 ",
		DatabasePath:         "/data/inspect.db",
		RetentionHours:       6,
		FindingRetentionDays: 2,
		MaxDatabaseMB:        64,
		MaxEventsPerSecond:   10,
		MaxBodyBytes:         100,
		Mode:                 " Enforce ",
		AutoBlockScore:       30,
		AutoBlockMinutes:     5,
	}

	if got := s.GetListenAddress(); got != "127.0.0.1:6000" {
		t.Fatalf("listen address = %q", got)
	}
	if got := s.GetDatabasePath(); got != "/data/inspect.db" {
		t.Fatalf("database path = %q", got)
	}
	if got := s.GetRetention(); got != 6*time.Hour {
		t.Fatalf("retention = %v", got)
	}
	if got := s.GetFindingRetention(); got != 48*time.Hour {
		t.Fatalf("finding retention = %v", got)
	}
	if got := s.GetMaxDatabaseBytes(); got != 64<<20 {
		t.Fatalf("max database bytes = %d", got)
	}
	if got := s.GetMaxEventsPerSecond(); got != 10 {
		t.Fatalf("max events per second = %d", got)
	}
	if got := s.GetMaxBodyBytes(); got != 100 {
		t.Fatalf("max body bytes = %d", got)
	}
	if !s.IsEnforcing() {
		t.Fatal("mode enforce must enforce")
	}
	if got := s.GetAutoBlockScore(); got != 30 {
		t.Fatalf("auto block score = %v", got)
	}
	if got := s.GetAutoBlockDuration(); got != 5*time.Minute {
		t.Fatalf("auto block duration = %v", got)
	}
}

func TestInspectSectionIsRegistered(t *testing.T) {
	section, ok := sections.Get("inspect")
	if !ok || section != InspectSettings {
		t.Fatal("the inspect section is not registered")
	}
	if envPrefixMap["INSPECT"] != InspectSettings {
		t.Fatal("the inspect section cannot be set from the environment")
	}
}
