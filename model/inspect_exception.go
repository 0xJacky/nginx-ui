package model

// InspectException is an address or network that traffic inspection never
// blocks: an automatic block skips it, a manual block cannot target it, and
// the blocks served to nginx leave it out, even inside a blocked network or
// country.
type InspectException struct {
	Model
	// CIDR is an address or network.
	CIDR      string `json:"cidr" gorm:"column:cidr;index"`
	Reason    string `json:"reason"`
	CreatedBy string `json:"created_by"`
}
