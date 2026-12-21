package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS babies (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL DEFAULT '宝宝',
    gender TEXT NOT NULL DEFAULT 'male',
    birth_date TEXT NOT NULL,
    weight REAL NOT NULL DEFAULT 3.0,
    color TEXT NOT NULL DEFAULT '#00e5a0',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS records (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    baby_id INTEGER NOT NULL DEFAULT 1,
    sync_group_id INTEGER NOT NULL DEFAULT 0,
    user_id INTEGER,
    type TEXT NOT NULL,
    sub_type TEXT NOT NULL,
    amount REAL,
    duration INTEGER,
    color TEXT,
    consistency TEXT,
    temperature REAL,
    note TEXT,
    timestamp TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS settings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    key TEXT NOT NULL UNIQUE,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    nickname TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'user',
    status TEXT NOT NULL DEFAULT 'pending',
    session_version INTEGER NOT NULL DEFAULT 1,
    is_primary_admin INTEGER NOT NULL DEFAULT 0,
    elder_mode INTEGER NOT NULL DEFAULT 0,
    elder_ui_scale INTEGER NOT NULL DEFAULT 100,
    elder_text_scale INTEGER NOT NULL DEFAULT 100,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS quick_buttons (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    type TEXT NOT NULL,
    sub_type TEXT NOT NULL,
    label TEXT NOT NULL,
    amount REAL DEFAULT 0,
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER,
    username TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT '',
    target_id INTEGER,
    detail TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS weight_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    baby_id INTEGER NOT NULL DEFAULT 1,
    weight REAL,
    height REAL,
    recorded_date TEXT NOT NULL,
    note TEXT DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    CHECK (weight IS NOT NULL OR height IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS vaccine_records (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    baby_id INTEGER NOT NULL DEFAULT 1,
    sync_group_id INTEGER NOT NULL DEFAULT 0,
    vaccine_name TEXT NOT NULL,
    dose_index INTEGER NOT NULL,
    vaccinated_date TEXT NOT NULL,
    note TEXT DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS vaccine_plan_overrides (
    baby_id INTEGER NOT NULL DEFAULT 1,
    vaccine_name TEXT NOT NULL,
    dose_index INTEGER NOT NULL,
    custom_due_date TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS vaccine_plan_deleted (
    baby_id INTEGER NOT NULL DEFAULT 1,
    vaccine_name TEXT NOT NULL,
    dose_index INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS vaccine_custom_plans (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    baby_id INTEGER NOT NULL DEFAULT 1,
    vaccine_name TEXT NOT NULL,
    dose_index INTEGER NOT NULL,
    due_date TEXT NOT NULL,
    note TEXT DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS health_followup_records (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    baby_id INTEGER NOT NULL DEFAULT 1,
    label TEXT NOT NULL,
    completed_date TEXT NOT NULL,
    note TEXT DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS health_followup_overrides (
    baby_id INTEGER NOT NULL DEFAULT 1,
    label TEXT NOT NULL,
    custom_due_date TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS countdown_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    baby_id INTEGER NOT NULL DEFAULT 1,
    title TEXT NOT NULL,
    target_date TEXT NOT NULL,
    note TEXT DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE TABLE IF NOT EXISTS idempotency_keys (
    actor TEXT NOT NULL,
    key TEXT NOT NULL,
    method TEXT NOT NULL,
    request_uri TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    state TEXT NOT NULL,
    response_status INTEGER,
    response_body BLOB,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    PRIMARY KEY (actor, key)
);
CREATE INDEX IF NOT EXISTS idx_records_type ON records(type);
CREATE INDEX IF NOT EXISTS idx_records_timestamp ON records(timestamp);
CREATE INDEX IF NOT EXISTS idx_records_user_id ON records(user_id);
CREATE INDEX IF NOT EXISTS idx_users_username ON users(username);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at);
CREATE INDEX IF NOT EXISTS idx_idempotency_expires ON idempotency_keys(expires_at);
`

func openDatabase(path string) (*sql.DB, error) {
	if err := ensureParentDir(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite: %w", err)
	}
	return db, nil
}

func ensureParentDir(path string) error {
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return nil
	}
	return mkdirAll(dir)
}

func (a *App) initDatabase(ctx context.Context, newDatabase bool) error {
	if _, err := a.db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if err := scrubLegacyIdempotencySecrets(ctx, a.db); err != nil {
		return err
	}
	for _, migration := range []struct {
		table  string
		column string
		def    string
	}{
		{"babies", "is_premature", "INTEGER DEFAULT 0"},
		{"babies", "color", "TEXT NOT NULL DEFAULT '#00e5a0'"},
		{"records", "food_unit", "TEXT DEFAULT ''"},
		{"quick_buttons", "food_unit", "TEXT DEFAULT ''"},
		{"weight_logs", "height", "REAL"},
		{"records", "baby_id", "INTEGER NOT NULL DEFAULT 1"},
		{"weight_logs", "baby_id", "INTEGER NOT NULL DEFAULT 1"},
		{"users", "session_version", "INTEGER NOT NULL DEFAULT 1"},
		{"users", "is_primary_admin", "INTEGER NOT NULL DEFAULT 0"},
		{"users", "elder_mode", "INTEGER NOT NULL DEFAULT 0"},
		{"users", "elder_ui_scale", "INTEGER NOT NULL DEFAULT 100"},
		{"users", "elder_text_scale", "INTEGER NOT NULL DEFAULT 100"},
		{"records", "sync_group_id", "INTEGER NOT NULL DEFAULT 0"},
		{"vaccine_records", "sync_group_id", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := ensureColumn(ctx, a.db, migration.table, migration.column, migration.def); err != nil {
			return err
		}
	}
	if err := normalizeStoredBabyColors(ctx, a.db); err != nil {
		return err
	}
	var babyCount int
	if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM babies").Scan(&babyCount); err != nil {
		return fmt.Errorf("count babies: %w", err)
	}
	if babyCount == 0 {
		_, err := a.db.ExecContext(ctx,
			"INSERT INTO babies (name, gender, birth_date, weight, color) VALUES ('宝宝', 'male', ?, 3.0, ?)",
			today().Format("2006-01-02"), defaultBabyColor,
		)
		if err != nil {
			return fmt.Errorf("insert default baby: %w", err)
		}
	}
	if err := ensureBabyScopedSchemas(ctx, a.db); err != nil {
		return err
	}
	if err := ensureGrowthLogSchema(ctx, a.db); err != nil {
		return err
	}
	if err := a.rewriteLegacyCheckTables(ctx); err != nil {
		return err
	}
	for _, migration := range []struct {
		table  string
		column string
		def    string
	}{
		{"records", "sync_group_id", "INTEGER NOT NULL DEFAULT 0"},
		{"vaccine_records", "sync_group_id", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := ensureColumn(ctx, a.db, migration.table, migration.column, migration.def); err != nil {
			return err
		}
	}
	if err := normalizeLegacyBabyOwnership(ctx, a.db); err != nil {
		return err
	}
	if err := ensureBabyScopedIndexes(ctx, a.db); err != nil {
		return err
	}

	defaultSettings := map[string]string{
		"custom_daily_target":   "",
		"feeds_per_day":         "8",
		"mcp_enabled":           "0",
		"mcp_permission_level":  "basic",
		"reminder_interval_min": "180",
		"show_lunar":            "0",
	}
	for key, value := range defaultSettings {
		if _, err := a.db.ExecContext(ctx, "INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)", key, value); err != nil {
			return fmt.Errorf("insert setting %s: %w", key, err)
		}
	}
	coeffs := `{"day0":60,"day1":60,"day2_3":80,"day4_7":100,"day8_14":120,"day15_28":135,"month1_3":150,"month4_6":150,"month4_6_cap":900,"month6_12_base":800,"month6_12_decay":30,"month6_12_min":600,"year1_plus":500}`
	if _, err := a.db.ExecContext(ctx, "INSERT OR IGNORE INTO settings (key, value) VALUES ('milk_coefficients', ?)", coeffs); err != nil {
		return fmt.Errorf("insert milk coefficients: %w", err)
	}

	var buttonCount int
	if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM quick_buttons").Scan(&buttonCount); err != nil {
		return fmt.Errorf("count quick buttons: %w", err)
	}
	if buttonCount == 0 {
		buttons := []struct {
			typ, sub, label string
			amount          float64
			order           int
		}{
			{"feed", "formula", "配方奶 60ml", 60, 1},
			{"feed", "formula", "配方奶 90ml", 90, 2},
			{"feed", "formula", "配方奶 120ml", 120, 3},
			{"feed", "breast_left", "母乳(左)", 0, 4},
			{"feed", "breast_right", "母乳(右)", 0, 5},
			{"feed", "water", "喂水", 10, 6},
			{"excrete", "urine", "排尿", 0, 7},
			{"excrete", "stool", "排便", 0, 8},
			{"excrete", "both", "尿+便", 0, 9},
			{"symptom", "vomit", "吐奶", 0, 10},
			{"symptom", "fever", "发热", 0, 11},
			{"symptom", "jaundice", "黄疸", 0, 12},
		}
		for _, button := range buttons {
			_, err := a.db.ExecContext(ctx,
				"INSERT INTO quick_buttons (type, sub_type, label, amount, sort_order) VALUES (?, ?, ?, ?, ?)",
				button.typ, button.sub, button.label, button.amount, button.order,
			)
			if err != nil {
				return fmt.Errorf("insert default quick button: %w", err)
			}
		}
	}

	var adminCount int
	if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role = 'admin'").Scan(&adminCount); err != nil {
		return fmt.Errorf("count admins: %w", err)
	}
	if adminCount == 0 {
		if newDatabase {
			initialPassword := a.cfg.InitialAdminPassword
			generatedPassword := initialPassword == ""
			if generatedPassword {
				initialPassword = randomToken(18)
			}
			if !isPasswordLengthValid(initialPassword) {
				return fmt.Errorf("initial administrator password must be between %d and %d characters",
					minPasswordLength, maxPasswordLength)
			}
			_, err := a.db.ExecContext(ctx,
				"INSERT INTO users (username, password_hash, nickname, role, status) VALUES ('admin', ?, '管理员', 'admin', 'approved')",
				hashPassword(initialPassword),
			)
			if err != nil {
				return fmt.Errorf("insert initial admin: %w", err)
			}
			if err := a.markAdminPasswordSetupRequired(ctx); err != nil {
				return fmt.Errorf("require initial administrator password setup: %w", err)
			}
			if generatedPassword {
				logger := a.logger
				if logger == nil {
					logger = slog.Default()
				}
				logger.Warn("initial administrator created; change this password after login",
					"username", "admin",
					"password", initialPassword,
				)
			}
		}
	} else if !newDatabase {
		if err := a.rotateLegacyDefaultAdminPasswords(ctx); err != nil {
			return err
		}
	}
	if err := ensurePrimaryAdmin(ctx, a.db); err != nil {
		return err
	}
	return nil
}

type sqlContextExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func ensurePrimaryAdmin(ctx context.Context, executor sqlContextExecutor) error {
	var primaryID int64
	err := executor.QueryRowContext(ctx, `
		SELECT id
		FROM users
		WHERE role = 'admin' AND is_primary_admin = 1
		ORDER BY id
		LIMIT 1`).Scan(&primaryID)
	if errors.Is(err, sql.ErrNoRows) {
		err = executor.QueryRowContext(ctx, `
			SELECT id
			FROM users
			WHERE role = 'admin'
			ORDER BY id
			LIMIT 1`).Scan(&primaryID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("select primary administrator: %w", err)
	}
	if _, err := executor.ExecContext(ctx, `
		UPDATE users
		SET is_primary_admin = CASE WHEN id = ? THEN 1 ELSE 0 END
		WHERE is_primary_admin != CASE WHEN id = ? THEN 1 ELSE 0 END`,
		primaryID, primaryID); err != nil {
		return fmt.Errorf("normalize primary administrator: %w", err)
	}
	return nil
}

func (a *App) rotateLegacyDefaultAdminPasswords(ctx context.Context) error {
	rows, err := a.db.QueryContext(ctx,
		"SELECT id, username, password_hash FROM users WHERE role = 'admin' ORDER BY id")
	if err != nil {
		return fmt.Errorf("inspect existing administrators: %w", err)
	}
	type legacyAdmin struct {
		id       int64
		username string
	}
	var legacyAdmins []legacyAdmin
	for rows.Next() {
		var (
			id           int64
			username     string
			passwordHash string
		)
		if err := rows.Scan(&id, &username, &passwordHash); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan existing administrator: %w", err)
		}
		if checkPassword(passwordHash, "admin123") {
			legacyAdmins = append(legacyAdmins, legacyAdmin{id: id, username: username})
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close existing administrators: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate existing administrators: %w", err)
	}
	if len(legacyAdmins) == 0 {
		_, err := a.queryOne(ctx,
			"SELECT value FROM settings WHERE key = 'admin_password_initialized'")
		if err == nil {
			return nil
		}
		if !isNoRows(err) {
			return fmt.Errorf("inspect administrator password setup state: %w", err)
		}
		if err := a.markAdminPasswordInitialized(ctx); err != nil {
			return fmt.Errorf("mark migrated admin password initialized: %w", err)
		}
		return nil
	}

	logger := a.logger
	if logger == nil {
		logger = slog.Default()
	}
	for _, admin := range legacyAdmins {
		initialPassword := a.cfg.InitialAdminPassword
		generatedPassword := initialPassword == ""
		if generatedPassword {
			initialPassword = randomToken(18)
		}
		if !isPasswordLengthValid(initialPassword) {
			return fmt.Errorf("initial administrator password must be between %d and %d characters",
				minPasswordLength, maxPasswordLength)
		}
		if _, err := a.db.ExecContext(ctx, `
			UPDATE users
			SET password_hash = ?, session_version = session_version + 1
			WHERE id = ?`,
			hashPassword(initialPassword), admin.id,
		); err != nil {
			return fmt.Errorf("rotate legacy administrator password: %w", err)
		}
		if generatedPassword {
			logger.Warn("public default administrator password automatically rotated; set a new password after login",
				"username", admin.username,
				"password", initialPassword,
			)
		}
	}
	if err := a.markAdminPasswordSetupRequired(ctx); err != nil {
		return fmt.Errorf("require administrator password setup: %w", err)
	}
	return nil
}

func normalizeStoredBabyColors(ctx context.Context, db *sql.DB) error {
	type babyColorRow struct {
		id    int64
		color string
	}
	rows, err := db.QueryContext(ctx, "SELECT id, COALESCE(color, '') FROM babies")
	if err != nil {
		return fmt.Errorf("inspect baby colors: %w", err)
	}
	updates := make([]babyColorRow, 0)
	for rows.Next() {
		var row babyColorRow
		if err := rows.Scan(&row.id, &row.color); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan baby color: %w", err)
		}
		normalized, normalizeErr := normalizeBabyColor(row.color)
		if normalizeErr != nil || normalized != row.color {
			row.color = normalized
			if normalizeErr != nil {
				row.color = defaultBabyColor
			}
			updates = append(updates, row)
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close baby colors: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate baby colors: %w", err)
	}
	for _, row := range updates {
		if _, err := db.ExecContext(ctx, "UPDATE babies SET color = ? WHERE id = ?", row.color, row.id); err != nil {
			return fmt.Errorf("normalize baby color %d: %w", row.id, err)
		}
	}
	return nil
}

func ensureColumn(ctx context.Context, db *sql.DB, table, column, definition string) error {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			return fmt.Errorf("scan %s columns: %w", table, err)
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate %s columns: %w", table, err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition)); err != nil {
		return fmt.Errorf("add %s.%s: %w", table, column, err)
	}
	return nil
}

func ensureGrowthLogSchema(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(weight_logs)")
	if err != nil {
		return fmt.Errorf("inspect weight_logs columns: %w", err)
	}
	weightNullable := true
	hasHeight := false
	for rows.Next() {
		var (
			cid          int
			name, typ    string
			notNull, pk  int
			defaultValue any
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan weight_logs columns: %w", err)
		}
		switch name {
		case "weight":
			weightNullable = notNull == 0
		case "height":
			hasHeight = true
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close weight_logs columns: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate weight_logs columns: %w", err)
	}
	if weightNullable && hasHeight {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin growth log migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "ALTER TABLE weight_logs RENAME TO _weight_logs_legacy"); err != nil {
		return fmt.Errorf("rename legacy weight logs: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE weight_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL DEFAULT 1,
		weight REAL,
		height REAL,
		recorded_date TEXT NOT NULL,
		note TEXT DEFAULT '',
		created_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
		CHECK (weight IS NOT NULL OR height IS NOT NULL)
	)`); err != nil {
		return fmt.Errorf("create growth log table: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO weight_logs
		(id, baby_id, weight, height, recorded_date, note, created_at)
		SELECT id, baby_id, weight, height, recorded_date, note, created_at
		FROM _weight_logs_legacy`); err != nil {
		return fmt.Errorf("copy legacy weight logs: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DROP TABLE _weight_logs_legacy"); err != nil {
		return fmt.Errorf("drop legacy weight logs: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit growth log migration: %w", err)
	}
	if _, err := db.ExecContext(ctx,
		"CREATE INDEX IF NOT EXISTS idx_weight_logs_recorded_date ON weight_logs(recorded_date, id)"); err != nil {
		return fmt.Errorf("index growth logs: %w", err)
	}
	return nil
}

func ensureBabyScopedSchemas(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin baby scope migration: %w", err)
	}
	defer tx.Rollback()

	for _, table := range []string{
		"vaccine_records",
		"vaccine_plan_overrides",
		"vaccine_plan_deleted",
		"vaccine_custom_plans",
		"health_followup_records",
		"health_followup_overrides",
		"countdown_events",
	} {
		needsRebuild, err := babyScopedTableNeedsRebuild(ctx, tx, table)
		if err != nil {
			return err
		}
		if !needsRebuild {
			continue
		}
		if err := rebuildBabyScopedTable(ctx, tx, table); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit baby scope migration: %w", err)
	}
	return nil
}

func babyScopedTableNeedsRebuild(ctx context.Context, tx *sql.Tx, table string) (bool, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()
	hasBabyID := false
	for rows.Next() {
		var (
			cid                 int
			name, columnType    string
			notNull, primaryKey int
			defaultValue        any
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, fmt.Errorf("scan %s columns: %w", table, err)
		}
		if name == "baby_id" {
			hasBabyID = true
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate %s columns: %w", table, err)
	}
	if !hasBabyID {
		return true, nil
	}
	return hasLegacyGlobalUniqueConstraint(ctx, tx, table)
}

func hasLegacyGlobalUniqueConstraint(ctx context.Context, tx *sql.Tx, table string) (bool, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA index_list("+table+")")
	if err != nil {
		return false, fmt.Errorf("inspect %s indexes: %w", table, err)
	}
	defer rows.Close()

	indexNames := make([]string, 0)
	for rows.Next() {
		var (
			sequence int
			name     string
			unique   int
			origin   string
			partial  int
		)
		if err := rows.Scan(&sequence, &name, &unique, &origin, &partial); err != nil {
			return false, fmt.Errorf("scan %s indexes: %w", table, err)
		}
		if unique == 1 && origin != "pk" {
			indexNames = append(indexNames, name)
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate %s indexes: %w", table, err)
	}

	for _, indexName := range indexNames {
		indexRows, err := tx.QueryContext(ctx, "PRAGMA index_info("+indexName+")")
		if err != nil {
			return false, fmt.Errorf("inspect %s index %s: %w", table, indexName, err)
		}
		columns := make([]string, 0, 3)
		for indexRows.Next() {
			var (
				sequence int
				cid      int
				name     string
			)
			if err := indexRows.Scan(&sequence, &cid, &name); err != nil {
				_ = indexRows.Close()
				return false, fmt.Errorf("scan %s index %s: %w", table, indexName, err)
			}
			columns = append(columns, name)
		}
		if err := indexRows.Close(); err != nil {
			return false, fmt.Errorf("close %s index %s: %w", table, indexName, err)
		}
		if err := indexRows.Err(); err != nil {
			return false, fmt.Errorf("iterate %s index %s: %w", table, indexName, err)
		}
		if len(columns) == 0 || columns[0] != "baby_id" {
			return true, nil
		}
	}
	return false, nil
}

func rebuildBabyScopedTable(ctx context.Context, tx *sql.Tx, table string) error {
	legacyTable := "_baby_scope_legacy_" + table
	if _, err := tx.ExecContext(ctx, "DROP TABLE IF EXISTS "+legacyTable); err != nil {
		return fmt.Errorf("clear %s migration table: %w", table, err)
	}
	if _, err := tx.ExecContext(ctx, "ALTER TABLE "+table+" RENAME TO "+legacyTable); err != nil {
		return fmt.Errorf("rename %s for migration: %w", table, err)
	}

	hasBabyID, err := tableHasColumn(ctx, tx, legacyTable, "baby_id")
	if err != nil {
		return err
	}
	babyExpression := "1"
	if hasBabyID {
		babyExpression = "COALESCE(baby_id, 1)"
	}

	createSQL, copySQL, err := babyScopedTableMigrationSQL(table, legacyTable, babyExpression)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, createSQL); err != nil {
		return fmt.Errorf("create baby-scoped %s table: %w", table, err)
	}
	if _, err := tx.ExecContext(ctx, copySQL); err != nil {
		return fmt.Errorf("copy baby-scoped %s data: %w", table, err)
	}
	if _, err := tx.ExecContext(ctx, "DROP TABLE "+legacyTable); err != nil {
		return fmt.Errorf("drop legacy %s table: %w", table, err)
	}
	return nil
}

func tableHasColumn(ctx context.Context, tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid                 int
			name, columnType    string
			notNull, primaryKey int
			defaultValue        any
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, fmt.Errorf("scan %s columns: %w", table, err)
		}
		if name == column {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate %s columns: %w", table, err)
	}
	return false, nil
}

func babyScopedTableMigrationSQL(table, legacyTable, babyExpression string) (string, string, error) {
	switch table {
	case "vaccine_records":
		return `CREATE TABLE vaccine_records (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				baby_id INTEGER NOT NULL DEFAULT 1,
				vaccine_name TEXT NOT NULL,
				dose_index INTEGER NOT NULL,
				vaccinated_date TEXT NOT NULL,
				note TEXT DEFAULT '',
				created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
			)`,
			`INSERT INTO vaccine_records
				(id, baby_id, vaccine_name, dose_index, vaccinated_date, note, created_at)
				SELECT id, ` + babyExpression + `, vaccine_name, dose_index, vaccinated_date, note, created_at
				FROM ` + legacyTable, nil
	case "vaccine_plan_overrides":
		return `CREATE TABLE vaccine_plan_overrides (
				baby_id INTEGER NOT NULL DEFAULT 1,
				vaccine_name TEXT NOT NULL,
				dose_index INTEGER NOT NULL,
				custom_due_date TEXT NOT NULL
			)`,
			`INSERT INTO vaccine_plan_overrides
				(baby_id, vaccine_name, dose_index, custom_due_date)
				SELECT ` + babyExpression + `, vaccine_name, dose_index, custom_due_date
				FROM ` + legacyTable, nil
	case "vaccine_plan_deleted":
		return `CREATE TABLE vaccine_plan_deleted (
				baby_id INTEGER NOT NULL DEFAULT 1,
				vaccine_name TEXT NOT NULL,
				dose_index INTEGER NOT NULL
			)`,
			`INSERT INTO vaccine_plan_deleted
				(baby_id, vaccine_name, dose_index)
				SELECT ` + babyExpression + `, vaccine_name, dose_index
				FROM ` + legacyTable, nil
	case "vaccine_custom_plans":
		return `CREATE TABLE vaccine_custom_plans (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				baby_id INTEGER NOT NULL DEFAULT 1,
				vaccine_name TEXT NOT NULL,
				dose_index INTEGER NOT NULL,
				due_date TEXT NOT NULL,
				note TEXT DEFAULT '',
				created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
			)`,
			`INSERT INTO vaccine_custom_plans
				(id, baby_id, vaccine_name, dose_index, due_date, note, created_at)
				SELECT id, ` + babyExpression + `, vaccine_name, dose_index, due_date, note, created_at
				FROM ` + legacyTable, nil
	case "health_followup_records":
		return `CREATE TABLE health_followup_records (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				baby_id INTEGER NOT NULL DEFAULT 1,
				label TEXT NOT NULL,
				completed_date TEXT NOT NULL,
				note TEXT DEFAULT '',
				created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
			)`,
			`INSERT INTO health_followup_records
				(id, baby_id, label, completed_date, note, created_at)
				SELECT id, ` + babyExpression + `, label, completed_date, note, created_at
				FROM ` + legacyTable, nil
	case "health_followup_overrides":
		return `CREATE TABLE health_followup_overrides (
				baby_id INTEGER NOT NULL DEFAULT 1,
				label TEXT NOT NULL,
				custom_due_date TEXT NOT NULL
			)`,
			`INSERT INTO health_followup_overrides
				(baby_id, label, custom_due_date)
				SELECT ` + babyExpression + `, label, custom_due_date
				FROM ` + legacyTable, nil
	case "countdown_events":
		return `CREATE TABLE countdown_events (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				baby_id INTEGER NOT NULL DEFAULT 1,
				title TEXT NOT NULL,
				target_date TEXT NOT NULL,
				note TEXT DEFAULT '',
				created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
			)`,
			`INSERT INTO countdown_events
				(id, baby_id, title, target_date, note, created_at)
				SELECT id, ` + babyExpression + `, title, target_date, note, created_at
				FROM ` + legacyTable, nil
	default:
		return "", "", fmt.Errorf("unsupported baby-scope migration table %q", table)
	}
}

func ensureBabyScopedIndexes(ctx context.Context, db *sql.DB) error {
	for _, statement := range []string{
		`CREATE INDEX IF NOT EXISTS idx_records_baby_id
			ON records(baby_id)`,
		`CREATE INDEX IF NOT EXISTS idx_records_baby_timestamp
			ON records(baby_id, timestamp)`,
		`CREATE INDEX IF NOT EXISTS idx_records_sync_group
			ON records(sync_group_id)`,
		`CREATE INDEX IF NOT EXISTS idx_weight_logs_baby_date
			ON weight_logs(baby_id, recorded_date, id)`,
		`CREATE INDEX IF NOT EXISTS idx_vaccine_records_sync_group
			ON vaccine_records(sync_group_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_vaccine_records_baby_dose
			ON vaccine_records(baby_id, vaccine_name, dose_index)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_vaccine_overrides_baby_dose
			ON vaccine_plan_overrides(baby_id, vaccine_name, dose_index)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_vaccine_deleted_baby_dose
			ON vaccine_plan_deleted(baby_id, vaccine_name, dose_index)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_vaccine_custom_baby_dose
			ON vaccine_custom_plans(baby_id, vaccine_name, dose_index)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_health_records_baby_label
			ON health_followup_records(baby_id, label)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_health_overrides_baby_label
			ON health_followup_overrides(baby_id, label)`,
		`CREATE INDEX IF NOT EXISTS idx_countdown_events_baby_date
			ON countdown_events(baby_id, target_date, id)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("create baby-scoped index: %w", err)
		}
	}
	return nil
}

func normalizeLegacyBabyOwnership(ctx context.Context, db *sql.DB) error {
	var firstBabyID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM babies ORDER BY id LIMIT 1").Scan(&firstBabyID); err != nil {
		return fmt.Errorf("find default baby for legacy ownership: %w", err)
	}
	for _, table := range babyScopedBackupTables {
		statement := fmt.Sprintf(`
			UPDATE %s
			SET baby_id = ?
			WHERE baby_id IS NULL
			   OR NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = %s.baby_id)`, table, table)
		if _, err := db.ExecContext(ctx, statement, firstBabyID); err != nil {
			return fmt.Errorf("normalize %s baby ownership: %w", table, err)
		}
	}
	return nil
}

func (a *App) rewriteLegacyCheckTables(ctx context.Context) error {
	var recordsSchema string
	err := a.db.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type='table' AND name='records'").Scan(&recordsSchema)
	if err == nil && strings.Contains(recordsSchema, "CHECK") {
		tx, txErr := a.db.BeginTx(ctx, nil)
		if txErr != nil {
			return txErr
		}
		if _, txErr = tx.ExecContext(ctx, "ALTER TABLE records RENAME TO _records_old"); txErr == nil {
			_, txErr = tx.ExecContext(ctx, `CREATE TABLE records (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				baby_id INTEGER NOT NULL DEFAULT 1,
				sync_group_id INTEGER NOT NULL DEFAULT 0,
				user_id INTEGER,
				type TEXT NOT NULL,
				sub_type TEXT NOT NULL,
				amount REAL,
				duration INTEGER,
				color TEXT,
				consistency TEXT,
				temperature REAL,
				note TEXT,
				timestamp TEXT NOT NULL,
				food_unit TEXT DEFAULT '',
				created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
			)`)
		}
		if txErr == nil {
			_, txErr = tx.ExecContext(ctx, `INSERT INTO records
				(id,baby_id,sync_group_id,user_id,type,sub_type,amount,duration,color,consistency,temperature,note,timestamp,food_unit,created_at)
				SELECT id,baby_id,sync_group_id,user_id,type,sub_type,amount,duration,color,consistency,temperature,note,timestamp,food_unit,created_at
				FROM _records_old`)
		}
		if txErr == nil {
			_, txErr = tx.ExecContext(ctx, "DROP TABLE _records_old")
		}
		if txErr != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migrate records table: %w", txErr)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit records migration: %w", err)
		}
	}
	return nil
}

func (a *App) queryMaps(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		item := make(map[string]any, len(columns))
		for i, column := range columns {
			value := values[i]
			if raw, ok := value.([]byte); ok {
				value = string(raw)
			}
			item[column] = value
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (a *App) queryOne(ctx context.Context, query string, args ...any) (map[string]any, error) {
	rows, err := a.queryMaps(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, sql.ErrNoRows
	}
	return rows[0], nil
}

func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
