package model

// AnalyticHistory is one minute of server statistics. The values are averages
// over the minute; the time is its start in Unix seconds and also the key, so
// a row stays small and new rows always go to the end of the table.
type AnalyticHistory struct {
	Time       int64   `json:"time" gorm:"primaryKey;autoIncrement:false"`
	CPUUser    float64 `json:"cpu_user"`
	CPUTotal   float64 `json:"cpu_total"`
	NetRecv    int64   `json:"net_recv"`
	NetSent    int64   `json:"net_sent"`
	DiskReads  float64 `json:"disk_reads"`
	DiskWrites float64 `json:"disk_writes"`
}
