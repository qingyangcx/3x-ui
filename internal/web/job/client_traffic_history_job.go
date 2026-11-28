package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// ClientTrafficHistoryJob snapshots each client's traffic delta into a
// 10-minute bucket, then downsamples and retires old buckets in the same run.
type ClientTrafficHistoryJob struct {
	clientService service.ClientService
}

func NewClientTrafficHistoryJob() *ClientTrafficHistoryJob {
	return new(ClientTrafficHistoryJob)
}

func (j *ClientTrafficHistoryJob) Run() {
	if err := j.clientService.SnapshotClientTrafficHistory(); err != nil {
		logger.Warning("client traffic history snapshot failed:", err)
	}
	if err := j.clientService.RetainClientTrafficHistory(); err != nil {
		logger.Warning("client traffic history retention failed:", err)
	}
}
