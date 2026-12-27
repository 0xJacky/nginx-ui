package cert

import (
	"runtime/debug"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/uozi-tech/cosy/logger"
)

var (
	// mutex is used to control access to certificate operations
	mutex sync.Mutex

	// isProcessing indicates whether a certificate operation is in progress
	isProcessing bool

	// processingMutex protects the isProcessing flag
	processingMutex sync.RWMutex
)

// publishProcessingStatus publishes the processing status to the event bus. It
// runs while the certificate mutex changes hands, so a subscriber that panics
// must not keep the mutex locked or end the operation that holds it.
func publishProcessingStatus(processing bool) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Publishing the certificate processing status panicked: %v\n%s", r, debug.Stack())
		}
	}()
	event.Publish(event.Event{
		Type: event.TypeAutoCertProcessing,
		Data: processing,
	})
}

// lock acquires the certificate mutex
func lock() {
	mutex.Lock()
	setProcessingStatus(true)
}

// unlock releases the certificate mutex
func unlock() {
	setProcessingStatus(false)
	mutex.Unlock()
}

// IsProcessing returns whether a certificate operation is currently in progress
func IsProcessing() bool {
	processingMutex.RLock()
	defer processingMutex.RUnlock()
	return isProcessing
}

// setProcessingStatus updates the processing status and publishes the change
func setProcessingStatus(status bool) {
	processingMutex.Lock()
	if isProcessing != status {
		isProcessing = status
		publishProcessingStatus(status)
	}
	processingMutex.Unlock()
}
