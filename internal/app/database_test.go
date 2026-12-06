package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestBabyScopeMigrationPreservesLegacyRows(t *testing.T) {
	dataDir := t.TempDir()
	createUserDatabase(t, dataDir, "admin", hashPassword("admin123"))

	databasePath := filepath.Join(dataDir, "baby.db")
	legacy, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	statements := []string{
		`CREATE TABLE babies (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL DEFAULT '宝宝',
			gender TEXT NOT NULL DEFAULT 'male',
			birth_date TEXT NOT NULL,
			weight REAL NOT NULL DEFAULT 3.0,
			created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
		)`,
		`INSERT INTO babies (id, name, gender, birth_date, weight)
		 VALUES (7, '宝宝', 'male', '2025-01-01', 3.0)`,
		`CREATE TABLE records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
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
		)`,
		`INSERT INTO records (type, sub_type, amount, timestamp)
		 VALUES ('feed', 'formula', 60, '2025-01-01 09:00:00')`,
		`CREATE TABLE weight_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			weight REAL NOT NULL,
			recorded_date TEXT NOT NULL,
			note TEXT DEFAULT '',
			created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
		)`,
		`INSERT INTO weight_logs (weight, recorded_date, note)
		 VALUES (3.4, '2025-01-02', '出生体重')`,
		`CREATE TABLE vaccine_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			vaccine_name TEXT NOT NULL,
			dose_index INTEGER NOT NULL,
			vaccinated_date TEXT NOT NULL,
			note TEXT DEFAULT '',
			created_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
			UNIQUE(vaccine_name, dose_index)
		)`,
		`INSERT INTO vaccine_records
			(vaccine_name, dose_index, vaccinated_date, note, created_at)
		 VALUES ('乙肝疫苗', 1, '2025-01-01', '出生接种', '2025-01-01 10:00:00')`,
		`CREATE TABLE health_followup_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			label TEXT NOT NULL UNIQUE,
			completed_date TEXT NOT NULL,
			note TEXT DEFAULT '',
			created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
		)`,
		`INSERT INTO health_followup_records
			(label, completed_date, note)
		 VALUES ('1月龄', '2025-02-01', '社区检查')`,
	}
	for _, statement := range statements {
		if _, err := legacy.ExecContext(ctx, statement); err != nil {
			legacy.Close()
			t.Fatalf("prepare legacy database: %v", err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	webDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	application, err := New(ctx, Config{
		DataDir:              dataDir,
		WebDir:               webDir,
		SessionSecret:        "test-secret",
		InitialAdminPassword: "admin123",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("close app: %v", err)
		}
	})

	for _, test := range []struct {
		table string
		query string
	}{
		{"records", "SELECT baby_id FROM records"},
		{"weight_logs", "SELECT baby_id FROM weight_logs"},
	} {
		var migratedBabyID int64
		if err := application.db.QueryRowContext(ctx, test.query).Scan(&migratedBabyID); err != nil {
			t.Fatal(err)
		}
		if migratedBabyID != 7 {
			t.Fatalf("%s baby_id = %d, want earliest baby 7", test.table, migratedBabyID)
		}
	}

	var babyColor string
	if err := application.db.QueryRowContext(ctx,
		"SELECT color FROM babies WHERE id = 7").Scan(&babyColor); err != nil {
		t.Fatal(err)
	}
	if babyColor != defaultBabyColor {
		t.Fatalf("migrated baby color = %q, want %q", babyColor, defaultBabyColor)
	}

	var babyID int64
	var vaccineName, vaccinatedDate, vaccineNote string
	if err := application.db.QueryRowContext(ctx, `
		SELECT baby_id, vaccine_name, vaccinated_date, note
		FROM vaccine_records
	`).Scan(&babyID, &vaccineName, &vaccinatedDate, &vaccineNote); err != nil {
		t.Fatal(err)
	}
	if babyID != 7 || vaccineName != "乙肝疫苗" || vaccinatedDate != "2025-01-01" || vaccineNote != "出生接种" {
		t.Fatalf("migrated vaccine = (%d, %q, %q, %q)", babyID, vaccineName, vaccinatedDate, vaccineNote)
	}

	var healthBabyID int64
	var healthLabel, healthNote string
	if err := application.db.QueryRowContext(ctx, `
		SELECT baby_id, label, note FROM health_followup_records
	`).Scan(&healthBabyID, &healthLabel, &healthNote); err != nil {
		t.Fatal(err)
	}
	if healthBabyID != 7 || healthLabel != "1月龄" || healthNote != "社区检查" {
		t.Fatalf("migrated health followup = (%d, %q, %q)", healthBabyID, healthLabel, healthNote)
	}

	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO babies (name, gender, birth_date, weight)
		VALUES ('二宝', 'female', '2025-02-01', 3.2)
	`); err != nil {
		t.Fatal(err)
	}
	var secondBabyID int64
	if err := application.db.QueryRowContext(ctx,
		"SELECT id FROM babies WHERE name = '二宝'").Scan(&secondBabyID); err != nil {
		t.Fatal(err)
	}
	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO vaccine_records
			(baby_id, vaccine_name, dose_index, vaccinated_date, note)
		VALUES (?, '乙肝疫苗', 1, '2025-01-01', '')
	`, secondBabyID); err != nil {
		t.Fatalf("same dose for another baby should be allowed: %v", err)
	}
	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO vaccine_records
			(baby_id, vaccine_name, dose_index, vaccinated_date, note)
		VALUES (?, '乙肝疫苗', 1, '2025-01-02', '')
	`, int64(7)); err == nil {
		t.Fatal("duplicate dose for one baby should be rejected")
	}

	if err := application.markAdminPasswordInitialized(ctx); err != nil {
		t.Fatal(err)
	}
	login := attemptLogin(t, application, "admin", "admin123")
	if login.Code != http.StatusOK {
		t.Fatalf("first login status = %d, body = %s", login.Code, login.Body.String())
	}
	var loginPayload struct {
		ActiveBabyID int64 `json:"active_baby_id"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &loginPayload); err != nil {
		t.Fatal(err)
	}
	if loginPayload.ActiveBabyID != 7 {
		t.Fatalf("first login active baby = %d, want earliest baby 7", loginPayload.ActiveBabyID)
	}
}

func TestNewDatabaseDoesNotUsePublicDefaultAdminPassword(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(t.Context(), Config{
		DataDir:       dataDir,
		WebDir:        webDirForTest(t),
		SessionSecret: "test-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("close app: %v", err)
		}
	})

	var passwordHash string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT password_hash FROM users WHERE role = 'admin'").Scan(&passwordHash); err != nil {
		t.Fatal(err)
	}
	if checkPassword(passwordHash, "admin123") {
		t.Fatal("new database still uses the public default administrator password")
	}
	var initialized string
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT value FROM settings WHERE key = 'admin_password_initialized'`).Scan(&initialized); err != nil {
		t.Fatal(err)
	}
	if initialized != "0" {
		t.Fatalf("admin_password_initialized = %q, want 0", initialized)
	}
}

func TestInvalidBootstrapPasswordDoesNotCreateDatabase(t *testing.T) {
	dataDir := t.TempDir()
	_, err := New(t.Context(), Config{
		DataDir:              dataDir,
		WebDir:               webDirForTest(t),
		SessionSecret:        "test-secret",
		InitialAdminPassword: "short",
	})
	if err == nil {
		t.Fatal("expected invalid bootstrap password to fail")
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "baby.db")); !os.IsNotExist(statErr) {
		t.Fatalf("database was created after invalid bootstrap password: %v", statErr)
	}
}

func TestExistingPublicDefaultAdminPasswordIsRotated(t *testing.T) {
	dataDir := t.TempDir()
	createUserDatabase(t, dataDir, "admin", hashPassword("admin123"))
	application, err := New(t.Context(), Config{
		DataDir:              dataDir,
		WebDir:               webDirForTest(t),
		SessionSecret:        "test-secret",
		InitialAdminPassword: "rotated-admin-password",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("close app: %v", err)
		}
	})

	var passwordHash string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT password_hash FROM users WHERE username = 'admin'").Scan(&passwordHash); err != nil {
		t.Fatal(err)
	}
	if checkPassword(passwordHash, "admin123") {
		t.Fatal("existing database still accepts the public default administrator password")
	}
	if !checkPassword(passwordHash, "rotated-admin-password") {
		t.Fatal("existing administrator password was not replaced with the bootstrap password")
	}
	var initialized string
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT value FROM settings WHERE key = 'admin_password_initialized'`).Scan(&initialized); err != nil {
		t.Fatal(err)
	}
	if initialized != "0" {
		t.Fatalf("admin_password_initialized = %q, want 0", initialized)
	}
	if response := attemptLogin(t, application, "admin", "rotated-admin-password"); response.Code != http.StatusOK {
		t.Fatalf("login with rotated password status = %d, body = %s",
			response.Code, response.Body.String())
	}
}

func TestBootstrapAdminPasswordSetupSurvivesRestart(t *testing.T) {
	dataDir := t.TempDir()
	cfg := Config{
		DataDir:              dataDir,
		WebDir:               webDirForTest(t),
		SessionSecret:        "test-secret",
		InitialAdminPassword: "bootstrap-password",
	}
	application, err := New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}

	application, err = New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("close app: %v", err)
		}
	})

	var initialized string
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT value FROM settings WHERE key = 'admin_password_initialized'`).Scan(&initialized); err != nil {
		t.Fatal(err)
	}
	if initialized != "0" {
		t.Fatalf("admin_password_initialized after restart = %q, want 0", initialized)
	}

	login := attemptLogin(t, application, "admin", "bootstrap-password")
	if login.Code != http.StatusOK {
		t.Fatalf("bootstrap login status = %d, body = %s", login.Code, login.Body.String())
	}
	cookie := sessionCookieFromResponse(t, login, nil)
	response := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records/today", nil), cookie)
	assertAPIError(t, response, http.StatusForbidden, "PASSWORD_SETUP_REQUIRED")
}
