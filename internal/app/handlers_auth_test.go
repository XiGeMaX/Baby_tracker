package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestRegisterEnforcesPasswordLength(t *testing.T) {
	application := newTestApp(t)
	tests := []struct {
		name       string
		username   string
		password   string
		wantStatus int
	}{
		{name: "below minimum", username: "short-password", password: "12345", wantStatus: http.StatusUnprocessableEntity},
		{name: "minimum", username: "minimum-password", password: "123456", wantStatus: http.StatusCreated},
		{name: "above maximum", username: "long-password", password: strings.Repeat("x", 129), wantStatus: http.StatusUnprocessableEntity},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{
				"username": test.username,
				"password": test.password,
				"nickname": test.username,
			})
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(string(body)))
			request.Header.Set("Content-Type", "application/json")
			response := performRequest(application, request, nil)
			if response.Code != test.wantStatus {
				t.Fatalf("register status = %d, want %d, body = %s",
					response.Code, test.wantStatus, response.Body.String())
			}
		})
	}
}

func TestRegisterEnforcesUsernameAndNicknameLength(t *testing.T) {
	application := newTestApp(t)
	tests := []struct {
		name     string
		username string
		nickname string
	}{
		{
			name:     "username too long",
			username: strings.Repeat("u", maxUsernameLength+1),
			nickname: "normal",
		},
		{
			name:     "nickname too long",
			username: "valid-user",
			nickname: strings.Repeat("n", maxNicknameLength+1),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{
				"username": test.username,
				"password": "123456",
				"nickname": test.nickname,
			})
			if err != nil {
				t.Fatal(err)
			}
			response := performJSONRequest(t, application, nil, http.MethodPost,
				"/api/auth/register", string(body))
			assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
		})
	}
}

func TestRegisterRateLimitStopsRepeatedHashing(t *testing.T) {
	application := newTestApp(t)
	for attempt := 1; attempt <= registrationMaxAttempts; attempt++ {
		response := performJSONRequest(t, application, nil, http.MethodPost, "/api/auth/register",
			`{"username":"register-`+strconv.Itoa(attempt)+`","password":"123456"}`)
		if response.Code != http.StatusCreated {
			t.Fatalf("registration %d status = %d, body = %s",
				attempt, response.Code, response.Body.String())
		}
	}

	blocked := performJSONRequest(t, application, nil, http.MethodPost, "/api/auth/register",
		`{"username":"register-blocked","password":"123456"}`)
	assertAPIError(t, blocked, http.StatusTooManyRequests, "RATE_LIMITED")
	if blocked.Header().Get("Retry-After") == "" {
		t.Fatal("rate-limited registration response is missing Retry-After")
	}
}

func TestSuccessfulLoginKeepsIPFailureWindow(t *testing.T) {
	application := newTestApp(t)
	for attempt := 1; attempt < loginMaxFailures; attempt++ {
		response := attemptLogin(t, application, "admin", "wrong-password")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("failed login %d status = %d, body = %s",
				attempt, response.Code, response.Body.String())
		}
	}
	if response := attemptLogin(t, application, "admin", "admin123"); response.Code != http.StatusOK {
		t.Fatalf("successful login status = %d, body = %s", response.Code, response.Body.String())
	}
	if response := attemptLogin(t, application, "admin", "wrong-password"); response.Code != http.StatusUnauthorized {
		t.Fatalf("fifth failed login status = %d, body = %s", response.Code, response.Body.String())
	}
	blocked := attemptLogin(t, application, "admin", "admin123")
	assertAPIError(t, blocked, http.StatusTooManyRequests, "RATE_LIMITED")
}

func TestLoginRateLimitDoesNotBlockSameUserFromAnotherIP(t *testing.T) {
	application := newTestApp(t)
	const attackerIP = "203.0.113.10:40000"
	const legitimateIP = "198.51.100.20:40001"

	for attempt := 1; attempt <= loginMaxFailures; attempt++ {
		response := attemptLoginFromAddress(t, application, attackerIP, "admin", "wrong-password")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("failed login %d status = %d, body = %s",
				attempt, response.Code, response.Body.String())
		}
	}
	attacker := attemptLoginFromAddress(t, application, attackerIP, "admin", "admin123")
	assertAPIError(t, attacker, http.StatusTooManyRequests, "RATE_LIMITED")

	legitimate := attemptLoginFromAddress(t, application, legitimateIP, "admin", "admin123")
	if legitimate.Code != http.StatusOK {
		t.Fatalf("legitimate login from another IP status = %d, body = %s",
			legitimate.Code, legitimate.Body.String())
	}
}

func TestPendingLoginDoesNotClearRateLimitFailures(t *testing.T) {
	application := newTestApp(t)
	if _, err := application.db.ExecContext(t.Context(), `
		INSERT INTO users (username, password_hash, nickname, role, status)
		VALUES ('pending-user', ?, '待审批', 'user', 'pending')`,
		hashPassword("pending-password")); err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt < loginMaxFailures; attempt++ {
		response := attemptLogin(t, application, "pending-user", "wrong-password")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("failed login %d status = %d, body = %s",
				attempt, response.Code, response.Body.String())
		}
	}
	pending := attemptLogin(t, application, "pending-user", "pending-password")
	assertAPIError(t, pending, http.StatusForbidden, "FORBIDDEN")

	if response := attemptLogin(t, application, "pending-user", "wrong-password"); response.Code != http.StatusUnauthorized {
		t.Fatalf("fifth failed login status = %d, body = %s", response.Code, response.Body.String())
	}
	assertAPIError(t, attemptLogin(t, application, "pending-user", "pending-password"),
		http.StatusTooManyRequests, "RATE_LIMITED")
}

func TestUnknownUserLoginUsesGenericUnauthorizedResponse(t *testing.T) {
	application := newTestApp(t)
	existing := attemptLogin(t, application, "admin", "wrong-password")
	missing := attemptLogin(t, application, "missing-user", "wrong-password")
	assertAPIError(t, existing, http.StatusUnauthorized, "UNAUTHORIZED")
	assertAPIError(t, missing, http.StatusUnauthorized, "UNAUTHORIZED")

	var existingPayload, missingPayload apiErrorEnvelope
	if err := json.Unmarshal(existing.Body.Bytes(), &existingPayload); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(missing.Body.Bytes(), &missingPayload); err != nil {
		t.Fatal(err)
	}
	if existingPayload.Error.Message != missingPayload.Error.Message {
		t.Fatalf("login errors differ: existing=%q missing=%q",
			existingPayload.Error.Message, missingPayload.Error.Message)
	}
}

func attemptLoginFromAddress(t *testing.T, application *App, remoteAddr, username, password string) *httptest.ResponseRecorder {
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
	request.RemoteAddr = remoteAddr
	return performRequest(application, request, nil)
}

func TestSetupAdminPasswordAcceptsSixCharacters(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	short := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/auth/setup-password",
		strings.NewReader(`{"password":"12345","confirm_password":"12345"}`)), cookie)
	if short.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short setup password status = %d, want %d", short.Code, http.StatusUnprocessableEntity)
	}

	valid := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/auth/setup-password",
		strings.NewReader(`{"password":"123456","confirm_password":"123456"}`)), cookie)
	if valid.Code != http.StatusOK {
		t.Fatalf("valid setup password status = %d, body = %s", valid.Code, valid.Body.String())
	}
	if response := attemptLogin(t, application, "admin", "123456"); response.Code != http.StatusOK {
		t.Fatalf("login with six-character password status = %d, body = %s",
			response.Code, response.Body.String())
	}
}
