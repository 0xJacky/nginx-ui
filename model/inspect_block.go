package model

import "time"

// Origins of an inspection block.
const (
	InspectBlockManual = "manual"
	InspectBlockAuto   = "auto"
)

// InspectBlock denies a client network, or every network of a country,
// through the blocklist source kind of traffic inspection. A block only takes
// effect where a blocklist source of that kind is applied, so a person
// decides where enforcement happens.
type InspectBlock struct {
	Model
	// CIDR is an address or network; empty for a country block.
	CIDR string `json:"cidr" gorm:"column:cidr;index"`
	// Country is an ISO country code; empty for a network block.
	Country string `json:"country" gorm:"index"`
	Reason  string `json:"reason"`
	// Rule is the detection rule behind an automatic block.
	Rule string `json:"rule"`
	// Origin is InspectBlockManual or InspectBlockAuto.
	Origin    string `json:"origin" gorm:"index"`
	CreatedBy string `json:"created_by"`
	// ExpiresAt ends the block; nil keeps it until it is removed.
	ExpiresAt *time.Time `json:"expires_at" gorm:"index"`
}
