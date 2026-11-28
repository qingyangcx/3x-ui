package model

// ClientTrafficSample is one bucket of a client's up/down delta bytes; Resolution is the
// bucket's current tier in seconds (600 recent, 3600 and 86400 once rolled up).
type ClientTrafficSample struct {
	Id          int64  `json:"id" gorm:"primaryKey;autoIncrement" example:"14825"`
	Email       string `json:"email" gorm:"uniqueIndex:idx_client_traffic_sample,priority:1;not null" example:"user1@example.com"`
	Resolution  int    `json:"resolution" gorm:"uniqueIndex:idx_client_traffic_sample,priority:2" example:"600"`
	BucketStart int64  `json:"bucketStart" gorm:"uniqueIndex:idx_client_traffic_sample,priority:3" example:"1735689600"`
	Up          int64  `json:"up" example:"1048576"`
	Down        int64  `json:"down" example:"2097152"`
}
