package migrations

import (
	"context"
	"database/sql"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestApplyExecutesEmbeddedMigrationsInOrder(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS schema_migrations")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'schema_migrations' AND COLUMN_NAME = 'checksum'")).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	for _, name := range []string{"000001_apps.sql", "000002_webhook_tasks.sql", "000003_outbox_events.sql", "000004_webhook_deliveries.sql", "000005_webhook_delivery_attempts.sql", "000006_webhook_task_dedupe.sql", "000007_apps_status.sql", "000008_app_keys.sql", "000009_audit_logs.sql"} {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT checksum FROM schema_migrations WHERE name = ?")).WithArgs(name).WillReturnError(sql.ErrNoRows)
		mock.ExpectBegin()
		switch name {
		case "000001_apps.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS apps")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000002_webhook_tasks.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS webhook_tasks")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000003_outbox_events.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS outbox_events")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000004_webhook_deliveries.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS webhook_deliveries")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000005_webhook_delivery_attempts.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS webhook_delivery_attempts")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000006_webhook_task_dedupe.sql":
			mock.ExpectExec(regexp.QuoteMeta("ALTER TABLE webhook_tasks")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000007_apps_status.sql":
			mock.ExpectExec(regexp.QuoteMeta("ALTER TABLE apps")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000008_app_keys.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS app_keys")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000009_audit_logs.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS audit_logs")).WillReturnResult(sqlmock.NewResult(0, 0))
		}
		mock.ExpectExec(regexp.QuoteMeta("INSERT INTO schema_migrations (name, checksum, applied_at) VALUES (?, ?, NOW(6))")).WithArgs(name, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestApplySkipsAlreadyRecordedMigration(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS schema_migrations")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'schema_migrations' AND COLUMN_NAME = 'checksum'")).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT checksum FROM schema_migrations WHERE name = ?")).WithArgs("000001_apps.sql").WillReturnRows(sqlmock.NewRows([]string{"checksum"}).AddRow(migrationChecksum("CREATE TABLE IF NOT EXISTS apps (\n  id VARCHAR(64) PRIMARY KEY,\n  name VARCHAR(255) NOT NULL,\n  created_at DATETIME(6) NOT NULL,\n  updated_at DATETIME(6) NOT NULL\n);")))
	for _, name := range []string{"000002_webhook_tasks.sql", "000003_outbox_events.sql", "000004_webhook_deliveries.sql", "000005_webhook_delivery_attempts.sql", "000006_webhook_task_dedupe.sql", "000007_apps_status.sql", "000008_app_keys.sql", "000009_audit_logs.sql"} {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT checksum FROM schema_migrations WHERE name = ?")).WithArgs(name).WillReturnError(sql.ErrNoRows)
		mock.ExpectBegin()
		switch name {
		case "000002_webhook_tasks.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS webhook_tasks")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000003_outbox_events.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS outbox_events")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000004_webhook_deliveries.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS webhook_deliveries")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000005_webhook_delivery_attempts.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS webhook_delivery_attempts")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000006_webhook_task_dedupe.sql":
			mock.ExpectExec(regexp.QuoteMeta("ALTER TABLE webhook_tasks")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000007_apps_status.sql":
			mock.ExpectExec(regexp.QuoteMeta("ALTER TABLE apps")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000008_app_keys.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS app_keys")).WillReturnResult(sqlmock.NewResult(0, 0))
		case "000009_audit_logs.sql":
			mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE IF NOT EXISTS audit_logs")).WillReturnResult(sqlmock.NewResult(0, 0))
		}
		mock.ExpectExec(regexp.QuoteMeta("INSERT INTO schema_migrations (name, checksum, applied_at) VALUES (?, ?, NOW(6))")).WithArgs(name, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}
