//go:build linux

package inspect

import (
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// socketDrops returns how many datagrams the kernel dropped because the buffer
// of the UDP socket was full. The receiver never sees those.
func socketDrops(conn net.PacketConn) uint64 {
	sc, ok := conn.(syscall.Conn)
	if !ok {
		return 0
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return 0
	}
	var st syscall.Stat_t
	var statErr error
	if err := raw.Control(func(fd uintptr) { statErr = syscall.Fstat(int(fd), &st) }); err != nil || statErr != nil {
		return 0
	}
	inode := strconv.FormatUint(uint64(st.Ino), 10)
	for _, table := range []string{"/proc/self/net/udp", "/proc/self/net/udp6"} {
		content, err := os.ReadFile(table)
		if err != nil {
			continue
		}
		if n, ok := dropsOf(string(content), inode); ok {
			return n
		}
	}
	return 0
}

// dropsOf reads the drops column of the socket with that inode.
func dropsOf(table, inode string) (uint64, bool) {
	for line := range strings.Lines(table) {
		fields := strings.Fields(line)
		if len(fields) < 13 || fields[9] != inode {
			continue
		}
		n, err := strconv.ParseUint(fields[len(fields)-1], 10, 64)
		return n, err == nil
	}
	return 0, false
}
