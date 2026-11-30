package env

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBackendCapacityIsReported(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		capacity string
		want     bool
	}{
		// What a Doris or StarRocks FE prints for a backend whose disk report it
		// has not processed yet: a table created in that state fails with
		// "Failed to find enough backend ... hdd disks count={}".
		{name: "placeholder before the disk report", capacity: "0.000 ", want: false},
		{name: "empty", capacity: "", want: false},
		{name: "not a number", capacity: "unknown", want: false},
		{name: "reported bytes", capacity: "1.000 B", want: true},
		{name: "reported gigabytes", capacity: "1006.854 GB", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, backendCapacityIsReported(tc.capacity))
		})
	}
}

// The SHOW BACKENDS header rows below are the ones the pinned images answer
// with, Doris 4.1.3 and StarRocks 4.1. Readiness reads Alive and TotalCapacity
// by name, so a rename would turn the wait into a silent timeout on a healthy
// cluster.
var (
	dorisBackendColumns = []string{
		"BackendId", "Host", "HeartbeatPort", "BePort", "HttpPort", "BrpcPort",
		"ArrowFlightSqlPort", "LastStartTime", "LastHeartbeat", "Alive",
		"SystemDecommissioned", "TabletNum", "DataUsedCapacity",
		"TrashUsedCapacity", "AvailCapacity", "TotalCapacity", "UsedPct",
		"MaxDiskUsedPct", "RemoteUsedCapacity", "Tag", "ErrMsg", "Version",
		"Status", "HeartbeatFailureCounter", "CpuCores", "Memory", "LiveSince",
		"RunningTasks", "NodeRole",
	}
	starRocksBackendColumns = []string{
		"BackendId", "IP", "HeartbeatPort", "BePort", "HttpPort", "BrpcPort",
		"LastStartTime", "LastHeartbeat", "Alive", "SystemDecommissioned",
		"ClusterDecommissioned", "TabletNum", "DataUsedCapacity", "AvailCapacity",
		"TotalCapacity", "UsedPct", "MaxDiskUsedPct", "ErrMsg", "Version",
		"Status", "DataTotalCapacity", "DataUsedPct", "CpuCores", "MemLimit",
		"NumRunningQueries", "MemUsedPct", "CpuUsedPct", "DataCacheMetrics",
		"Location", "StatusCode",
	}
)

func TestBackendRowReady(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		columns []string
		values  map[string]string
		want    bool
	}{
		{
			name:    "Doris reports disks",
			columns: dorisBackendColumns,
			values:  map[string]string{"Alive": "true", "TotalCapacity": "1006.854 GB"},
			want:    true,
		},
		{
			name:    "Doris before the disk report",
			columns: dorisBackendColumns,
			values:  map[string]string{"Alive": "true", "TotalCapacity": "0.000 "},
			want:    false,
		},
		{
			name:    "Doris backend not alive",
			columns: dorisBackendColumns,
			values:  map[string]string{"Alive": "false", "TotalCapacity": "1006.854 GB"},
			want:    false,
		},
		{
			name:    "StarRocks reports disks",
			columns: starRocksBackendColumns,
			values:  map[string]string{"Alive": "true", "TotalCapacity": "1006.854 GB"},
			want:    true,
		},
		{
			name:    "StarRocks before the disk report",
			columns: starRocksBackendColumns,
			values:  map[string]string{"Alive": "true", "TotalCapacity": "0.000 "},
			want:    false,
		},
		{
			name:    "unexpected headers",
			columns: []string{"BackendId", "Host", "BackendAlive", "TotalCapacity"},
			values:  map[string]string{"BackendAlive": "true", "TotalCapacity": "1006.854 GB"},
			want:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := make([]sql.NullString, len(tc.columns))
			for i, column := range tc.columns {
				row[i] = sql.NullString{String: tc.values[column], Valid: true}
			}
			require.Equal(t, tc.want, backendRowReady(tc.columns, row))
		})
	}
}
