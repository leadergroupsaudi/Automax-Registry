package database

import (
	_ "embed"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

//go:embed sql/0001_registry_schema.sql
var migration0001 string

//go:embed sql/0002_thing_coordinates.sql
var migration0002 string

//go:embed sql/0003_dispatch_schema.sql
var migration0003 string

//go:embed sql/0004_unique_names.sql
var migration0004 string

//go:embed sql/0005_dispatch_master.sql
var migration0005 string

//go:embed sql/0006_dispatch_screen.sql
var migration0006 string

//go:embed sql/0007_incident_service_resource.sql
var migration0007 string

//go:embed sql/0008_resource_incident.sql
var migration0008 string

//go:embed sql/0009_caguar_device_sync.sql
var migration0009 string

//go:embed sql/0010_fire_station_alert.sql
var migration0010 string

//go:embed sql/0011_driver.sql
var migration0011 string

//go:embed sql/0012_dispatch_log.sql
var migration0012 string

//go:embed sql/0013_dispatch_log_actor.sql
var migration0013 string

//go:embed sql/0014_dispatch_log_station.sql
var migration0014 string

//go:embed sql/0015_resource_type_case.sql
var migration0015 string

//go:embed sql/0016_dispatch_log_user.sql
var migration0016 string

func Migrate(db *gorm.DB) error {
	if err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`).Error; err != nil {
		return fmt.Errorf("schema_migrations: %w", err)
	}

	migrations := []struct {
		version string
		sql     string
	}{
		{"0001_registry_schema", migration0001},
		{"0002_thing_coordinates", migration0002},
		{"0003_dispatch_schema", migration0003},
		{"0004_unique_names", migration0004},
		{"0005_dispatch_master", migration0005},
		{"0006_dispatch_screen", migration0006},
		{"0007_incident_service_resource", migration0007},
		{"0008_resource_incident", migration0008},
		{"0009_caguar_device_sync", migration0009},
		{"0010_fire_station_alert", migration0010},
		{"0011_driver", migration0011},
		{"0012_dispatch_log", migration0012},
		{"0013_dispatch_log_actor", migration0013},
		{"0014_dispatch_log_station", migration0014},
		{"0015_resource_type_case", migration0015},
		{"0016_dispatch_log_user", migration0016},
	}
	for _, m := range migrations {
		var applied int64
		if err := db.Raw(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&applied).Error; err != nil {
			return fmt.Errorf("check migration %s: %w", m.version, err)
		}
		if applied > 0 {
			continue
		}
		if err := applyMigration(db, m.version, m.sql); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(db *gorm.DB, version, script string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, stmt := range splitSQL(script) {
			if err := tx.Exec(stmt).Error; err != nil {
				return fmt.Errorf("migration %s: %w", version, err)
			}
		}
		if err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version).Error; err != nil {
			return fmt.Errorf("record migration %s: %w", version, err)
		}
		return nil
	})
}

// splitSQL splits a script on semicolons that are outside single-quoted strings.
func splitSQL(script string) []string {
	var stmts []string
	var b strings.Builder
	inSingle := false
	for i := 0; i < len(script); i++ {
		c := script[i]
		if c == '\'' {
			if inSingle && i+1 < len(script) && script[i+1] == '\'' {
				b.WriteByte(c)
				b.WriteByte(script[i+1])
				i++
				continue
			}
			inSingle = !inSingle
			b.WriteByte(c)
			continue
		}
		if c == ';' && !inSingle {
			if s := strings.TrimSpace(b.String()); s != "" && !onlyComments(s) {
				stmts = append(stmts, s)
			}
			b.Reset()
			continue
		}
		b.WriteByte(c)
	}
	if s := strings.TrimSpace(b.String()); s != "" && !onlyComments(s) {
		stmts = append(stmts, s)
	}
	return stmts
}

func onlyComments(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		return false
	}
	return true
}
