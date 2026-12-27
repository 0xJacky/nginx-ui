// Package testpoll checks conditions of the tests over a period of time.
package testpoll

import (
	"testing"
	"time"
)

// Never fails t when condition returns true within waitFor. It checks at the
// start, every tick and once more at the end.
//
// Unlike Never of testify it calls condition on the goroutine of the test, and
// never returns while a call is running. Testify does not wait for the last
// call: a slow one goes on after the test has ended, when the database is
// closed, and a check in it that fails then panics the whole test binary.
func Never(t testing.TB, condition func() bool, waitFor, tick time.Duration) {
	t.Helper()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	end := time.Now().Add(waitFor)
	for {
		isLast := !time.Now().Before(end)
		if condition() {
			t.Fatal("the condition became true")
		}
		if isLast {
			return
		}
		<-ticker.C
	}
}
