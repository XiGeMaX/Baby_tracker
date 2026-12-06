package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func insertTestBaby(t *testing.T, application *App, name string) int64 {
	t.Helper()
	result, err := application.db.ExecContext(context.Background(), `
		INSERT INTO babies (name, gender, birth_date, weight, is_premature)
		VALUES (?, 'female', '2025-02-01', 3.2, 0)`, name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func loginAsApprovedUser(t *testing.T, application *App, username string) *http.Cookie {
	t.Helper()
	if _, err := application.db.ExecContext(context.Background(), `
		INSERT INTO users (username, password_hash, nickname, role, status)
		VALUES (?, ?, ?, 'user', 'approved')`,
		username, hashPassword("user-password"), username); err != nil {
		t.Fatal(err)
	}
	response := attemptLogin(t, application, username, "user-password")
	if response.Code != http.StatusOK {
		t.Fatalf("login as %s status = %d, body = %s", username, response.Code, response.Body.String())
	}
	return sessionCookieFromResponse(t, response, nil)
}

func sessionCookieFromResponse(t *testing.T, response *httptest.ResponseRecorder, fallback *http.Cookie) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == sessionCookieName && cookie.Value != "" {
			return cookie
		}
	}
	if fallback != nil {
		return fallback
	}
	t.Fatal("response did not contain a session cookie")
	return nil
}

func sessionCookieForTest(t *testing.T, application *App, userID, babyID int64) *http.Cookie {
	t.Helper()
	user, err := application.loadUser(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(sessionState{
		UserID:         userID,
		ActiveBabyID:   babyID,
		SessionVersion: intValue(user["session_version"]),
		ExpiresAt:      time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	value := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(application.sign(payload))
	return &http.Cookie{Name: sessionCookieName, Value: value}
}

func TestBabyCrudPermissionsAndActiveSession(t *testing.T) {
	t.Run("only admins can mutate babies", func(t *testing.T) {
		application := newTestApp(t)
		secondBabyID := insertTestBaby(t, application, "二宝")
		cookie := loginAsApprovedUser(t, application, "caregiver")

		requests := []*http.Request{
			httptest.NewRequest(http.MethodPost, "/api/babies",
				strings.NewReader(`{"name":"三宝","birth_date":"2025-03-01"}`)),
			httptest.NewRequest(http.MethodPut, "/api/babies/1",
				strings.NewReader(`{"name":"改名"}`)),
			httptest.NewRequest(http.MethodDelete, "/api/babies/"+strconvFormat(secondBabyID), nil),
		}
		for _, request := range requests {
			request.Header.Set("Content-Type", "application/json")
			response := performRequest(application, request, cookie)
			if response.Code != http.StatusForbidden {
				t.Fatalf("%s %s status = %d, want %d, body = %s",
					request.Method, request.URL.Path, response.Code, http.StatusForbidden, response.Body.String())
			}
		}
	})

	t.Run("last baby cannot be deleted", func(t *testing.T) {
		application := newTestApp(t)
		cookie := loginAsAdmin(t, application)
		response := performRequest(application,
			httptest.NewRequest(http.MethodDelete, "/api/babies/1", nil), cookie)
		if response.Code != http.StatusConflict {
			t.Fatalf("delete last baby status = %d, body = %s", response.Code, response.Body.String())
		}
		if count := tableCount(t, application, "babies"); count != 1 {
			t.Fatalf("babies after rejected delete = %d, want 1", count)
		}

		missing := performRequest(application,
			httptest.NewRequest(http.MethodDelete, "/api/babies/999999", nil), cookie)
		if missing.Code != http.StatusNotFound {
			t.Fatalf("delete missing baby status = %d, body = %s",
				missing.Code, missing.Body.String())
		}
	})

	t.Run("activation persists and stale sessions fall back", func(t *testing.T) {
		application := newTestApp(t)
		cookie := loginAsAdmin(t, application)
		secondBabyID := insertTestBaby(t, application, "二宝")

		activate := performRequest(application,
			httptest.NewRequest(http.MethodPost, "/api/babies/"+strconvFormat(secondBabyID)+"/activate", nil), cookie)
		if activate.Code != http.StatusOK {
			t.Fatalf("activate status = %d, body = %s", activate.Code, activate.Body.String())
		}
		cookie = sessionCookieFromResponse(t, activate, cookie)
		var activated struct {
			ActiveBabyID int64 `json:"active_baby_id"`
		}
		if err := json.Unmarshal(activate.Body.Bytes(), &activated); err != nil {
			t.Fatal(err)
		}
		if activated.ActiveBabyID != secondBabyID {
			t.Fatalf("activated baby = %d, want %d", activated.ActiveBabyID, secondBabyID)
		}

		list := performRequest(application, httptest.NewRequest(http.MethodGet, "/api/babies", nil), cookie)
		var payload struct {
			ActiveBabyID int64 `json:"active_baby_id"`
		}
		if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ActiveBabyID != secondBabyID {
			t.Fatalf("persisted active baby = %d, want %d", payload.ActiveBabyID, secondBabyID)
		}

		admin, err := application.queryOne(t.Context(), "SELECT id FROM users WHERE role = 'admin'")
		if err != nil {
			t.Fatal(err)
		}
		staleCookie := sessionCookieForTest(t, application, userID(admin), 9999)
		stale := performRequest(application, httptest.NewRequest(http.MethodGet, "/api/babies", nil), staleCookie)
		if stale.Code != http.StatusOK {
			t.Fatalf("stale session status = %d, body = %s", stale.Code, stale.Body.String())
		}
		if err := json.Unmarshal(stale.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ActiveBabyID != 1 {
			t.Fatalf("stale session fallback = %d, want 1", payload.ActiveBabyID)
		}
	})

	t.Run("deleting non-active baby preserves active baby", func(t *testing.T) {
		application := newTestApp(t)
		cookie := loginAsAdmin(t, application)
		secondBabyID := insertTestBaby(t, application, "二宝")

		activate := performRequest(application,
			httptest.NewRequest(http.MethodPost, "/api/babies/"+strconvFormat(secondBabyID)+"/activate", nil), cookie)
		cookie = sessionCookieFromResponse(t, activate, cookie)

		response := performRequest(application,
			httptest.NewRequest(http.MethodDelete, "/api/babies/1", nil), cookie)
		if response.Code != http.StatusOK {
			t.Fatalf("delete non-active baby status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload struct {
			ActiveBabyID int64 `json:"active_baby_id"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ActiveBabyID != secondBabyID {
			t.Fatalf("active baby after non-active delete = %d, want %d", payload.ActiveBabyID, secondBabyID)
		}
	})

	t.Run("deleting active baby switches session", func(t *testing.T) {
		application := newTestApp(t)
		cookie := loginAsAdmin(t, application)
		secondBabyID := insertTestBaby(t, application, "二宝")

		activate := performRequest(application,
			httptest.NewRequest(http.MethodPost, "/api/babies/"+strconvFormat(secondBabyID)+"/activate", nil), cookie)
		if activate.Code != http.StatusOK {
			t.Fatalf("activate second baby status = %d, body = %s", activate.Code, activate.Body.String())
		}
		cookie = sessionCookieFromResponse(t, activate, cookie)

		response := performRequest(application,
			httptest.NewRequest(http.MethodDelete, "/api/babies/"+strconvFormat(secondBabyID), nil), cookie)
		if response.Code != http.StatusOK {
			t.Fatalf("delete active baby status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload struct {
			ActiveBabyID int64 `json:"active_baby_id"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ActiveBabyID != 1 {
			t.Fatalf("active baby after deleting active baby = %d, want 1", payload.ActiveBabyID)
		}
		cookie = sessionCookieFromResponse(t, response, cookie)

		next := performRequest(application,
			httptest.NewRequest(http.MethodGet, "/api/babies", nil), cookie)
		if next.Code != http.StatusOK {
			t.Fatalf("list babies after active delete status = %d, body = %s", next.Code, next.Body.String())
		}
		if err := json.Unmarshal(next.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ActiveBabyID != 1 {
			t.Fatalf("next request active baby = %d, want 1", payload.ActiveBabyID)
		}
	})
}

func TestBabyColorCrudAndPageTheme(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	createRequest := httptest.NewRequest(http.MethodPost, "/api/babies",
		strings.NewReader(`{"name":"彩虹","gender":"female","birth_date":"2025-04-01","weight":3.4,"color":"#38BDF8"}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createResponse := performRequest(application, createRequest, cookie)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create colored baby status = %d, body = %s", createResponse.Code, createResponse.Body.String())
	}
	var created struct {
		Baby map[string]any `json:"baby"`
	}
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if color := stringValue(created.Baby["color"]); color != "#38bdf8" {
		t.Fatalf("created baby color = %q, want #38bdf8", color)
	}
	babyID := intValue(created.Baby["id"])

	invalidCreate := httptest.NewRequest(http.MethodPost, "/api/babies",
		strings.NewReader(`{"name":"无效颜色","color":"sky-blue"}`))
	invalidCreate.Header.Set("Content-Type", "application/json")
	invalidCreateResponse := performRequest(application, invalidCreate, cookie)
	if invalidCreateResponse.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid color status = %d, want %d, body = %s",
			invalidCreateResponse.Code, http.StatusUnprocessableEntity, invalidCreateResponse.Body.String())
	}
	var invalidCreatePayload apiErrorEnvelope
	if err := json.Unmarshal(invalidCreateResponse.Body.Bytes(), &invalidCreatePayload); err != nil {
		t.Fatal(err)
	}
	if invalidCreatePayload.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("invalid color error code = %q, want VALIDATION_ERROR", invalidCreatePayload.Error.Code)
	}

	updateRequest := httptest.NewRequest(http.MethodPut, "/api/babies/"+strconvFormat(babyID),
		strings.NewReader(`{"color":"#A78BFA"}`))
	updateRequest.Header.Set("Content-Type", "application/json")
	updateResponse := performRequest(application, updateRequest, cookie)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("update color status = %d, body = %s", updateResponse.Code, updateResponse.Body.String())
	}
	var updated struct {
		Baby map[string]any `json:"baby"`
	}
	if err := json.Unmarshal(updateResponse.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if color := stringValue(updated.Baby["color"]); color != "#a78bfa" {
		t.Fatalf("updated baby color = %q, want #a78bfa", color)
	}

	activate := performRequest(application,
		httptest.NewRequest(http.MethodPost, "/api/babies/"+strconvFormat(babyID)+"/activate", nil), cookie)
	if activate.Code != http.StatusOK {
		t.Fatalf("activate colored baby status = %d, body = %s", activate.Code, activate.Body.String())
	}
	cookie = sessionCookieFromResponse(t, activate, cookie)
	page := performRequest(application, httptest.NewRequest(http.MethodGet, "/trends", nil), cookie)
	if page.Code != http.StatusOK {
		t.Fatalf("colored baby page status = %d, body = %s", page.Code, page.Body.String())
	}
	if !strings.Contains(page.Body.String(), `data-baby-color="#a78bfa"`) {
		t.Fatalf("rendered page missing active baby color: %s", page.Body.String())
	}
}

func TestDeleteBabyCascadesBusinessDataAndSyncTargets(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	babyID := insertTestBaby(t, application, "二宝")
	ctx := context.Background()

	statements := []string{
		`INSERT INTO records (baby_id, type, sub_type, timestamp) VALUES (?, 'feed', 'formula', '2025-02-01 10:00:00')`,
		`INSERT INTO weight_logs (baby_id, weight, height, recorded_date) VALUES (?, 4.2, 55.0, '2025-02-01')`,
		`INSERT INTO vaccine_records (baby_id, vaccine_name, dose_index, vaccinated_date) VALUES (?, '乙肝疫苗', 1, '2025-02-01')`,
		`INSERT INTO vaccine_plan_overrides (baby_id, vaccine_name, dose_index, custom_due_date) VALUES (?, '乙肝疫苗', 2, '2025-03-01')`,
		`INSERT INTO vaccine_plan_deleted (baby_id, vaccine_name, dose_index) VALUES (?, '乙肝疫苗', 3)`,
		`INSERT INTO vaccine_custom_plans (baby_id, vaccine_name, dose_index, due_date) VALUES (?, '自定义', 1, '2025-03-01')`,
		`INSERT INTO health_followup_records (baby_id, label, completed_date) VALUES (?, '1月龄', '2025-02-01')`,
		`INSERT INTO health_followup_overrides (baby_id, label, custom_due_date) VALUES (?, '2月龄', '2025-03-01')`,
		`INSERT INTO countdown_events (baby_id, title, target_date) VALUES (?, '满月', '2025-02-01')`,
	}
	for _, statement := range statements {
		if _, err := application.db.ExecContext(ctx, statement, babyID); err != nil {
			t.Fatalf("insert cascade fixture: %v", err)
		}
	}
	settingsJSON := `{"enabled":true,"record_types":["feed"],"target_baby_ids":[` + strconvFormat(babyID) + `]}`
	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, syncSettingsKey, settingsJSON); err != nil {
		t.Fatal(err)
	}

	response := performRequest(application,
		httptest.NewRequest(http.MethodDelete, "/api/babies/"+strconvFormat(babyID), nil), cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("delete baby status = %d, body = %s", response.Code, response.Body.String())
	}

	var babyCount int
	if err := application.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM babies WHERE id = ?", babyID).Scan(&babyCount); err != nil {
		t.Fatal(err)
	}
	if babyCount != 0 {
		t.Fatalf("babies still has %d rows for deleted baby", babyCount)
	}
	for _, table := range babyScopedBackupTables {
		var count int
		if err := application.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM "+table+" WHERE baby_id = ?", babyID).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s still has %d rows for deleted baby", table, count)
		}
	}
	syncSettings, err := application.readSyncSettings(ctx, application.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(syncSettings.TargetBabyIDs) != 0 {
		t.Fatalf("sync targets after delete = %v, want empty", syncSettings.TargetBabyIDs)
	}
}

func TestBabyScopedRecordsAndGrowthWeightSync(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	ctx := context.Background()
	timestamp := testNowTimestamp()

	for _, babyID := range []int64{1, secondBabyID} {
		if _, err := application.db.ExecContext(ctx, `
			INSERT INTO records (baby_id, type, sub_type, amount, timestamp)
			VALUES (?, 'feed', 'formula', ?, ?)`,
			babyID, 60+babyID, timestamp); err != nil {
			t.Fatal(err)
		}
	}
	var secondRecordID int64
	if err := application.db.QueryRowContext(ctx,
		"SELECT id FROM records WHERE baby_id = ?", secondBabyID).Scan(&secondRecordID); err != nil {
		t.Fatal(err)
	}

	defaultList := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records?date="+today().Format("2006-01-02"), nil), cookie)
	explicitList := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records?date="+today().Format("2006-01-02")+"&baby_id="+strconvFormat(secondBabyID), nil), cookie)
	if defaultList.Code != http.StatusOK || explicitList.Code != http.StatusOK {
		t.Fatalf("record lists status = %d/%d", defaultList.Code, explicitList.Code)
	}
	if !strings.Contains(defaultList.Body.String(), `"baby_id":1`) ||
		strings.Contains(defaultList.Body.String(), `"baby_id":`+strconvFormat(secondBabyID)) {
		t.Fatalf("default baby records mixed scopes: %s", defaultList.Body.String())
	}
	if !strings.Contains(explicitList.Body.String(), `"baby_id":`+strconvFormat(secondBabyID)) {
		t.Fatalf("explicit baby records = %s", explicitList.Body.String())
	}

	crossRead := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records/"+strconvFormat(secondRecordID), nil), cookie)
	if crossRead.Code != http.StatusNotFound {
		t.Fatalf("cross-baby record read status = %d, body = %s", crossRead.Code, crossRead.Body.String())
	}
	crossUpdate := performRequest(application, httptest.NewRequest(http.MethodPut,
		"/api/records/"+strconvFormat(secondRecordID),
		strings.NewReader(`{"type":"feed","sub_type":"formula","amount":70}`)), cookie)
	if crossUpdate.Code != http.StatusNotFound {
		t.Fatalf("cross-baby update status = %d, body = %s", crossUpdate.Code, crossUpdate.Body.String())
	}
	growth := performRequest(application, httptest.NewRequest(http.MethodPost,
		"/api/growth-logs?baby_id="+strconvFormat(secondBabyID),
		strings.NewReader(`{"weight":7.1,"height":66.2,"recorded_date":"`+today().Format("2006-01-02")+`"}`)), cookie)
	if growth.Code != http.StatusCreated {
		t.Fatalf("growth create status = %d, body = %s", growth.Code, growth.Body.String())
	}
	var firstWeight, secondWeight float64
	if err := application.db.QueryRowContext(ctx, "SELECT weight FROM babies WHERE id = 1").Scan(&firstWeight); err != nil {
		t.Fatal(err)
	}
	if err := application.db.QueryRowContext(ctx, "SELECT weight FROM babies WHERE id = ?", secondBabyID).Scan(&secondWeight); err != nil {
		t.Fatal(err)
	}
	if firstWeight != 3.0 || secondWeight != 7.1 {
		t.Fatalf("baby weights after growth sync = %.2f/%.2f, want 3.00/7.10", firstWeight, secondWeight)
	}
}

func TestBabyScopedVaccinesAndCountdownsRejectCrossBabyMutation(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	ctx := context.Background()

	for _, babyID := range []int64{1, secondBabyID} {
		if _, err := application.db.ExecContext(ctx, `
			INSERT INTO vaccine_records (baby_id, vaccine_name, dose_index, vaccinated_date)
			VALUES (?, '乙肝疫苗', 1, '2025-01-01')`, babyID); err != nil {
			t.Fatal(err)
		}
	}
	result, err := application.db.ExecContext(ctx, `
		INSERT INTO countdown_events (baby_id, title, target_date, note)
		VALUES (?, '二宝疫苗', '2025-06-01', '')`, secondBabyID)
	if err != nil {
		t.Fatal(err)
	}
	countdownID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	countdowns := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/countdowns", nil), cookie)
	if countdowns.Code != http.StatusOK || strings.Contains(countdowns.Body.String(), "二宝疫苗") {
		t.Fatalf("default countdowns leaked another baby: status=%d body=%s", countdowns.Code, countdowns.Body.String())
	}
	explicitCountdowns := performRequest(application,
		httptest.NewRequest(http.MethodGet,
			"/api/countdowns?baby_id="+strconvFormat(secondBabyID), nil), cookie)
	if explicitCountdowns.Code != http.StatusOK || !strings.Contains(explicitCountdowns.Body.String(), "二宝疫苗") {
		t.Fatalf("explicit countdowns missing selected baby: status=%d body=%s",
			explicitCountdowns.Code, explicitCountdowns.Body.String())
	}

	crossUpdate := performRequest(application, httptest.NewRequest(http.MethodPut,
		"/api/countdowns/"+strconvFormat(countdownID),
		strings.NewReader(`{"title":"越权修改","target_date":"2025-07-01"}`)), cookie)
	if crossUpdate.Code != http.StatusNotFound {
		t.Fatalf("cross-baby countdown update status = %d, body = %s", crossUpdate.Code, crossUpdate.Body.String())
	}
	crossDelete := performRequest(application,
		httptest.NewRequest(http.MethodDelete, "/api/countdowns/"+strconvFormat(countdownID), nil), cookie)
	if crossDelete.Code != http.StatusNotFound {
		t.Fatalf("cross-baby countdown delete status = %d, body = %s", crossDelete.Code, crossDelete.Body.String())
	}

	deleteVaccine := httptest.NewRequest(http.MethodDelete, "/api/vaccine/record",
		strings.NewReader(`{"vaccine_name":"乙肝疫苗","dose_index":1}`))
	deleteVaccine.Header.Set("Content-Type", "application/json")
	response := performRequest(application, deleteVaccine, cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("delete vaccine status = %d, body = %s", response.Code, response.Body.String())
	}
	var remaining int
	if err := application.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM vaccine_records
		WHERE baby_id = ? AND vaccine_name = '乙肝疫苗' AND dose_index = 1`,
		secondBabyID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("second baby vaccine row count = %d, want 1", remaining)
	}
}

func TestMultiBabyTrendsCSVBackupAndHAStatus(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	ctx := context.Background()
	date := today().Format("2006-01-02")
	timestamp := testNowTimestamp()

	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO records (baby_id, type, sub_type, amount, timestamp)
		VALUES (1, 'feed', 'formula', 60, ?)`, timestamp); err != nil {
		t.Fatal(err)
	}
	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO records (baby_id, type, sub_type, amount, timestamp)
		VALUES (?, 'feed', 'formula', 90, ?)`, secondBabyID, timestamp); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		babyID int64
		weight float64
	}{
		{1, 4.1},
		{secondBabyID, 6.2},
	} {
		if _, err := application.db.ExecContext(ctx, `
			INSERT INTO weight_logs (baby_id, weight, height, recorded_date)
			VALUES (?, ?, 60.0, ?)`, fixture.babyID, fixture.weight, date); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO vaccine_records (baby_id, vaccine_name, dose_index, vaccinated_date) VALUES (?, '备份疫苗', 1, '2025-02-01')`,
		`INSERT INTO vaccine_plan_overrides (baby_id, vaccine_name, dose_index, custom_due_date) VALUES (?, '备份疫苗', 2, '2025-03-01')`,
		`INSERT INTO vaccine_plan_deleted (baby_id, vaccine_name, dose_index) VALUES (?, '备份疫苗', 3)`,
		`INSERT INTO vaccine_custom_plans (baby_id, vaccine_name, dose_index, due_date) VALUES (?, '备份自定义', 1, '2025-03-01')`,
		`INSERT INTO health_followup_records (baby_id, label, completed_date) VALUES (?, '备份随访', '2025-02-01')`,
		`INSERT INTO health_followup_overrides (baby_id, label, custom_due_date) VALUES (?, '备份随访计划', '2025-03-01')`,
		`INSERT INTO countdown_events (baby_id, title, target_date) VALUES (?, '备份倒数日', '2025-03-01')`,
	} {
		if _, err := application.db.ExecContext(ctx, statement, secondBabyID); err != nil {
			t.Fatalf("insert backup fixture: %v", err)
		}
	}

	trends := performRequest(application, httptest.NewRequest(http.MethodGet,
		"/api/stats/trends?baby_id="+strconvFormat(secondBabyID)+"&days=7&growth_days=30", nil), cookie)
	if trends.Code != http.StatusOK {
		t.Fatalf("multi-baby trends status = %d, body = %s", trends.Code, trends.Body.String())
	}
	var trendPayload struct {
		Daily  []map[string]any `json:"daily"`
		Growth []struct {
			Weight float64 `json:"weight"`
		} `json:"growth"`
	}
	if err := json.Unmarshal(trends.Body.Bytes(), &trendPayload); err != nil {
		t.Fatal(err)
	}
	var trendFeedTotal float64
	for _, day := range trendPayload.Daily {
		trendFeedTotal += floatValue(day["feed_ml"])
	}
	if trendFeedTotal != 90 {
		t.Fatalf("second baby trend feed total = %v, want 90", trendFeedTotal)
	}
	if len(trendPayload.Growth) != 1 || trendPayload.Growth[0].Weight != 6.2 {
		t.Fatalf("second baby trend growth = %+v", trendPayload.Growth)
	}

	csvResponse := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/export/csv", nil), cookie)
	if csvResponse.Code != http.StatusOK {
		t.Fatalf("multi-baby CSV status = %d, body = %s", csvResponse.Code, csvResponse.Body.String())
	}
	csvBody := csvResponse.Body.String()
	for _, expected := range []string{"宝宝", "二宝", "90"} {
		if !strings.Contains(csvBody, expected) {
			t.Fatalf("CSV missing %q: %s", expected, csvBody)
		}
	}

	backupResponse := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/backup/export", nil), cookie)
	if backupResponse.Code != http.StatusOK {
		t.Fatalf("multi-baby backup status = %d, body = %s", backupResponse.Code, backupResponse.Body.String())
	}
	var backup backupPayload
	if err := json.Unmarshal(backupResponse.Body.Bytes(), &backup); err != nil {
		t.Fatal(err)
	}
	version, err := backupVersionNumber(backup.Version)
	if err != nil || version != currentBackupVersion {
		t.Fatalf("backup version = %v, err = %v", backup.Version, err)
	}
	var secondBabyColor string
	for _, row := range backup.Tables["babies"].Rows {
		if intValue(row["id"]) == secondBabyID {
			secondBabyColor = stringValue(row["color"])
			break
		}
	}
	if secondBabyColor != defaultBabyColor {
		t.Fatalf("backup second baby color = %q, want %q", secondBabyColor, defaultBabyColor)
	}
	for _, table := range babyScopedBackupTables {
		foundSecondBaby := false
		for _, row := range backup.Tables[table].Rows {
			if intValue(row["baby_id"]) == secondBabyID {
				foundSecondBaby = true
				break
			}
		}
		if !foundSecondBaby {
			t.Fatalf("backup table %s missing second baby rows", table)
		}
	}

	if _, err := application.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES ('ha_api_key', 'ha-baby-scope-key')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
		t.Fatal(err)
	}
	haRequest := httptest.NewRequest(http.MethodGet,
		"/api/ha/status?baby_id="+strconvFormat(secondBabyID), nil)
	haRequest.Header.Set("X-API-Key", "ha-baby-scope-key")
	haResponse := performRequest(application, haRequest, nil)
	if haResponse.Code != http.StatusOK {
		t.Fatalf("HA explicit baby status = %d, body = %s", haResponse.Code, haResponse.Body.String())
	}
	var haPayload struct {
		State      float64        `json:"state"`
		Attributes map[string]any `json:"attributes"`
	}
	if err := json.Unmarshal(haResponse.Body.Bytes(), &haPayload); err != nil {
		t.Fatal(err)
	}
	if haPayload.State != 90 || intValue(haPayload.Attributes["baby_id"]) != secondBabyID {
		t.Fatalf("HA explicit baby payload = %+v", haPayload)
	}
}

func TestRestoreVersionOneMapsMissingOwnershipToBackupBaby(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	payload := mustBackupJSON(t, backupPayload{
		Version: 1,
		Tables: map[string]backupTable{
			"babies": {
				Columns: []string{"id", "name", "gender", "birth_date", "weight"},
				Rows: []map[string]any{{
					"id": 7, "name": "旧数据宝宝", "gender": "male", "birth_date": "2025-01-01", "weight": 3.1,
				}},
			},
			"records": {
				Columns: []string{"id", "type", "sub_type", "timestamp"},
				Rows: []map[string]any{{
					"id": 1, "type": "feed", "sub_type": "formula", "timestamp": "2025-01-02 10:00:00",
				}},
			},
		},
	})
	response := performRestore(application, cookie, payload)
	if response.Code != http.StatusOK {
		t.Fatalf("v1 restore status = %d, body = %s", response.Code, response.Body.String())
	}
	var babyID int64
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT baby_id FROM records WHERE id = 1").Scan(&babyID); err != nil {
		t.Fatal(err)
	}
	if babyID != 7 {
		t.Fatalf("restored v1 record baby_id = %d, want 7", babyID)
	}
	var babyColor string
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT color FROM babies WHERE id = 7").Scan(&babyColor); err != nil {
		t.Fatal(err)
	}
	if babyColor != defaultBabyColor {
		t.Fatalf("restored v1 baby color = %q, want %q", babyColor, defaultBabyColor)
	}
}

func strconvFormat(value int64) string {
	return strconv.FormatInt(value, 10)
}
