package analytic

import (
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/uozi-tech/cosy/logger"
)

func getTotalDiskIO() (read, write uint64) {
	diskIOCounters, err := disk.IOCounters()
	if err != nil {
		logger.Error(err)
		return
	}
	for _, v := range diskIOCounters {
		write += v.WriteCount
		read += v.ReadCount
	}
	return
}

func recordCpu(now time.Time) (user, total float64) {
	cpuUserUsage, cpuTotalUsage, err := GetCPUUsage()
	if err != nil {
		logger.Error(err)
		return
	}

	u := Usage[float64]{
		Time:  now,
		Usage: cpuUserUsage,
	}

	CpuUserRecord = append(CpuUserRecord, u)

	s := Usage[float64]{
		Time:  now,
		Usage: cpuTotalUsage,
	}

	CpuTotalRecord = append(CpuTotalRecord, s)

	if len(CpuUserRecord) > 100 {
		CpuUserRecord = CpuUserRecord[1:]
	}

	if len(CpuTotalRecord) > 100 {
		CpuTotalRecord = CpuTotalRecord[1:]
	}
	return cpuUserUsage, cpuTotalUsage
}

func calculateBytesPerSecond(current, previous uint64, elapsed time.Duration) uint64 {
	if current < previous || elapsed <= 0 {
		return 0
	}

	return uint64(float64(current-previous) / elapsed.Seconds())
}

func recordNetwork() (recv, sent uint64) {
	// Get network statistics using GetNetworkStat which includes Ethernet interfaces
	networkStats, err := GetNetworkStat()
	if err != nil {
		logger.Error(err)
		return
	}

	sampledAt := time.Now()
	elapsed := sampledAt.Sub(LastNetSampleAt)
	bytesRecv := calculateBytesPerSecond(networkStats.BytesRecv, LastNetRecv, elapsed)
	bytesSent := calculateBytesPerSecond(networkStats.BytesSent, LastNetSent, elapsed)

	// Update records
	NetRecvRecord = append(NetRecvRecord, Usage[uint64]{
		Time:  sampledAt,
		Usage: bytesRecv,
	})
	NetSentRecord = append(NetSentRecord, Usage[uint64]{
		Time:  sampledAt,
		Usage: bytesSent,
	})

	// Update last values
	LastNetRecv = networkStats.BytesRecv
	LastNetSent = networkStats.BytesSent
	LastNetSampleAt = sampledAt

	// Limit record size
	if len(NetRecvRecord) > 100 {
		NetRecvRecord = NetRecvRecord[1:]
	}
	if len(NetSentRecord) > 100 {
		NetSentRecord = NetSentRecord[1:]
	}
	return bytesRecv, bytesSent
}

func recordDiskIO(now time.Time) (reads, writes uint64) {
	readCount, writeCount := getTotalDiskIO()
	// The totals drop when a disk is removed or the counters cannot be read.
	if readCount > LastDiskReads {
		reads = readCount - LastDiskReads
	}
	if writeCount > LastDiskWrites {
		writes = writeCount - LastDiskWrites
	}

	DiskReadRecord = append(DiskReadRecord, Usage[uint64]{
		Time:  now,
		Usage: reads,
	})
	DiskWriteRecord = append(DiskWriteRecord, Usage[uint64]{
		Time:  now,
		Usage: writes,
	})
	if len(DiskReadRecord) > 100 {
		DiskReadRecord = DiskReadRecord[1:]
	}
	if len(DiskWriteRecord) > 100 {
		DiskWriteRecord = DiskWriteRecord[1:]
	}
	LastDiskWrites = writeCount
	LastDiskReads = readCount
	return reads, writes
}
