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

func TestInitialAdministratorIsOnlyPrimaryAdmin(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)

	var primaryAdmins, admins int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN is_primary_admin = 1 THEN 1 ELSE 0 END), 0)
		FROM users WHERE role = 'admin'`).Scan(&admins, &primaryAdmins); err != nil {
		t.Fatal(err)
	}
	if admins != 1 || primaryAdmins != 1 {
		t.Fatalf("initial admins = %d, primary admins = %d, want 1 and 1", admins, primaryAdmins)
	}
}

func TestPrimaryAdminCanPromoteAndDemoteRegularAdmin(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	primaryCookie := loginAsAdmin(t, application)
	memberCookie := loginAsApprovedUser(t, application, "caregiver")
	member, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'caregiver'")
	if err != nil {
		t.Fatal(err)
	}
	memberID := userID(member)

	promote := performJSONRequest(t, application, primaryCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(memberID, 10), `{"role":"admin"}`)
	if promote.Code != http.StatusOK {
		t.Fatalf("promote status = %d, body = %s", promote.Code, promote.Body.String())
	}

	var role string
	var isPrimary int
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT role, is_primary_admin FROM users WHERE id = ?", memberID).
		Scan(&role, &isPrimary); err != nil {
		t.Fatal(err)
	}
	if role != "admin" || isPrimary != 0 {
		t.Fatalf("promoted role = %q, is_primary = %d, want admin and 0", role, isPrimary)
	}

	users := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/users", nil), memberCookie)
	if users.Code != http.StatusOK {
		t.Fatalf("promoted admin user list status = %d, body = %s", users.Code, users.Body.String())
	}
	adminPage := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/admin", nil), memberCookie)
	if adminPage.Code != http.StatusOK || !strings.Contains(adminPage.Body.String(), `data-primary-admin="false"`) {
		t.Fatalf("promoted admin page status = %d, body = %s", adminPage.Code, adminPage.Body.String())
	}

	demote := performJSONRequest(t, application, primaryCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(memberID, 10), `{"role":"user"}`)
	if demote.Code != http.StatusOK {
		t.Fatalf("demote status = %d, body = %s", demote.Code, demote.Body.String())
	}
	usersAfterDemotion := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/users", nil), memberCookie)
	assertAPIError(t, usersAfterDemotion, http.StatusForbidden, "FORBIDDEN")
}

func TestRegularAdminCannotChangeMemberRoles(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	primaryCookie := loginAsAdmin(t, application)
	regularCookie := loginAsApprovedUser(t, application, "regular-admin")
	loginAsApprovedUser(t, application, "member")

	regular, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'regular-admin'")
	if err != nil {
		t.Fatal(err)
	}
	member, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'member'")
	if err != nil {
		t.Fatal(err)
	}
	promoteRegular := performJSONRequest(t, application, primaryCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(regular), 10), `{"role":"admin"}`)
	if promoteRegular.Code != http.StatusOK {
		t.Fatalf("promote regular admin status = %d, body = %s",
			promoteRegular.Code, promoteRegular.Body.String())
	}

	promoteMember := performJSONRequest(t, application, regularCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(member), 10), `{"role":"admin"}`)
	assertAPIError(t, promoteMember, http.StatusForbidden, "FORBIDDEN")

	demoteSelf := performJSONRequest(t, application, regularCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(regular), 10), `{"role":"user"}`)
	assertAPIError(t, demoteSelf, http.StatusForbidden, "FORBIDDEN")

	var role string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT role FROM users WHERE id = ?", userID(member)).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != "user" {
		t.Fatalf("member role after rejected promotion = %q, want user", role)
	}
}

func TestRegularAdminCannotResetAnotherAdministratorsPassword(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	primaryCookie := loginAsAdmin(t, application)
	regularCookie := loginAsApprovedUser(t, application, "regular-admin")
	secondCookie := loginAsApprovedUser(t, application, "second-admin")
	loginAsApprovedUser(t, application, "member")

	regular, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'regular-admin'")
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'second-admin'")
	if err != nil {
		t.Fatal(err)
	}
	member, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'member'")
	if err != nil {
		t.Fatal(err)
	}
	primary, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'admin'")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{userID(regular), userID(second)} {
		promote := performJSONRequest(t, application, primaryCookie, http.MethodPatch,
			"/api/users/"+strconv.FormatInt(id, 10), `{"role":"admin"}`)
		if promote.Code != http.StatusOK {
			t.Fatalf("promote user %d status = %d, body = %s", id, promote.Code, promote.Body.String())
		}
	}

	for _, targetID := range []int64{userID(primary), userID(second)} {
		reset := performJSONRequest(t, application, regularCookie, http.MethodPut,
			"/api/users/"+strconv.FormatInt(targetID, 10)+"/password",
			`{"password":"takeover-password"}`)
		assertAPIError(t, reset, http.StatusForbidden, "FORBIDDEN")
	}

	resetMember := performJSONRequest(t, application, regularCookie, http.MethodPut,
		"/api/users/"+strconv.FormatInt(userID(member), 10)+"/password",
		`{"password":"member-password"}`)
	if resetMember.Code != http.StatusOK {
		t.Fatalf("regular admin reset member password status = %d, body = %s",
			resetMember.Code, resetMember.Body.String())
	}
	resetSecond := performJSONRequest(t, application, secondCookie, http.MethodPut,
		"/api/users/"+strconv.FormatInt(userID(second), 10)+"/password",
		`{"password":"own-password"}`)
	if resetSecond.Code != http.StatusOK {
		t.Fatalf("regular admin reset own password status = %d, body = %s",
			resetSecond.Code, resetSecond.Body.String())
	}
}

func TestPrimaryAdminCannotBeDemotedOrSuspended(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	admin, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'admin'")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/users/" + strconv.FormatInt(userID(admin), 10)

	demote := performJSONRequest(t, application, cookie, http.MethodPatch, path, `{"role":"user"}`)
	assertAPIError(t, demote, http.StatusConflict, "CONFLICT")

	suspend := performJSONRequest(t, application, cookie, http.MethodPatch, path, `{"status":"rejected"}`)
	assertAPIError(t, suspend, http.StatusConflict, "CONFLICT")

	var role, status string
	var isPrimary int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT role, status, is_primary_admin FROM users WHERE id = ?`, userID(admin)).
		Scan(&role, &status, &isPrimary); err != nil {
		t.Fatal(err)
	}
	if role != "admin" || status != "approved" || isPrimary != 1 {
		t.Fatalf("primary state = role:%q status:%q primary:%d", role, status, isPrimary)
	}
}

func TestElderModePersistsPerAccountAndRendersOnThatUsersPages(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	adminCookie := loginAsAdmin(t, application)
	memberCookie := loginAsApprovedUser(t, application, "elder-member")
	member, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'elder-member'")
	if err != nil {
		t.Fatal(err)
	}

	update := performJSONRequest(t, application, adminCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(member), 10),
		`{"elder_mode":true,"elder_ui_scale":120,"elder_text_scale":165}`)
	if update.Code != http.StatusOK {
		t.Fatalf("enable elder mode status = %d, body = %s", update.Code, update.Body.String())
	}

	var elderMode, uiScale, textScale int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT elder_mode, elder_ui_scale, elder_text_scale
		FROM users WHERE id = ?`, userID(member)).Scan(&elderMode, &uiScale, &textScale); err != nil {
		t.Fatal(err)
	}
	if elderMode != 1 || uiScale != 120 || textScale != 165 {
		t.Fatalf("stored elder settings = %d/%d/%d, want 1/120/165", elderMode, uiScale, textScale)
	}

	list := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/users", nil), adminCookie)
	if list.Code != http.StatusOK {
		t.Fatalf("load users status = %d, body = %s", list.Code, list.Body.String())
	}
	var payload struct {
		Data []userDTO `json:"data"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	var memberDTO userDTO
	for _, item := range payload.Data {
		if item.ID == userID(member) {
			memberDTO = item
			break
		}
	}
	if !memberDTO.ElderMode || memberDTO.ElderUIScale != 120 || memberDTO.ElderTextScale != 165 {
		t.Fatalf("member elder DTO = %+v", memberDTO)
	}

	memberPage := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/", nil), memberCookie)
	body := memberPage.Body.String()
	if memberPage.Code != http.StatusOK ||
		!strings.Contains(body, `data-elder-mode="1"`) ||
		!strings.Contains(body, `--elder-ui-scale: 1.20`) ||
		!strings.Contains(body, `--elder-text-scale: 1.65`) {
		t.Fatalf("member page did not render elder settings: status=%d body=%s", memberPage.Code, body)
	}

	adminPage := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/", nil), adminCookie)
	if !strings.Contains(adminPage.Body.String(), `data-elder-mode="0"`) {
		t.Fatalf("admin page unexpectedly enabled elder mode: %s", adminPage.Body.String())
	}

	disable := performJSONRequest(t, application, adminCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(member), 10),
		`{"elder_mode":false,"elder_ui_scale":120,"elder_text_scale":165}`)
	if disable.Code != http.StatusOK {
		t.Fatalf("disable elder mode status = %d, body = %s", disable.Code, disable.Body.String())
	}
	disabledPage := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/", nil), memberCookie).Body.String()
	if !strings.Contains(disabledPage, `data-elder-mode="0"`) ||
		!strings.Contains(disabledPage, `--elder-ui-scale: 1.00`) ||
		!strings.Contains(disabledPage, `--elder-text-scale: 1.00`) {
		t.Fatalf("disabled elder mode still changed page scale: %s", disabledPage)
	}
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT elder_ui_scale, elder_text_scale FROM users WHERE id = ?`,
		userID(member)).Scan(&uiScale, &textScale); err != nil {
		t.Fatal(err)
	}
	if uiScale != 120 || textScale != 165 {
		t.Fatalf("disabled elder settings = %d/%d, want saved 120/165", uiScale, textScale)
	}

	reenable := performJSONRequest(t, application, adminCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(member), 10), `{"elder_mode":true}`)
	if reenable.Code != http.StatusOK {
		t.Fatalf("re-enable elder mode status = %d, body = %s", reenable.Code, reenable.Body.String())
	}
	reenabledPage := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/", nil), memberCookie).Body.String()
	if !strings.Contains(reenabledPage, `data-elder-mode="1"`) ||
		!strings.Contains(reenabledPage, `--elder-ui-scale: 1.20`) ||
		!strings.Contains(reenabledPage, `--elder-text-scale: 1.65`) {
		t.Fatalf("re-enabled elder mode did not restore saved scale: %s", reenabledPage)
	}

	memberUpdate := performJSONRequest(t, application, memberCookie, http.MethodPatch,
		"/api/users/"+strconv.FormatInt(userID(member), 10), `{"elder_mode":false}`)
	assertAPIError(t, memberUpdate, http.StatusForbidden, "FORBIDDEN")
}

func TestElderModeRejectsInvalidScaleRanges(t *testing.T) {
	t.Parallel()
	application := newTestApp(t)
	adminCookie := loginAsAdmin(t, application)
	memberCookie := loginAsApprovedUser(t, application, "elder-validation")
	member, err := application.queryOne(t.Context(),
		"SELECT id FROM users WHERE username = 'elder-validation'")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/users/" + strconv.FormatInt(userID(member), 10)

	tests := []struct {
		name string
		body string
	}{
		{name: "ui below minimum", body: `{"elder_ui_scale":95}`},
		{name: "ui above maximum", body: `{"elder_ui_scale":141}`},
		{name: "text below minimum", body: `{"elder_text_scale":95}`},
		{name: "text above maximum", body: `{"elder_text_scale":201}`},
		{name: "null mode", body: `{"elder_mode":null}`},
		{name: "null ui scale", body: `{"elder_ui_scale":null}`},
		{name: "null text scale", body: `{"elder_text_scale":null}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performJSONRequest(t, application, adminCookie, http.MethodPatch, path, test.body)
			assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
		})
	}

	var elderMode, uiScale, textScale int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT elder_mode, elder_ui_scale, elder_text_scale
		FROM users WHERE id = ?`, userID(member)).Scan(&elderMode, &uiScale, &textScale); err != nil {
		t.Fatal(err)
	}
	if elderMode != 0 || uiScale != 100 || textScale != 100 {
		t.Fatalf("invalid updates changed settings to %d/%d/%d", elderMode, uiScale, textScale)
	}

	memberUpdate := performJSONRequest(t, application, memberCookie, http.MethodPatch, path,
		`{"elder_mode":true,"elder_ui_scale":120,"elder_text_scale":150}`)
	assertAPIError(t, memberUpdate, http.StatusForbidden, "FORBIDDEN")
}
