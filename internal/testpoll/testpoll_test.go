package testpoll

import (
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

// failureRecorder is a test that Never fails.
type failureRecorder struct {
	testing.TB
	isFailed bool
}

func (r *failureRecorder) Helper() {}

func (r *failureRecorder) Fatal(...any) {
	r.isFailed = true
	runtime.Goexit()
}

// neverFails reports whether Never fails its test.
func neverFails(condition func() bool, waitFor, tick time.Duration) bool {
	recorder := &failureRecorder{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Never(recorder, condition, waitFor, tick)
	}()
	<-done
	return recorder.isFailed
}

func TestNeverFailsWhenTheConditionBecomesTrue(t *testing.T) {
	for name, after := range map[string]time.Duration{
		"at the start": 0,
		"meanwhile":    110 * time.Millisecond,
		"at the end":   200 * time.Millisecond,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				if !neverFails(func() bool { return time.Since(start) >= after }, 200*time.Millisecond, 20*time.Millisecond) {
					t.Fatal("the condition was missed")
				}
			})
		})
	}
}

// A call that takes longer than the whole period ends before Never returns.
func TestNeverWaitsForASlowCondition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running := false
		calls := 0
		Never(t, func() bool {
			running = true
			time.Sleep(time.Second)
			running = false
			calls++
			return false
		}, 200*time.Millisecond, 20*time.Millisecond)
		if running {
			t.Fatal("the condition is still running")
		}
		if calls != 2 {
			t.Fatalf("the condition ran %d times, want one at the start and one at the end", calls)
		}
	})
}
