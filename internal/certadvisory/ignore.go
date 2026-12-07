package certadvisory

import (
	"strings"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// IgnoreRequest describes an ignore. CertID 0 applies the rule to every
// certificate; RuleID "*" covers every rule of the certificate.
type IgnoreRequest struct {
	CertID uint64 `json:"cert_id"`
	RuleID string `json:"rule_id" binding:"required"`
	Reason string `json:"reason"`
}

// AddIgnore stores an ignore and returns it. Ignoring the same certificate
// and rule again returns the existing ignore unchanged.
func AddIgnore(request IgnoreRequest, userID uint64) (*model.CertAdvisoryIgnore, error) {
	db := model.UseDB()
	if db == nil {
		return nil, ErrDatabaseNotInitialized
	}
	ruleID := strings.TrimSpace(request.RuleID)
	if err := validateIgnore(request.CertID, ruleID); err != nil {
		return nil, err
	}
	if request.CertID != 0 {
		if _, err := query.Cert.FirstByID(request.CertID); err != nil {
			return nil, err
		}
	}

	ignore := &model.CertAdvisoryIgnore{
		CertID: request.CertID,
		RuleID: ruleID,
		Reason: strings.TrimSpace(request.Reason),
		UserID: userID,
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(ignore).Error; err != nil {
			return err
		}
		return tx.Where("cert_id = ? AND rule_id = ?", ignore.CertID, ignore.RuleID).First(ignore).Error
	})
	if err != nil {
		return nil, err
	}
	return ignore, nil
}

func validateIgnore(certID uint64, ruleID string) error {
	if ruleID == model.CertAdvisoryRuleAll {
		if certID == 0 {
			return ErrIgnoreNeedsTarget
		}
		return nil
	}
	rule, ok := RuleByID(ruleID)
	if !ok {
		return cosy.WrapErrorWithParams(ErrUnknownRule, ruleID)
	}
	if rule.Scope == ScopeNode && certID != 0 {
		return cosy.WrapErrorWithParams(ErrNodeRuleNeedsNoCert, ruleID)
	}
	return nil
}

// RemoveIgnore deletes an ignore, so the findings it covered count again.
func RemoveIgnore(id uint64) error {
	q := query.CertAdvisoryIgnore
	ignore, err := q.Where(q.ID.Eq(id)).First()
	if err != nil {
		return err
	}
	_, err = q.Where(q.ID.Eq(ignore.ID)).Delete()
	return err
}

// purgeDeletedCertificateRecords removes the ignores and notices of
// certificates that no longer exist, for deletion paths that do not remove
// them right away.
func purgeDeletedCertificateRecords(db *gorm.DB) error {
	live := db.Model(&model.Cert{}).Select("id")
	if err := db.Where("cert_id <> 0 AND cert_id NOT IN (?)", live).
		Delete(&model.CertAdvisoryIgnore{}).Error; err != nil {
		return err
	}
	return db.Where("cert_id <> 0 AND cert_id NOT IN (?)", live).
		Delete(&model.CertAdvisoryNotice{}).Error
}
