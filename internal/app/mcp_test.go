package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func configureMCPKey(t *testing.T, application *App, apiKey string) {
	t.Helper()
	if apiKey != "" {
		if _, err := application.db.ExecContext(context.Background(),
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			mcpAPIKeySetting, apiKey); err != nil {
			t.Fatal(err)
		}
	}
}

func enableMCPForTest(t *testing.T, application *App) {
	t.Helper()
	if err := application.setMCPEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
}

func setMCPPermissionForTest(t *testing.T, application *App, permission mcpPermission) {
	t.Helper()
	if err := application.setMCPPermissionLevel(context.Background(), permission); err != nil {
		t.Fatal(err)
	}
}

func listMCPToolsForPermission(t *testing.T, application *App, permission mcpPermission) map[string]bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := application.newMCPServer(permission).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect in-memory MCP server: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "permission-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect in-memory MCP client: %v", err)
	}
	defer session.Close()

	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list MCP tools: %v", err)
	}
	toolNames := make(map[string]bool, len(listed.Tools))
	for _, tool := range listed.Tools {
		toolNames[tool.Name] = true
	}
	return toolNames
}

func sessionCookieForUser(t *testing.T, application *App, userID int64) *http.Cookie {
	t.Helper()
	user, err := application.loadUser(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(sessionState{
		UserID:         userID,
		SessionVersion: intValue(user["session_version"]),
		ExpiresAt:      time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(application.sign(payload))
	return &http.Cookie{Name: sessionCookieName, Value: token}
}

func mcpInitializeRequest(t *testing.T, apiKey string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, mcpEndpoint,
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`))
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	return request
}

func TestMCPRequiresEnabledSwitchAndAPIKey(t *testing.T) {
	application := newTestApp(t)
	application.mcp = application.newMCPHandler()

	disabledByDefault := performRequest(application, mcpInitializeRequest(t, "not-configured"), nil)
	if disabledByDefault.Code != http.StatusNotFound {
		t.Fatalf("MCP while switch is off status = %d, want %d", disabledByDefault.Code, http.StatusNotFound)
	}

	configureMCPKey(t, application, "valid-key")
	enableMCPForTest(t, application)
	missingKey := httptest.NewRequest(http.MethodPost, mcpEndpoint, strings.NewReader(`{}`))
	missingKey.Header.Set("Content-Type", "application/json")
	missingKey.Header.Set("Accept", "application/json, text/event-stream")
	missingKeyResponse := performRequest(application, missingKey, nil)
	if missingKeyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("MCP missing key status = %d, want %d", missingKeyResponse.Code, http.StatusUnauthorized)
	}

	wrongKey := performRequest(application, mcpInitializeRequest(t, "wrong-key"), nil)
	if wrongKey.Code != http.StatusUnauthorized {
		t.Fatalf("MCP wrong key status = %d, want %d", wrongKey.Code, http.StatusUnauthorized)
	}
}

func TestMCPUserManagementProtectsPrimaryAdminAndRotatesPasswordSessions(t *testing.T) {
	application := newTestApp(t)
	setMCPPermissionForTest(t, application, mcpPermissionFull)
	primary, err := application.queryOne(t.Context(),
		"SELECT id, session_version, status FROM users WHERE username = 'admin'")
	if err != nil {
		t.Fatal(err)
	}
	primaryID := userID(primary)

	if _, _, err := application.mcpManageUsers(t.Context(), nil, mcpManageUsersInput{
		Action: "reject",
		UserID: primaryID,
	}); err == nil || !strings.Contains(err.Error(), "管理员账号必须保持已批准状态") {
		t.Fatalf("MCP reject primary admin error = %v", err)
	}
	var status string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT status FROM users WHERE id = ?", primaryID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "approved" {
		t.Fatalf("primary admin status after rejected MCP action = %q, want approved", status)
	}

	result, err := application.db.ExecContext(t.Context(), `
		INSERT INTO users (username, password_hash, nickname, role, status)
		VALUES ('secondary-admin', ?, '副管理员', 'admin', 'approved')`,
		hashPassword("secondary-password"))
	if err != nil {
		t.Fatal(err)
	}
	secondaryID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := application.mcpManageUsers(t.Context(), nil, mcpManageUsersInput{
		Action: "reject",
		UserID: secondaryID,
	}); err == nil || !strings.Contains(err.Error(), "管理员账号必须保持已批准状态") {
		t.Fatalf("MCP reject secondary admin error = %v", err)
	}
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT status FROM users WHERE id = ?", secondaryID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "approved" {
		t.Fatalf("secondary admin status after rejected MCP action = %q, want approved", status)
	}

	beforeVersion := intValue(primary["session_version"])
	if _, _, err := application.mcpManageUsers(t.Context(), nil, mcpManageUsersInput{
		Action:   "rename",
		UserID:   primaryID,
		Username: strings.Repeat("a", maxUsernameLength+1),
	}); err == nil || !strings.Contains(err.Error(), "64") {
		t.Fatalf("MCP oversized rename error = %v", err)
	}

	const resetPassword = "  new-admin-password  "
	if _, _, err := application.mcpManageUsers(t.Context(), nil, mcpManageUsersInput{
		Action:      "reset_password",
		UserID:      primaryID,
		NewPassword: resetPassword,
	}); err != nil {
		t.Fatalf("MCP reset primary admin password: %v", err)
	}
	var afterVersion int64
	var passwordHash string
	if err := application.db.QueryRowContext(t.Context(),
		"SELECT session_version, password_hash FROM users WHERE id = ?", primaryID).Scan(&afterVersion, &passwordHash); err != nil {
		t.Fatal(err)
	}
	if afterVersion <= int64(beforeVersion) {
		t.Fatalf("session_version after MCP password reset = %d, want greater than %d",
			afterVersion, beforeVersion)
	}
	if !checkPassword(passwordHash, resetPassword) {
		t.Fatal("MCP password reset did not preserve leading and trailing spaces")
	}
}

func TestMCPManageCountdownsUsesRESTValidation(t *testing.T) {
	application := newTestApp(t)
	setMCPPermissionForTest(t, application, mcpPermissionFull)
	oversizedTitle := strings.Repeat("长", 201)

	t.Run("add rejects oversized title", func(t *testing.T) {
		if _, _, err := application.mcpManageCountdowns(t.Context(), nil, mcpManageCountdownsInput{
			Action:     "add",
			Title:      oversizedTitle,
			TargetDate: "2027-01-01",
		}); err == nil || !strings.Contains(err.Error(), "200") {
			t.Fatalf("MCP oversized countdown title error = %v", err)
		}
		if count := tableCount(t, application, "countdown_events"); count != 0 {
			t.Fatalf("countdown rows after rejected add = %d, want 0", count)
		}
	})

	t.Run("update preserves existing title", func(t *testing.T) {
		result, err := application.db.ExecContext(t.Context(), `
			INSERT INTO countdown_events (baby_id, title, target_date, note)
			VALUES (1, '原倒数日', '2027-01-01', '')`)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := application.mcpManageCountdowns(t.Context(), nil, mcpManageCountdownsInput{
			Action:      "update",
			CountdownID: id,
			Title:       oversizedTitle,
			TargetDate:  "2027-02-01",
		}); err == nil || !strings.Contains(err.Error(), "200") {
			t.Fatalf("MCP oversized countdown update error = %v", err)
		}
		var title string
		if err := application.db.QueryRowContext(t.Context(),
			"SELECT title FROM countdown_events WHERE id = ?", id).Scan(&title); err != nil {
			t.Fatal(err)
		}
		if title != "原倒数日" {
			t.Fatalf("countdown title after rejected update = %q", title)
		}
	})
}

func TestMCPUpdateSettingsValidatesBeforeWriting(t *testing.T) {
	application := newTestApp(t)
	setMCPPermissionForTest(t, application, mcpPermissionFull)
	if _, err := application.db.ExecContext(t.Context(), `
		INSERT INTO settings (key, value) VALUES ('feeds_per_day', '8')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
		t.Fatal(err)
	}

	if _, _, err := application.mcpUpdateSettings(t.Context(), nil, mcpUpdateSettingsInput{
		Settings: []mcpSettingValue{
			{Key: "feeds_per_day", Value: "10"},
			{Key: "reminder_interval_min", Value: "5"},
		},
	}); err == nil || !strings.Contains(err.Error(), "15-1440") {
		t.Fatalf("invalid MCP settings batch error = %v", err)
	}
	settings, err := application.settingsMap(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := settings["feeds_per_day"]; got != "8" {
		t.Fatalf("feeds_per_day after rejected batch = %q, want 8", got)
	}

	if _, _, err := application.mcpUpdateSettings(t.Context(), nil, mcpUpdateSettingsInput{
		Settings: []mcpSettingValue{{Key: "ha_api_key", Value: "exposed"}},
	}); err == nil || !strings.Contains(err.Error(), "不能通过 MCP 修改") {
		t.Fatalf("sensitive MCP setting error = %v", err)
	}

	_, output, err := application.mcpUpdateSettings(t.Context(), nil, mcpUpdateSettingsInput{
		Settings: []mcpSettingValue{
			{Key: "feeds_per_day", Value: "10"},
			{Key: "reminder_interval_min", Value: "120"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if output.Settings["feeds_per_day"] != "10" ||
		output.Settings["reminder_interval_min"] != "120" {
		t.Fatalf("normalized settings output = %#v", output.Settings)
	}
}

func TestMCPRecordAndQuickButtonWritesUseRESTValidation(t *testing.T) {
	application := newTestApp(t)
	setMCPPermissionForTest(t, application, mcpPermissionFull)
	invalidSubType := "urine"

	t.Run("create record", func(t *testing.T) {
		if _, _, err := application.mcpCreateRecord(t.Context(), nil, mcpCreateRecordInput{
			Type:      "feed",
			SubType:   invalidSubType,
			Timestamp: nowTimestamp(),
		}); err == nil || !strings.Contains(err.Error(), "不属于记录类型") {
			t.Fatalf("invalid MCP record error = %v", err)
		}
		if count := tableCount(t, application, "records"); count != 0 {
			t.Fatalf("records after invalid MCP create = %d, want 0", count)
		}
	})

	t.Run("update record", func(t *testing.T) {
		result, err := application.db.ExecContext(t.Context(), `
			INSERT INTO records (baby_id, type, sub_type, amount, timestamp)
			VALUES (1, 'feed', 'formula', 60, ?)`, nowTimestamp())
		if err != nil {
			t.Fatal(err)
		}
		recordID, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := application.mcpManageRecords(t.Context(), nil, mcpManageRecordsInput{
			Action:   "update",
			RecordID: recordID,
			SubType:  &invalidSubType,
		}); err == nil || !strings.Contains(err.Error(), "不属于记录类型") {
			t.Fatalf("invalid MCP record update error = %v", err)
		}
		var subType string
		if err := application.db.QueryRowContext(t.Context(),
			"SELECT sub_type FROM records WHERE id = ?", recordID).Scan(&subType); err != nil {
			t.Fatal(err)
		}
		if subType != "formula" {
			t.Fatalf("record subtype after rejected update = %q", subType)
		}
	})

	t.Run("create quick button", func(t *testing.T) {
		recordType := "feed"
		subType := invalidSubType
		label := "无效按钮"
		if _, _, err := application.mcpManageQuickButtons(t.Context(), nil, mcpManageQuickButtonsInput{
			Action:  "create",
			Type:    &recordType,
			SubType: &subType,
			Label:   &label,
		}); err == nil || !strings.Contains(err.Error(), "不属于记录类型") {
			t.Fatalf("invalid MCP quick button error = %v", err)
		}
		var count int
		if err := application.db.QueryRowContext(t.Context(), `
			SELECT COUNT(*) FROM quick_buttons WHERE label = '无效按钮'`,
		).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("invalid MCP quick buttons = %d, want 0", count)
		}
	})
}

func TestMCPRejectsCrossOriginRequests(t *testing.T) {
	application := newTestApp(t)
	application.mcp = application.newMCPHandler()
	configureMCPKey(t, application, "valid-key")
	enableMCPForTest(t, application)

	request := mcpInitializeRequest(t, "valid-key")
	request.Host = "127.0.0.1:18964"
	request.Header.Set("Origin", "https://malicious.example")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response := performRequest(application, request, nil)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin MCP status = %d, want %d", response.Code, http.StatusForbidden)
	}
}

func TestMCPRateLimit(t *testing.T) {
	application := newTestApp(t)
	application.mcp = application.newMCPHandler()
	configureMCPKey(t, application, "valid-key")
	enableMCPForTest(t, application)

	for index := 0; index < mcpRateLimitPerMinute; index++ {
		response := performRequest(application, mcpInitializeRequest(t, "valid-key"), nil)
		if response.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d was rate limited too early", index+1)
		}
	}
	limited := performRequest(application, mcpInitializeRequest(t, "valid-key"), nil)
	if limited.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited status = %d, want %d", limited.Code, http.StatusTooManyRequests)
	}
}

func TestMCPManagementRotatesKeyAndHidesSecretFromSettings(t *testing.T) {
	application := newTestApp(t)
	application.mcp = application.newMCPHandler()
	configureMCPKey(t, application, "")
	enableMCPForTest(t, application)
	cookie := loginAsAdmin(t, application)

	first := performRequest(application,
		httptest.NewRequest(http.MethodPost, "/api/mcp/api-key", nil), cookie)
	if first.Code != http.StatusOK {
		t.Fatalf("generate first MCP key status = %d, body = %s", first.Code, first.Body.String())
	}
	var firstPayload struct {
		APIKey string `json:"api_key"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &firstPayload); err != nil {
		t.Fatal(err)
	}
	if firstPayload.APIKey == "" {
		t.Fatal("first MCP key is empty")
	}

	second := performRequest(application,
		httptest.NewRequest(http.MethodPost, "/api/mcp/api-key", nil), cookie)
	if second.Code != http.StatusOK {
		t.Fatalf("generate second MCP key status = %d, body = %s", second.Code, second.Body.String())
	}
	var secondPayload struct {
		APIKey string `json:"api_key"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &secondPayload); err != nil {
		t.Fatal(err)
	}
	if secondPayload.APIKey == "" || secondPayload.APIKey == firstPayload.APIKey {
		t.Fatalf("rotated MCP key = %q, first = %q", secondPayload.APIKey, firstPayload.APIKey)
	}

	oldKeyRequest := performRequest(application, mcpInitializeRequest(t, firstPayload.APIKey), nil)
	if oldKeyRequest.Code != http.StatusUnauthorized {
		t.Fatalf("old MCP key status = %d, want %d", oldKeyRequest.Code, http.StatusUnauthorized)
	}
	newKeyRequest := performRequest(application, mcpInitializeRequest(t, secondPayload.APIKey), nil)
	if newKeyRequest.Code != http.StatusOK {
		t.Fatalf("new MCP key status = %d, body = %s", newKeyRequest.Code, newKeyRequest.Body.String())
	}

	settings := performRequest(application, httptest.NewRequest(http.MethodGet, "/api/settings", nil), cookie)
	if settings.Code != http.StatusOK {
		t.Fatalf("settings status = %d, body = %s", settings.Code, settings.Body.String())
	}
	var settingsPayload map[string]any
	if err := json.Unmarshal(settings.Body.Bytes(), &settingsPayload); err != nil {
		t.Fatal(err)
	}
	if _, exists := settingsPayload[mcpAPIKeySetting]; exists {
		t.Fatal("ordinary settings response exposed the MCP API key")
	}
}

func TestMCPSDKInitializesListsToolsAndCreatesRecords(t *testing.T) {
	application := newTestApp(t)
	application.mcp = application.newMCPHandler()
	const apiKey = "sdk-test-key"
	configureMCPKey(t, application, apiKey)
	enableMCPForTest(t, application)
	setMCPPermissionForTest(t, application, mcpPermissionAdvanced)

	httpServer := httptest.NewServer(application.Handler())
	defer httpServer.Close()

	httpClient := &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		request.Header.Set("Authorization", "Bearer "+apiKey)
		return http.DefaultTransport.RoundTrip(request)
	})}
	client := mcp.NewClient(&mcp.Implementation{Name: "baby-tracker-test", Version: "1.0.0"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             httpServer.URL + mcpEndpoint,
		HTTPClient:           httpClient,
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	defer session.Close()

	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list MCP tools: %v", err)
	}
	toolNames := make(map[string]bool, len(listed.Tools))
	for _, tool := range listed.Tools {
		toolNames[tool.Name] = true
	}
	for _, name := range []string{
		"baby_tracker_get_summary",
		"baby_tracker_list_records",
		"baby_tracker_list_growth_logs",
		"baby_tracker_get_baby",
		"baby_tracker_list_quick_buttons",
		"baby_tracker_create_record",
		"baby_tracker_press_quick_button",
		"baby_tracker_add_growth_log",
		"baby_tracker_record_vaccine",
		"baby_tracker_record_health_followup",
	} {
		if !toolNames[name] {
			t.Errorf("MCP tool %q is missing", name)
		}
	}

	timestamp := today().Format("2006-01-02") + " 10:00:00"
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "baby_tracker_create_record",
		Arguments: map[string]any{
			"type":      "feed",
			"sub_type":  "formula",
			"amount":    75,
			"timestamp": timestamp,
		},
	}); err != nil {
		t.Fatalf("call create record tool: %v", err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "baby_tracker_press_quick_button",
		Arguments: map[string]any{"button_id": 1, "timestamp": timestamp},
	}); err != nil {
		t.Fatalf("call quick button tool: %v", err)
	}

	var count int
	if err := application.db.QueryRow("SELECT COUNT(*) FROM records").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("record count after MCP writes = %d, want 2", count)
	}
}

func TestMCPListBabiesReturnsAllBabiesAndDefault(t *testing.T) {
	application := newTestApp(t)
	secondBabyID := insertTestBaby(t, application, "二宝")

	_, output, err := application.mcpListBabies(context.Background(), nil, mcpEmptyInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(output.Babies) != 2 {
		t.Fatalf("MCP babies = %d, want 2", len(output.Babies))
	}
	if output.DefaultBabyID != 1 {
		t.Fatalf("MCP default baby = %d, want 1", output.DefaultBabyID)
	}
	foundSecond := false
	for _, baby := range output.Babies {
		if intValue(baby["id"]) == secondBabyID {
			foundSecond = true
			break
		}
	}
	if !foundSecond {
		t.Fatalf("MCP babies missing second baby %d: %+v", secondBabyID, output.Babies)
	}
}

func TestMCPPermissionToolExposure(t *testing.T) {
	tests := []struct {
		name       string
		permission mcpPermission
		included   []string
		excluded   []string
	}{
		{
			name:       "basic",
			permission: mcpPermissionBasic,
			included: []string{
				"baby_tracker_get_summary",
				"baby_tracker_list_records",
				"baby_tracker_list_growth_logs",
				"baby_tracker_get_baby",
				"baby_tracker_list_quick_buttons",
			},
			excluded: []string{
				"baby_tracker_create_record",
				"baby_tracker_add_growth_log",
				"baby_tracker_update_baby",
				"baby_tracker_clear_records",
			},
		},
		{
			name:       "advanced",
			permission: mcpPermissionAdvanced,
			included: []string{
				"baby_tracker_create_record",
				"baby_tracker_press_quick_button",
				"baby_tracker_add_growth_log",
				"baby_tracker_record_vaccine",
				"baby_tracker_record_health_followup",
			},
			excluded: []string{
				"baby_tracker_update_baby",
				"baby_tracker_manage_users",
				"baby_tracker_clear_records",
			},
		},
		{
			name:       "full",
			permission: mcpPermissionFull,
			included: []string{
				"baby_tracker_update_baby",
				"baby_tracker_manage_quick_buttons",
				"baby_tracker_update_settings",
				"baby_tracker_manage_users",
				"baby_tracker_clear_records",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			application := newTestApp(t)
			toolNames := listMCPToolsForPermission(t, application, tt.permission)
			for _, name := range tt.included {
				if !toolNames[name] {
					t.Errorf("permission %s is missing tool %q", tt.permission, name)
				}
			}
			for _, name := range tt.excluded {
				if toolNames[name] {
					t.Errorf("permission %s unexpectedly exposes tool %q", tt.permission, name)
				}
			}
		})
	}
}

func TestMCPPermissionEnforcesRuntimeAccess(t *testing.T) {
	t.Run("basic rejects writes", func(t *testing.T) {
		application := newTestApp(t)
		setMCPPermissionForTest(t, application, mcpPermissionBasic)

		_, _, err := application.mcpCreateRecord(context.Background(), nil, mcpCreateRecordInput{
			Type:      "feed",
			SubType:   "formula",
			Timestamp: today().Format("2006-01-02") + " 10:00:00",
		})
		if err == nil || !strings.Contains(err.Error(), "需要进阶权限") {
			t.Fatalf("basic write error = %v, want advanced permission error", err)
		}
		var count int
		if err := application.db.QueryRow("SELECT COUNT(*) FROM records").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("basic permission created %d records, want 0", count)
		}
	})

	t.Run("basic rejects data outside recent window", func(t *testing.T) {
		application := newTestApp(t)
		setMCPPermissionForTest(t, application, mcpPermissionBasic)
		oldDate := today().AddDate(0, 0, -mcpRecentDataDays).Format("2006-01-02")

		_, _, err := application.mcpListRecords(context.Background(), nil, mcpListRecordsInput{Date: oldDate})
		if err == nil || !strings.Contains(err.Error(), "只能访问") {
			t.Fatalf("basic old-date error = %v, want recent-window error", err)
		}

		setMCPPermissionForTest(t, application, mcpPermissionFull)
		if _, _, err := application.mcpListRecords(context.Background(), nil, mcpListRecordsInput{Date: oldDate}); err != nil {
			t.Fatalf("full permission old-date read failed: %v", err)
		}
	})

	t.Run("advanced rejects full management", func(t *testing.T) {
		application := newTestApp(t)
		setMCPPermissionForTest(t, application, mcpPermissionAdvanced)

		_, _, err := application.mcpClearRecords(context.Background(), nil, mcpClearRecordsInput{
			Confirmation: "CLEAR_ALL_RECORDS",
		})
		if err == nil || !strings.Contains(err.Error(), "需要完全权限") {
			t.Fatalf("advanced full-management error = %v, want full permission error", err)
		}
	})

	t.Run("full normalizes old and invalid dates", func(t *testing.T) {
		application := newTestApp(t)
		setMCPPermissionForTest(t, application, mcpPermissionFull)
		oldDate := today().AddDate(0, 0, -mcpRecentDataDays).Format("2006-01-02")
		weight := 5.2

		if _, _, err := application.mcpAddGrowthLog(context.Background(), nil, mcpGrowthLogInput{
			Weight:       &weight,
			RecordedDate: oldDate,
		}); err != nil {
			t.Fatalf("full permission old growth log failed: %v", err)
		}
		if _, _, err := application.mcpAddGrowthLog(context.Background(), nil, mcpGrowthLogInput{
			Weight:       &weight,
			RecordedDate: "2026-1-01",
		}); err == nil {
			t.Fatal("invalid growth date was accepted")
		}
	})
}

func TestMCPRateLimiterUsesFixedWindow(t *testing.T) {
	limiter := newMCPRateLimiter(2, time.Minute)
	start := time.Unix(1000, 0)
	if !limiter.allow("client", start) || !limiter.allow("client", start.Add(time.Second)) {
		t.Fatal("limiter rejected requests inside the allowance")
	}
	if limiter.allow("client", start.Add(2*time.Second)) {
		t.Fatal("limiter accepted a request over the allowance")
	}
	if !limiter.allow("client", start.Add(time.Minute)) {
		t.Fatal("limiter did not reset after its window")
	}
}

func TestMCPConfigSwitchControlsAvailability(t *testing.T) {
	application := newTestApp(t)
	application.mcp = application.newMCPHandler()
	cookie := loginAsAdmin(t, application)

	initial := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/mcp/config", nil), cookie)
	if initial.Code != http.StatusOK {
		t.Fatalf("get MCP config status = %d, body = %s", initial.Code, initial.Body.String())
	}
	var initialPayload struct {
		Enabled         bool   `json:"enabled"`
		Available       bool   `json:"available"`
		PermissionLevel string `json:"permission_level"`
	}
	if err := json.Unmarshal(initial.Body.Bytes(), &initialPayload); err != nil {
		t.Fatal(err)
	}
	if initialPayload.Enabled || initialPayload.Available {
		t.Fatalf("default MCP config = %+v, want all disabled", initialPayload)
	}
	if initialPayload.PermissionLevel != string(mcpPermissionBasic) {
		t.Fatalf("default MCP permission = %q, want basic", initialPayload.PermissionLevel)
	}

	bypassSettings := httptest.NewRequest(http.MethodPut, "/api/settings",
		strings.NewReader(`{"mcp_enabled":"1"}`))
	bypassSettings.Header.Set("Content-Type", "application/json")
	bypassResponse := performRequest(application, bypassSettings, cookie)
	if bypassResponse.Code != http.StatusUnprocessableEntity {
		t.Fatalf("generic settings MCP bypass status = %d, body = %s",
			bypassResponse.Code, bypassResponse.Body.String())
	}
	var bypassPayload apiErrorEnvelope
	if err := json.Unmarshal(bypassResponse.Body.Bytes(), &bypassPayload); err != nil {
		t.Fatal(err)
	}
	if bypassPayload.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("generic settings MCP bypass code = %q, want VALIDATION_ERROR", bypassPayload.Error.Code)
	}
	permissionBypass := httptest.NewRequest(http.MethodPut, "/api/settings",
		strings.NewReader(`{"mcp_permission_level":"full"}`))
	permissionBypass.Header.Set("Content-Type", "application/json")
	permissionBypassResponse := performRequest(application, permissionBypass, cookie)
	if permissionBypassResponse.Code != http.StatusUnprocessableEntity {
		t.Fatalf("generic settings MCP permission bypass status = %d, body = %s",
			permissionBypassResponse.Code, permissionBypassResponse.Body.String())
	}

	newEnableRequest := func() *http.Request {
		request := httptest.NewRequest(http.MethodPut, "/api/mcp/config",
			strings.NewReader(`{"enabled":true}`))
		request.Header.Set("Content-Type", "application/json")
		return request
	}
	configureMCPKey(t, application, "switch-test-key")
	enableResponse := performRequest(application, newEnableRequest(), cookie)
	if enableResponse.Code != http.StatusOK {
		t.Fatalf("enable MCP status = %d, body = %s",
			enableResponse.Code, enableResponse.Body.String())
	}
	var enabledPayload struct {
		Enabled   bool   `json:"enabled"`
		Available bool   `json:"available"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(enableResponse.Body.Bytes(), &enabledPayload); err != nil {
		t.Fatal(err)
	}
	if !enabledPayload.Enabled || !enabledPayload.Available {
		t.Fatalf("enabled MCP config = %+v", enabledPayload)
	}
	if enabledPayload.Message != "MCP 服务已开启" {
		t.Fatalf("enable MCP message = %q", enabledPayload.Message)
	}

	initialize := performRequest(application, mcpInitializeRequest(t, "switch-test-key"), nil)
	if initialize.Code != http.StatusOK {
		t.Fatalf("MCP request after enabling status = %d, body = %s",
			initialize.Code, initialize.Body.String())
	}

	disableRequest := httptest.NewRequest(http.MethodPut, "/api/mcp/config",
		strings.NewReader(`{"enabled":false}`))
	disableRequest.Header.Set("Content-Type", "application/json")
	disableResponse := performRequest(application, disableRequest, cookie)
	if disableResponse.Code != http.StatusOK {
		t.Fatalf("disable MCP status = %d, body = %s",
			disableResponse.Code, disableResponse.Body.String())
	}
	afterDisable := performRequest(application, mcpInitializeRequest(t, "switch-test-key"), nil)
	if afterDisable.Code != http.StatusNotFound {
		t.Fatalf("MCP request after disabling status = %d, want %d",
			afterDisable.Code, http.StatusNotFound)
	}
}

func TestMCPPermissionConfigRequiresFullAccessAcknowledgement(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	request := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/mcp/config", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		return performRequest(application, req, cookie)
	}

	rejected := request(`{"permission_level":"full"}`)
	if rejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("full permission without acknowledgement status = %d, body = %s",
			rejected.Code, rejected.Body.String())
	}

	accepted := request(`{"permission_level":"full","acknowledge_full_access":true}`)
	if accepted.Code != http.StatusOK {
		t.Fatalf("full permission with acknowledgement status = %d, body = %s",
			accepted.Code, accepted.Body.String())
	}
	var payload struct {
		PermissionLevel string `json:"permission_level"`
		Message         string `json:"message"`
		FullAccessWarn  string `json:"full_access_warning"`
	}
	if err := json.Unmarshal(accepted.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.PermissionLevel != string(mcpPermissionFull) {
		t.Fatalf("full permission level = %q", payload.PermissionLevel)
	}
	if payload.Message != "MCP 权限已设为完全" {
		t.Fatalf("full permission message = %q", payload.Message)
	}
	if !strings.Contains(payload.FullAccessWarn, "备份") {
		t.Fatalf("full access warning = %q, want backup guidance", payload.FullAccessWarn)
	}

	downgraded := request(`{"permission_level":"advanced"}`)
	if downgraded.Code != http.StatusOK {
		t.Fatalf("downgrade permission status = %d, body = %s",
			downgraded.Code, downgraded.Body.String())
	}
	if permission, err := application.mcpPermissionLevel(context.Background()); err != nil || permission != mcpPermissionAdvanced {
		t.Fatalf("stored permission = %q, err = %v", permission, err)
	}
}

func TestMCPConfigRejectsNonAdmin(t *testing.T) {
	application := newTestApp(t)
	configureMCPKey(t, application, "")
	result, err := application.db.ExecContext(context.Background(),
		`INSERT INTO users (username, password_hash, nickname, role, status)
		 VALUES ('member', 'unused', '成员', 'user', 'approved')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForUser(t, application, userID)

	request := httptest.NewRequest(http.MethodPut, "/api/mcp/config",
		strings.NewReader(`{"enabled":true}`))
	request.Header.Set("Content-Type", "application/json")
	response := performRequest(application, request, cookie)
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-admin MCP config status = %d, body = %s",
			response.Code, response.Body.String())
	}
	if application.mcpEnabled(context.Background()) {
		t.Fatal("non-admin changed the MCP switch")
	}
}
