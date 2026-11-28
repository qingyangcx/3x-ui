package model

// ClientTrafficBaseline is the cumulative up/down last seen by the traffic-history
// snapshot job, so a panel restart diffs the next snapshot from here instead of zero.
type ClientTrafficBaseline struct {
	Email string `json:"email" gorm:"primaryKey" example:"user1@example.com"`
	Up    int64  `json:"up" example:"1048576"`
	Down  int64  `json:"down" example:"2097152"`
}
