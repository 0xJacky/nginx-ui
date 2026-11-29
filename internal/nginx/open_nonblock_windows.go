//go:build windows

package nginx

// openNonblockFlag is zero on Windows, which has no O_NONBLOCK; its named
// pipes live outside the file system paths an include names.
const openNonblockFlag = 0
