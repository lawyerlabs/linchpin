package database

import (
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func ActiveModuleWorkspaces(db *gorm.DB, module string) ([]string, error) {
	var ids []string
	err := db.Table("public.tenant_modules AS access").
		Joins("JOIN public.tenants AS firm ON firm.id = access.tenant_id").
		Where("access.module_id = ? AND access.enabled AND firm.is_active", module).
		Order("access.tenant_id").Pluck("access.tenant_id", &ids).Error
	return ids, err
}

func LockModuleJob(tx *gorm.DB, workspace, module, job string) (bool, error) {
	var locked bool
	err := tx.Raw("SELECT pg_try_advisory_xact_lock(hashtextextended(?, 0))",
		"module-job:"+workspace+":"+module+":"+job).Scan(&locked).Error
	return locked, err
}

func EnsureModuleJobActor(tx *gorm.DB, workspace, module string) (string, error) {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("linchpin:module-automation:"+workspace+":"+module)).String()
	email := id + "@automation.invalid"
	const disabledCredential = "disabled-automation"
	if err := tx.Table("public.users").Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
		"id": id, "email": email, "name": "Scheduled automation (" + module + ")", "password_hash": disabledCredential, "is_active": false,
	}).Error; err != nil {
		return "", err
	}
	// Refuse a colliding, reactivated, or provisioned human identity.
	var actor string
	err := tx.Table("public.users").Select("id").
		Where("id = ? AND email = ? AND password_hash = ? AND NOT is_active", id, email, disabledCredential).
		Where("NOT EXISTS (?)", tx.Table("public.tenant_users").Select("1").Where("user_id = ?", id)).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&actor).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", errors.New("module automation identity unavailable")
	}
	return actor, err
}
