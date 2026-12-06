package model

import (
	"time"

	"gorm.io/gorm"
)

// CertAdvisoryRuleAll is the rule id of an ignore that covers every advisory
// of one certificate.
const CertAdvisoryRuleAll = "*"

// CertAdvisoryIgnore silences certificate advisories until it is removed.
//
//   - CertID and RuleID set: one rule for one certificate.
//   - CertID set and RuleID "*": every rule for that certificate.
//   - CertID 0 and RuleID set: the rule for every certificate, which is also
//     how a node level rule is ignored.
//
// An ignore belongs to the certificate record, so it survives renewals and is
// deleted together with the certificate.
type CertAdvisoryIgnore struct {
	ID        uint64    `gorm:"primary_key" json:"id"`
	CertID    uint64    `gorm:"uniqueIndex:idx_cert_advisory_ignore" json:"cert_id"`
	RuleID    string    `gorm:"uniqueIndex:idx_cert_advisory_ignore" json:"rule_id"`
	Reason    string    `json:"reason"`
	UserID    uint64    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

// CertAdvisoryNotice records that the certificate health check saw an
// advisory, so it is announced once while it persists. The row is removed
// when the advisory resolves, so a returning advisory is announced again.
//
// A nil NotifiedAt marks an advisory that waits for a later check to
// confirm it before it is announced.
type CertAdvisoryNotice struct {
	ID          uint64     `gorm:"primary_key" json:"id"`
	CertID      uint64     `gorm:"uniqueIndex:idx_cert_advisory_notice" json:"cert_id"`
	RuleID      string     `gorm:"uniqueIndex:idx_cert_advisory_notice" json:"rule_id"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	NotifiedAt  *time.Time `json:"notified_at"`
}

// Announced reports whether the advisory was announced already.
func (n *CertAdvisoryNotice) Announced() bool {
	return n.NotifiedAt != nil
}

// DeleteCertAdvisoryRecords removes the advisory ignores and notices of
// deleted certificates. Rows that apply to every certificate (id 0) stay.
func DeleteCertAdvisoryRecords(tx *gorm.DB, certIDs ...uint64) error {
	ids := make([]uint64, 0, len(certIDs))
	for _, id := range certIDs {
		if id != 0 {
			ids = append(ids, id)
		}
	}
	if tx == nil || len(ids) == 0 {
		return nil
	}
	if err := tx.Where("cert_id IN ?", ids).Delete(&CertAdvisoryIgnore{}).Error; err != nil {
		return err
	}
	return tx.Where("cert_id IN ?", ids).Delete(&CertAdvisoryNotice{}).Error
}
