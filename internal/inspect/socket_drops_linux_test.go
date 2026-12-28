package inspect

import (
	"bytes"
	"net"
	"testing"
)

func TestDropsOf(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
 1234: 0100007F:C8C8 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 4242 2 0000000000000000 17
 1235: 0100007F:C8C9 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 4243 2 0000000000000000 0
`
	if n, ok := dropsOf(table, "4242"); !ok || n != 17 {
		t.Fatalf("n=%d ok=%v", n, ok)
	}
	if _, ok := dropsOf(table, "17"); ok {
		t.Fatal("another column is no inode")
	}
}

// Datagrams that found the buffer of the socket full are counted as dropped.
func TestReceiverCountsWhatTheKernelDropped(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.(*net.UDPConn).SetReadBuffer(4096)
	client, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	flood := func() {
		for range 200 {
			_, _ = client.Write(bytes.Repeat([]byte("x"), 1000))
		}
	}
	r := newReceiver(conn, 1, func() int { return 0 }, true)
	flood()
	first := r.Stats().Dropped
	if first == 0 {
		t.Fatal("nothing counted")
	}
	// The next receiver of the socket starts from zero.
	next := newReceiver(conn, 1, func() int { return 0 }, true)
	if n := next.Stats().Dropped; n != 0 {
		t.Fatalf("the next receiver starts with %d", n)
	}
	flood()
	if next.Stats().Dropped == 0 || r.Stats().Dropped <= first {
		t.Fatal("later drops are not counted")
	}
}
