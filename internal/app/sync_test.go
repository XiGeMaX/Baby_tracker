package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func putSyncSettingsForTest(
	t *testing.T,
	application *App,
	cookie *http.Cookie,
	payload syncSettings,
) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPut, "/api/sync-settings", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	return performRequest(application, request, cookie)
}

func patchSyncSettingsForTest(
	t *testing.T,
	application *App,
	cookie *http.Cookie,
	body string,
) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPatch, "/api/sync-settings", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	return performRequest(application, request, cookie)
}

func createQuickButtonForTest(t *testing.T, application *App, label string) int64 {
	t.Helper()
	result, err := application.db.ExecContext(context.Background(), `
		INSERT INTO quick_buttons (type, sub_type, label, amount, sort_order, is_active)
		VALUES ('feed', 'formula', ?, 80, 1, 1)`, label)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func recordCountForBaby(t *testing.T, application *App, babyID int64, recordType string) int {
	t.Helper()
	var count int
	if err := application.db.QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM records WHERE baby_id = ? AND type = ?`,
		babyID, recordType).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestSyncSettingsValidationAndNormalization(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")

	tests := []struct {
		name       string
		settings   syncSettings
		wantStatus int
	}{
		{
			name:       "enabled requires record type",
			settings:   syncSettings{Enabled: true, TargetBabyIDs: []int64{secondBabyID}},
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "enabled requires target",
			settings:   syncSettings{Enabled: true, RecordTypes: []string{"feed"}},
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "rejects unsupported type",
			settings:   syncSettings{Enabled: true, RecordTypes: []string{"unknown"}, TargetBabyIDs: []int64{secondBabyID}},
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "rejects missing target",
			settings:   syncSettings{Enabled: true, RecordTypes: []string{"feed"}, TargetBabyIDs: []int64{9999}},
			wantStatus: http.StatusUnprocessableEntity,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := putSyncSettingsForTest(t, application, cookie, test.settings)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s",
					response.Code, test.wantStatus, response.Body.String())
			}
		})
	}

	response := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		RecordTypes:   []string{"feed", "feed", "vaccine"},
		TargetBabyIDs: []int64{1, secondBabyID, secondBabyID},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("valid sync settings status = %d, body = %s", response.Code, response.Body.String())
	}
	var normalized syncSettings
	if err := json.Unmarshal(response.Body.Bytes(), &normalized); err != nil {
		t.Fatal(err)
	}
	if len(normalized.RecordTypes) != 2 ||
		normalized.RecordTypes[0] != "feed" ||
		normalized.RecordTypes[1] != "vaccine" {
		t.Fatalf("normalized record types = %v", normalized.RecordTypes)
	}
	if len(normalized.TargetBabyIDs) != 1 || normalized.TargetBabyIDs[0] != secondBabyID {
		t.Fatalf("normalized target babies = %v, want [%d]", normalized.TargetBabyIDs, secondBabyID)
	}
}

func TestSyncSettingsFollowActiveSourceBaby(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		RecordTypes:   []string{"feed"},
		TargetBabyIDs: []int64{secondBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}

	activate := performRequest(application,
		httptest.NewRequest(http.MethodPost, "/api/babies/"+strconvFormat(secondBabyID)+"/activate", nil),
		cookie)
	if activate.Code != http.StatusOK {
		t.Fatalf("activate target baby status = %d, body = %s", activate.Code, activate.Body.String())
	}
	cookie = sessionCookieFromResponse(t, activate, cookie)

	current := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/sync-settings", nil), cookie)
	if current.Code != http.StatusOK {
		t.Fatalf("load source settings status = %d, body = %s", current.Code, current.Body.String())
	}
	var normalized syncSettings
	if err := json.Unmarshal(current.Body.Bytes(), &normalized); err != nil {
		t.Fatal(err)
	}
	if normalized.Enabled || len(normalized.TargetBabyIDs) != 0 {
		t.Fatalf("settings for former target should be inactive without targets: %+v", normalized)
	}

	invalid := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		RecordTypes:   []string{"feed"},
		TargetBabyIDs: []int64{secondBabyID},
	})
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("source baby as target status = %d, want %d, body = %s",
			invalid.Code, http.StatusUnprocessableEntity, invalid.Body.String())
	}
}

func TestPatchSyncSettingsPreservesUnsubmittedFields(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	thirdBabyID := insertTestBaby(t, application, "三宝")

	configured := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		SyncEdits:     true,
		SyncDeletes:   true,
		RecordTypes:   []string{"feed", "vaccine"},
		TargetBabyIDs: []int64{secondBabyID},
	})
	if configured.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", configured.Code, configured.Body.String())
	}

	patched := patchSyncSettingsForTest(t, application, cookie,
		`{"target_baby_ids":[`+strconvFormat(thirdBabyID)+`]}`)
	if patched.Code != http.StatusOK {
		t.Fatalf("patch sync status = %d, body = %s", patched.Code, patched.Body.String())
	}
	var payload syncSettings
	if err := json.Unmarshal(patched.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Enabled ||
		!payload.SyncEdits ||
		!payload.SyncDeletes ||
		len(payload.RecordTypes) != 2 ||
		len(payload.TargetBabyIDs) != 1 ||
		payload.TargetBabyIDs[0] != thirdBabyID {
		t.Fatalf("patched sync settings = %+v", payload)
	}

	emptyPatch := patchSyncSettingsForTest(t, application, cookie, `{}`)
	if emptyPatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty sync patch status = %d, body = %s",
			emptyPatch.Code, emptyPatch.Body.String())
	}
}

func TestRecordSyncEditsAndDeletesApplyToWholeGroup(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	thirdBabyID := insertTestBaby(t, application, "三宝")
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		SyncEdits:     true,
		SyncDeletes:   true,
		RecordTypes:   []string{"feed"},
		TargetBabyIDs: []int64{secondBabyID, thirdBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}

	created := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/records",
		strings.NewReader(`{"type":"feed","sub_type":"formula","amount":60,"note":"original"}`)), cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("create synced record status = %d, body = %s", created.Code, created.Body.String())
	}
	var createPayload struct {
		RecordID int64 `json:"record_id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createPayload); err != nil {
		t.Fatal(err)
	}
	if createPayload.RecordID == 0 {
		t.Fatal("created record id is empty")
	}
	var groupID int64
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT sync_group_id FROM records WHERE id = ?", createPayload.RecordID).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if groupID != createPayload.RecordID {
		t.Fatalf("source sync group = %d, want source id %d", groupID, createPayload.RecordID)
	}

	updated := performRequest(application, httptest.NewRequest(http.MethodPatch,
		"/api/records/"+strconvFormat(createPayload.RecordID),
		strings.NewReader(`{"amount":90,"note":"edited"}`)), cookie)
	if updated.Code != http.StatusOK {
		t.Fatalf("update synced record status = %d, body = %s", updated.Code, updated.Body.String())
	}
	var updatedCount int
	if err := application.db.QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM records
		WHERE sync_group_id = ? AND amount = 90 AND note = 'edited'`,
		groupID).Scan(&updatedCount); err != nil {
		t.Fatal(err)
	}
	if updatedCount != 3 {
		t.Fatalf("updated records in sync group = %d, want 3", updatedCount)
	}

	var targetRecordID int64
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT id FROM records WHERE sync_group_id = ? AND baby_id = ?",
		groupID, secondBabyID).Scan(&targetRecordID); err != nil {
		t.Fatal(err)
	}
	updatedFromTarget := performRequest(application, httptest.NewRequest(http.MethodPatch,
		"/api/records/"+strconvFormat(targetRecordID)+"?baby_id="+strconvFormat(secondBabyID),
		strings.NewReader(`{"amount":120}`)), cookie)
	if updatedFromTarget.Code != http.StatusOK {
		t.Fatalf("update target record status = %d, body = %s",
			updatedFromTarget.Code, updatedFromTarget.Body.String())
	}
	var amount int
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM records WHERE sync_group_id = ? AND amount = 120",
		groupID).Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if amount != 3 {
		t.Fatalf("records with target edit amount = %d, want 3", amount)
	}

	deleted := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/records/"+strconvFormat(targetRecordID)+"?baby_id="+
			strconvFormat(secondBabyID)+"&date="+today().Format(apiDateLayout), nil), cookie)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete target record status = %d, body = %s", deleted.Code, deleted.Body.String())
	}
	var remaining int
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM records WHERE sync_group_id = ?", groupID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("records remaining after synced delete = %d, want 0", remaining)
	}
}

func TestRecordSyncEditAndDeleteSwitchesStayIndependent(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		RecordTypes:   []string{"feed"},
		TargetBabyIDs: []int64{secondBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}

	created := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/records",
		strings.NewReader(`{"type":"feed","sub_type":"formula","amount":60}`)), cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("create synced record status = %d, body = %s", created.Code, created.Body.String())
	}
	var createPayload struct {
		RecordID int64 `json:"record_id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createPayload); err != nil {
		t.Fatal(err)
	}

	updated := performRequest(application, httptest.NewRequest(http.MethodPatch,
		"/api/records/"+strconvFormat(createPayload.RecordID),
		strings.NewReader(`{"amount":75}`)), cookie)
	if updated.Code != http.StatusOK {
		t.Fatalf("update source record status = %d, body = %s", updated.Code, updated.Body.String())
	}
	var sourceAmount, targetAmount float64
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT amount FROM records WHERE id = ?", createPayload.RecordID).Scan(&sourceAmount); err != nil {
		t.Fatal(err)
	}
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT amount FROM records WHERE baby_id = ? AND type = 'feed'", secondBabyID).Scan(&targetAmount); err != nil {
		t.Fatal(err)
	}
	if sourceAmount != 75 || targetAmount != 60 {
		t.Fatalf("amounts after source-only edit = %.0f/%.0f, want 75/60", sourceAmount, targetAmount)
	}

	deleted := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/records/"+strconvFormat(createPayload.RecordID)+"?date="+today().Format(apiDateLayout), nil), cookie)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete source record status = %d, body = %s", deleted.Code, deleted.Body.String())
	}
	if count := recordCountForBaby(t, application, secondBabyID, "feed"); count != 1 {
		t.Fatalf("target record count after source-only delete = %d, want 1", count)
	}
}

func TestVaccineSyncEditsAndDeletesApplyToWholeGroup(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	thirdBabyID := insertTestBaby(t, application, "三宝")
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		SyncEdits:     true,
		SyncDeletes:   true,
		RecordTypes:   []string{"vaccine"},
		TargetBabyIDs: []int64{secondBabyID, thirdBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}

	created := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/vaccine/record",
		strings.NewReader(`{"vaccine_name":"联动疫苗","dose_index":1,"vaccinated_date":"2025-03-01"}`)),
		cookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("create vaccine status = %d, body = %s", created.Code, created.Body.String())
	}
	var groupID int64
	if err := application.db.QueryRowContext(context.Background(), `
		SELECT sync_group_id FROM vaccine_records
		WHERE baby_id = 1 AND vaccine_name = '联动疫苗' AND dose_index = 1`).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if groupID == 0 {
		t.Fatal("vaccine sync group is empty")
	}

	updated := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/vaccine/record",
		strings.NewReader(`{"vaccine_name":"联动疫苗","dose_index":1,"vaccinated_date":"2025-03-02","note":"updated"}`)),
		cookie)
	if updated.Code != http.StatusCreated {
		t.Fatalf("update vaccine status = %d, body = %s", updated.Code, updated.Body.String())
	}
	var updatedCount int
	if err := application.db.QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM vaccine_records
		WHERE sync_group_id = ? AND vaccinated_date = '2025-03-02' AND note = 'updated'`,
		groupID).Scan(&updatedCount); err != nil {
		t.Fatal(err)
	}
	if updatedCount != 3 {
		t.Fatalf("updated vaccines in sync group = %d, want 3", updatedCount)
	}

	deleted := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/vaccines/records?vaccine_name="+url.QueryEscape("联动疫苗")+"&dose_index=1", nil), cookie)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete vaccine status = %d, body = %s", deleted.Code, deleted.Body.String())
	}
	var remaining int
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM vaccine_records WHERE sync_group_id = ?", groupID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("vaccines remaining after synced delete = %d, want 0", remaining)
	}
}

func TestMCPManageRecordsAndVaccinesRespectSyncSwitches(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	thirdBabyID := insertTestBaby(t, application, "三宝")
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		SyncEdits:     true,
		SyncDeletes:   true,
		RecordTypes:   []string{"feed", "vaccine"},
		TargetBabyIDs: []int64{secondBabyID, thirdBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}
	setMCPPermissionForTest(t, application, mcpPermissionFull)

	_, created, err := application.mcpCreateRecord(context.Background(), nil, mcpCreateRecordInput{
		Type:    "feed",
		SubType: "formula",
		Amount:  floatPointer(40),
	})
	if err != nil {
		t.Fatal(err)
	}
	createdRecordID := intValue(created.Record["id"])
	var groupID int64
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT sync_group_id FROM records WHERE id = ?", createdRecordID).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	_, _, err = application.mcpManageRecords(context.Background(), nil, mcpManageRecordsInput{
		Action:   "update",
		RecordID: createdRecordID,
		Amount:   floatPointer(85),
	})
	if err != nil {
		t.Fatal(err)
	}
	var updatedCount int
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM records WHERE sync_group_id = ? AND amount = 85",
		groupID).Scan(&updatedCount); err != nil {
		t.Fatal(err)
	}
	if updatedCount != 3 {
		t.Fatalf("MCP updated records in sync group = %d, want 3", updatedCount)
	}
	if _, _, err := application.mcpManageRecords(context.Background(), nil, mcpManageRecordsInput{
		Action:   "delete",
		RecordID: createdRecordID,
	}); err != nil {
		t.Fatal(err)
	}
	var recordCount int
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM records WHERE sync_group_id = ?", groupID).Scan(&recordCount); err != nil {
		t.Fatal(err)
	}
	if recordCount != 0 {
		t.Fatalf("MCP records remaining after synced delete = %d, want 0", recordCount)
	}

	_, vaccine, err := application.mcpRecordVaccine(context.Background(), nil, mcpVaccineRecordInput{
		VaccineName:    "MCP联动疫苗",
		DoseIndex:      1,
		VaccinatedDate: "2025-05-01",
	})
	if err != nil {
		t.Fatal(err)
	}
	vaccineRecordID := intValue(vaccine.Record["id"])
	var vaccineGroupID int64
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT sync_group_id FROM vaccine_records WHERE id = ?", vaccineRecordID).Scan(&vaccineGroupID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := application.mcpManageVaccines(context.Background(), nil, mcpManageVaccinesInput{
		Action:      "delete_record",
		VaccineName: "MCP联动疫苗",
		DoseIndex:   1,
	}); err != nil {
		t.Fatal(err)
	}
	var vaccineCount int
	if err := application.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM vaccine_records WHERE sync_group_id = ?",
		vaccineGroupID).Scan(&vaccineCount); err != nil {
		t.Fatal(err)
	}
	if vaccineCount != 0 {
		t.Fatalf("MCP vaccines remaining after synced delete = %d, want 0", vaccineCount)
	}
}

func TestCreateRecordSyncCoversWebQuickHAVaccineAndMCP(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	thirdBabyID := insertTestBaby(t, application, "三宝")
	recordTypes := []string{"feed", "excrete", "supplement", "symptom", "vaccine"}
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		RecordTypes:   recordTypes,
		TargetBabyIDs: []int64{secondBabyID, thirdBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}

	t.Run("web records sync every configured type", func(t *testing.T) {
		for _, recordType := range []string{"feed", "excrete", "supplement", "symptom"} {
			subType := map[string]string{
				"feed":       "formula",
				"excrete":    "urine",
				"supplement": "vitamin_d",
				"symptom":    "rash",
			}[recordType]
			body := `{"type":"` + recordType + `","sub_type":"` + subType + `"}`
			response := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/records",
				strings.NewReader(body)), cookie)
			if response.Code != http.StatusCreated {
				t.Fatalf("create %s status = %d, body = %s", recordType, response.Code, response.Body.String())
			}
			var payload struct {
				RecordID        int64   `json:"record_id"`
				SyncedBabyIDs   []int64 `json:"synced_baby_ids"`
				SyncedRecordIDs []int64 `json:"synced_record_ids"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.RecordID == 0 || len(payload.SyncedBabyIDs) != 2 || len(payload.SyncedRecordIDs) != 2 {
				t.Fatalf("%s sync payload = %+v", recordType, payload)
			}
			for _, babyID := range []int64{1, secondBabyID, thirdBabyID} {
				if count := recordCountForBaby(t, application, babyID, recordType); count != 1 {
					t.Fatalf("%s count for baby %d = %d, want 1", recordType, babyID, count)
				}
			}
		}
	})

	t.Run("quick button syncs", func(t *testing.T) {
		buttonID := createQuickButtonForTest(t, application, "测试快捷喂养")
		response := performRequest(application, httptest.NewRequest(http.MethodPost,
			"/api/quick-record/"+strconvFormat(buttonID), strings.NewReader(`{}`)), cookie)
		if response.Code != http.StatusCreated {
			t.Fatalf("quick record status = %d, body = %s", response.Code, response.Body.String())
		}
		if !strings.Contains(response.Body.String(), `"synced_baby_ids"`) {
			t.Fatalf("quick record missing sync payload: %s", response.Body.String())
		}
		if count := recordCountForBaby(t, application, secondBabyID, "feed"); count < 2 {
			t.Fatalf("quick record target feed count = %d, want at least 2", count)
		}
	})

	t.Run("HA button syncs selected baby", func(t *testing.T) {
		buttonID := createQuickButtonForTest(t, application, "HA 测试喂养")
		if _, err := application.db.ExecContext(context.Background(), `
			INSERT INTO settings (key, value) VALUES ('ha_api_key', 'ha-test-key')
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost,
			"/api/ha/button/"+strconvFormat(buttonID)+"?baby_id="+strconvFormat(secondBabyID), nil)
		request.Header.Set("Authorization", "Bearer ha-test-key")
		response := performRequest(application, request, cookie)
		if response.Code != http.StatusOK {
			t.Fatalf("HA button status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload struct {
			Attributes map[string]any `json:"attributes"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if intValue(payload.Attributes["baby_id"]) != secondBabyID {
			t.Fatalf("HA baby_id = %v, want %d", payload.Attributes["baby_id"], secondBabyID)
		}
		if _, ok := payload.Attributes["synced_record_ids"]; !ok {
			t.Fatalf("HA response missing synced_record_ids: %+v", payload.Attributes)
		}
		if count := recordCountForBaby(t, application, thirdBabyID, "feed"); count < 2 {
			t.Fatalf("HA target feed count = %d, want at least 2", count)
		}
	})

	t.Run("web vaccine syncs", func(t *testing.T) {
		response := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/vaccine/record",
			strings.NewReader(`{"vaccine_name":"测试疫苗","dose_index":1,"vaccinated_date":"2025-03-01"}`)),
			cookie)
		if response.Code != http.StatusCreated {
			t.Fatalf("vaccine status = %d, body = %s", response.Code, response.Body.String())
		}
		var count int
		if err := application.db.QueryRowContext(context.Background(),
			"SELECT COUNT(*) FROM vaccine_records WHERE vaccine_name = '测试疫苗'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 3 {
			t.Fatalf("synced vaccine rows = %d, want 3", count)
		}
	})

	t.Run("vaccine re-record only updates source", func(t *testing.T) {
		response := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/vaccine/record",
			strings.NewReader(`{"vaccine_name":"测试疫苗","dose_index":1,"vaccinated_date":"2025-03-02","note":"source update"}`)),
			cookie)
		if response.Code != http.StatusCreated {
			t.Fatalf("vaccine update status = %d, body = %s", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), `"synced_baby_ids"`) {
			t.Fatalf("vaccine update unexpectedly synced: %s", response.Body.String())
		}
		var sourceDate, secondDate, thirdDate string
		if err := application.db.QueryRowContext(context.Background(),
			"SELECT vaccinated_date FROM vaccine_records WHERE baby_id = 1 AND vaccine_name = '测试疫苗' AND dose_index = 1").
			Scan(&sourceDate); err != nil {
			t.Fatal(err)
		}
		if err := application.db.QueryRowContext(context.Background(),
			"SELECT vaccinated_date FROM vaccine_records WHERE baby_id = ? AND vaccine_name = '测试疫苗' AND dose_index = 1",
			secondBabyID).Scan(&secondDate); err != nil {
			t.Fatal(err)
		}
		if err := application.db.QueryRowContext(context.Background(),
			"SELECT vaccinated_date FROM vaccine_records WHERE baby_id = ? AND vaccine_name = '测试疫苗' AND dose_index = 1",
			thirdBabyID).Scan(&thirdDate); err != nil {
			t.Fatal(err)
		}
		if sourceDate != "2025-03-02" || secondDate != "2025-03-01" || thirdDate != "2025-03-01" {
			t.Fatalf("vaccine dates after source update = %s/%s/%s", sourceDate, secondDate, thirdDate)
		}
	})

	t.Run("vaccine does not overwrite existing target dose", func(t *testing.T) {
		if _, err := application.db.ExecContext(context.Background(), `
			INSERT INTO vaccine_records (baby_id, vaccine_name, dose_index, vaccinated_date, note)
			VALUES (?, '独立疫苗', 1, '2024-12-01', 'target copy')`, secondBabyID); err != nil {
			t.Fatal(err)
		}
		response := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/vaccine/record",
			strings.NewReader(`{"vaccine_name":"独立疫苗","dose_index":1,"vaccinated_date":"2025-04-01"}`)),
			cookie)
		if response.Code != http.StatusCreated {
			t.Fatalf("independent vaccine status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload struct {
			SyncedBabyIDs []int64 `json:"synced_baby_ids"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.SyncedBabyIDs) != 1 || payload.SyncedBabyIDs[0] != thirdBabyID {
			t.Fatalf("synced babies = %v, want [%d]", payload.SyncedBabyIDs, thirdBabyID)
		}
		var secondDate string
		if err := application.db.QueryRowContext(context.Background(),
			"SELECT vaccinated_date FROM vaccine_records WHERE baby_id = ? AND vaccine_name = '独立疫苗'",
			secondBabyID).Scan(&secondDate); err != nil {
			t.Fatal(err)
		}
		if secondDate != "2024-12-01" {
			t.Fatalf("existing target vaccine date = %s, want 2024-12-01", secondDate)
		}
	})

	t.Run("MCP create record syncs selected baby", func(t *testing.T) {
		setMCPPermissionForTest(t, application, mcpPermissionAdvanced)
		_, output, err := application.mcpCreateRecord(context.Background(), nil, mcpCreateRecordInput{
			BabyID:  secondBabyID,
			Type:    "feed",
			SubType: "formula",
			Amount:  floatPointer(45),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(output.SyncedBabyIDs) != 1 || output.SyncedBabyIDs[0] != thirdBabyID {
			t.Fatalf("MCP synced babies = %v, want [%d]", output.SyncedBabyIDs, thirdBabyID)
		}
		if len(output.SyncedRecordIDs) != 1 {
			t.Fatalf("MCP synced record IDs = %v", output.SyncedRecordIDs)
		}
	})
}

func TestCreateRecordSyncRollsBackOnTargetFailure(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	settings := putSyncSettingsForTest(t, application, cookie, syncSettings{
		Enabled:       true,
		RecordTypes:   []string{"feed"},
		TargetBabyIDs: []int64{secondBabyID},
	})
	if settings.Code != http.StatusOK {
		t.Fatalf("configure sync status = %d, body = %s", settings.Code, settings.Body.String())
	}
	if _, err := application.db.ExecContext(context.Background(), `
		CREATE TRIGGER fail_synced_record
		BEFORE INSERT ON records
		WHEN NEW.baby_id = `+strconvFormat(secondBabyID)+`
		BEGIN
			SELECT RAISE(ABORT, 'forced target failure');
		END`); err != nil {
		t.Fatal(err)
	}

	response := performRequest(application, httptest.NewRequest(http.MethodPost, "/api/records",
		strings.NewReader(`{"type":"feed","sub_type":"formula","amount":60}`)), cookie)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("forced sync failure status = %d, body = %s", response.Code, response.Body.String())
	}
	if count := tableCount(t, application, "records"); count != 0 {
		t.Fatalf("records after rollback = %d, want 0", count)
	}
}

func floatPointer(value float64) *float64 {
	return &value
}
