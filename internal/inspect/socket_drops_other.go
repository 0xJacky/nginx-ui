//go:build !linux

package inspect

import "net"

// socketDrops is only known on Linux.
func socketDrops(net.PacketConn) uint64 { return 0 }
