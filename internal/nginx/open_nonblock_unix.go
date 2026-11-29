//go:build !windows

package nginx

import "syscall"

// openNonblockFlag makes opening a FIFO return at once instead of waiting
// for a writer.
const openNonblockFlag = syscall.O_NONBLOCK
