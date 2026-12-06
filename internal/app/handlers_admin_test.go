package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func attemptLogin(t *testing.T, application *App, username, password string) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(string(payload)))
	request.Header.Set("Content-Type", "application/json")
	return performRequest(application, request, nil)
}

func TestUpdateUsernameAllowsAdminAndRejectsDuplicate(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	admin, err := application.queryOne(t.Context(), "SELECT id FROM users WHERE role = 'admin'")
	if err != nil {
		t.Fatal(err)
	}
	adminID := userID(admin)

	request := httptest.NewRequest(http.MethodPut, "/api/users/"+strconv.FormatInt(adminID, 10)+"/username",
		strings.NewReader(`{"username":"caregiver"}`))
	request.Header.Set("Content-Type", "application/json")
	response := performRequest(application, request, cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("rename admin status = %d, body = %s", response.Code, response.Body.String())
	}

	if response := attemptLogin(t, application, "caregiver", "admin123"); response.Code != http.StatusOK {
		t.Fatalf("login with renamed admin status = %d, body = %s", response.Code, response.Body.String())
	}

	if _, err := application.db.ExecContext(t.Context(),
		`INSERT INTO users (username, password_hash, nickname, role, status)
		 VALUES ('second-user', ?, '第二用户', 'user', 'approved')`,
		hashPassword("second-user-password")); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPut, "/api/users/"+strconv.FormatInt(adminID, 10)+"/username",
		strings.NewReader(`{"username":"second-user"}`))
	request.Header.Set("Content-Type", "application/json")
	response = performRequest(application, request, cookie)
	if response.Code != http.StatusConflict {
		t.Fatalf("duplicate rename status = %d, want %d, body = %s", response.Code, http.StatusConflict, response.Body.String())
	}
}

func TestResetPasswordAllowsAdminAccount(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	admin, err := application.queryOne(t.Context(), "SELECT id FROM users WHERE role = 'admin'")
	if err != nil {
		t.Fatal(err)
	}

	shortRequest := httptest.NewRequest(http.MethodPut, "/api/users/"+strconv.FormatInt(userID(admin), 10)+"/password",
		strings.NewReader(`{"password":"12345"}`))
	shortRequest.Header.Set("Content-Type", "application/json")
	shortResponse := performRequest(application, shortRequest, cookie)
	if shortResponse.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short password status = %d, want %d", shortResponse.Code, http.StatusUnprocessableEntity)
	}
	var shortPayload apiErrorEnvelope
	if err := json.Unmarshal(shortResponse.Body.Bytes(), &shortPayload); err != nil {
		t.Fatal(err)
	}
	if shortPayload.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("short password error code = %q, want VALIDATION_ERROR", shortPayload.Error.Code)
	}

	request := httptest.NewRequest(http.MethodPut, "/api/users/"+strconv.FormatInt(userID(admin), 10)+"/password",
		strings.NewReader(`{"password":"123456"}`))
	request.Header.Set("Content-Type", "application/json")
	response := performRequest(application, request, cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("reset admin password status = %d, body = %s", response.Code, response.Body.String())
	}

	if response := attemptLogin(t, application, "admin", "admin123"); response.Code != http.StatusUnauthorized {
		t.Fatalf("old password login status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
	if response := attemptLogin(t, application, "admin", "123456"); response.Code != http.StatusOK {
		t.Fatalf("new password login status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestUpdateSettingsAllowsApprovedUserToToggleLunarOnly(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	cookie := loginAsApprovedUser(t, application, "caregiver")

	lunarRequest := httptest.NewRequest(http.MethodPut, "/api/settings",
		strings.NewReader(`{"show_lunar":"1"}`))
	lunarRequest.Header.Set("Content-Type", "application/json")
	lunarResponse := performRequest(application, lunarRequest, cookie)
	if lunarResponse.Code != http.StatusOK {
		t.Fatalf("lunar preference status = %d, body = %s", lunarResponse.Code, lunarResponse.Body.String())
	}

	var showLunar string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT value FROM settings WHERE key = 'show_lunar'").Scan(&showLunar); err != nil {
		t.Fatal(err)
	}
	if showLunar != "1" {
		t.Fatalf("show_lunar = %q, want 1", showLunar)
	}

	adminRequest := httptest.NewRequest(http.MethodPut, "/api/settings",
		strings.NewReader(`{"feeds_per_day":"10"}`))
	adminRequest.Header.Set("Content-Type", "application/json")
	adminResponse := performRequest(application, adminRequest, cookie)
	if adminResponse.Code != http.StatusForbidden {
		t.Fatalf("admin-only settings status = %d, want %d, body = %s",
			adminResponse.Code, http.StatusForbidden, adminResponse.Body.String())
	}
}

func TestUpdateSettingsRejectsInvalidValueTypesBeforeWriting(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	for _, body := range []string{
		`{"show_lunar":2}`,
		`{"feeds_per_day":2.5}`,
	} {
		request := httptest.NewRequest(http.MethodPatch, "/api/settings", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := performRequest(application, request, cookie)
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid settings body %s status = %d, want %d, body = %s",
				body, response.Code, http.StatusUnprocessableEntity, response.Body.String())
		}
	}

	var showLunar, feedsPerDay string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT value FROM settings WHERE key = 'show_lunar'").Scan(&showLunar); err != nil {
		t.Fatal(err)
	}
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT value FROM settings WHERE key = 'feeds_per_day'").Scan(&feedsPerDay); err != nil {
		t.Fatal(err)
	}
	if showLunar != "0" || feedsPerDay != "8" {
		t.Fatalf("settings changed after invalid input: show_lunar=%q feeds_per_day=%q",
			showLunar, feedsPerDay)
	}
}
