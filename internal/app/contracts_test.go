package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestJSONContractsRejectUnknownTrailingAndMalformedInput(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	tests := []struct {
		name string
		path string
		body string
	}{
		{
			name: "unknown field",
			path: "/api/records",
			body: `{"type":"feed","sub_type":"formula","unexpected":true}`,
		},
		{
			name: "trailing document",
			path: "/api/records",
			body: `{"type":"feed","sub_type":"formula"} {"type":"feed","sub_type":"water"}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performJSONRequest(t, application, cookie, http.MethodPost, test.path, test.body)
			assertAPIError(t, response, http.StatusBadRequest, "INVALID_REQUEST")
		})
	}

	buttonID := createQuickButtonForTest(t, application, "契约测试按钮")
	response := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/quick-record/"+strconv.FormatInt(buttonID, 10), `{"timestamp":`)
	assertAPIError(t, response, http.StatusBadRequest, "INVALID_REQUEST")
	if count := tableCount(t, application, "records"); count != 0 {
		t.Fatalf("records after rejected JSON = %d, want 0", count)
	}

	invalidBoolean := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/quick-buttons",
		`{"type":"feed","sub_type":"formula","label":"非法布尔","is_active":2}`)
	assertAPIError(t, invalidBoolean, http.StatusBadRequest, "INVALID_REQUEST")
}

func TestAPI404And405UseJSONErrors(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	unknownGet := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil), cookie)
	assertAPIError(t, unknownGet, http.StatusNotFound, "NOT_FOUND")

	unknownPost := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/does-not-exist", `{"value":true}`)
	assertAPIError(t, unknownPost, http.StatusNotFound, "NOT_FOUND")

	wrongMethod := performRequest(application,
		httptest.NewRequest(http.MethodPatch, "/api/auth/login", nil), nil)
	assertAPIError(t, wrongMethod, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
}

func TestAPIContentTypeAndBodyLimits(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	plainText := newJSONRequest(http.MethodPost, "/api/auth/login",
		`{"username":"admin","password":"admin123"}`)
	plainText.Header.Set("Content-Type", "text/plain")
	plainTextResponse := performRequest(application, plainText, nil)
	assertAPIError(t, plainTextResponse, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE")

	withParameters := newJSONRequest(http.MethodPost, "/api/auth/login",
		`{"username":"missing-user","password":"admin123"}`)
	withParameters.Header.Set("Content-Type", "application/json; charset=utf-8")
	withParametersResponse := performRequest(application, withParameters, nil)
	assertAPIError(t, withParametersResponse, http.StatusUnauthorized, "UNAUTHORIZED")

	oversized := httptest.NewRequest(http.MethodPost, "/api/auth/register",
		strings.NewReader(strings.Repeat(" ", int(jsonBodyLimit)+1)))
	oversized.Header.Set("Content-Type", "application/json")
	oversizedResponse := performRequest(application, oversized, nil)
	assertAPIError(t, oversizedResponse, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")

	restore := httptest.NewRequest(http.MethodPost, "/api/backup/restore",
		strings.NewReader(`{"version":4}`))
	restore.Header.Set("Content-Type", "application/json")
	restoreResponse := performRequest(application, restore, cookie)
	assertAPIError(t, restoreResponse, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE")
}

func TestMultipartBodyLimitReturnsPayloadTooLarge(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	request := httptest.NewRequest(http.MethodPost, "/api/backup/restore", maxBytesErrorReader{})
	request.Header.Set("Content-Type", "multipart/form-data; boundary=test")
	response := performRequest(application, request, cookie)
	assertAPIError(t, response, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
}

type maxBytesErrorReader struct{}

func (maxBytesErrorReader) Read([]byte) (int, error) {
	return 0, &http.MaxBytesError{Limit: 64 << 20}
}

func TestValidationErrorsDoNotWriteInvalidRecords(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	tests := []struct {
		name string
		body string
	}{
		{
			name: "negative amount",
			body: `{"type":"feed","sub_type":"formula","amount":-1}`,
		},
		{
			name: "invalid timestamp",
			body: `{"type":"feed","sub_type":"formula","timestamp":"2026-12-06"}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performJSONRequest(t, application, cookie, http.MethodPost, "/api/records", test.body)
			assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
		})
	}
	if count := tableCount(t, application, "records"); count != 0 {
		t.Fatalf("records after invalid records = %d, want 0", count)
	}

	response := performJSONRequest(t, application, cookie, http.MethodPost, "/api/babies",
		`{"name":"超重","weight":50}`)
	assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
}

func TestListPaginationPartialUpdateAndBooleanDTO(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	var recordIDs []int64
	for _, amount := range []int{60, 90} {
		response := performJSONRequest(t, application, cookie, http.MethodPost, "/api/records",
			fmt.Sprintf(`{"type":"feed","sub_type":"formula","amount":%d,"note":"keep"}`, amount))
		if response.Code != http.StatusCreated {
			t.Fatalf("create record status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload struct {
			RecordID int64 `json:"record_id"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		recordIDs = append(recordIDs, payload.RecordID)
	}

	pageResponse := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records?page=1&pageSize=1", nil), cookie)
	if pageResponse.Code != http.StatusOK {
		t.Fatalf("paginated records status = %d, body = %s", pageResponse.Code, pageResponse.Body.String())
	}
	var page paginatedResponse[recordDTO]
	if err := json.Unmarshal(pageResponse.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Pagination.Page != 1 || page.Pagination.PageSize != 1 ||
		page.Pagination.TotalItems != 2 || page.Pagination.TotalPages != 2 {
		t.Fatalf("pagination = %+v, data = %+v", page.Pagination, page.Data)
	}

	patchResponse := performJSONRequest(t, application, cookie, http.MethodPatch,
		"/api/records/"+strconv.FormatInt(recordIDs[0], 10), `{"note":"patched"}`)
	if patchResponse.Code != http.StatusOK {
		t.Fatalf("patch record status = %d, body = %s", patchResponse.Code, patchResponse.Body.String())
	}
	getResponse := performRequest(application, httptest.NewRequest(http.MethodGet,
		"/api/records/"+strconv.FormatInt(recordIDs[0], 10), nil), cookie)
	var patched recordDTO
	if err := json.Unmarshal(getResponse.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Note != "patched" || patched.Amount == nil || *patched.Amount != 60 {
		t.Fatalf("patched record = %+v, want preserved amount 60 and note patched", patched)
	}

	buttonID := createQuickButtonForTest(t, application, "布尔字段按钮")
	buttonResponse := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/quick-buttons?pageSize=200", nil), cookie)
	if buttonResponse.Code != http.StatusOK {
		t.Fatalf("quick buttons status = %d, body = %s", buttonResponse.Code, buttonResponse.Body.String())
	}
	var buttons paginatedResponse[quickButtonDTO]
	if err := json.Unmarshal(buttonResponse.Body.Bytes(), &buttons); err != nil {
		t.Fatal(err)
	}
	var found bool
	var active bool
	for _, button := range buttons.Data {
		if button.ID == buttonID {
			found = true
			active = button.IsActive
			break
		}
	}
	if !found || !active || !strings.Contains(buttonResponse.Body.String(), `"is_active":true`) {
		t.Fatalf("quick button boolean contract is invalid: %s", buttonResponse.Body.String())
	}
}

func TestPaginationRejectsOffsetOverflow(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	response := performRequest(application, httptest.NewRequest(http.MethodGet,
		"/api/records?page=9223372036854775807&pageSize=50", nil), cookie)
	assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
}

func TestRecentRecordsPaginationAndLimits(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	for index := 1; index <= 55; index++ {
		timestamp := base.Add(time.Duration(index) * time.Minute).Format(apiTimestampLayout)
		if _, err := application.db.ExecContext(t.Context(),
			`INSERT INTO records (baby_id, type, sub_type, amount, timestamp)
			 VALUES (1, 'feed', 'formula', ?, ?)`,
			index, timestamp); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name        string
		path        string
		wantStatus  int
		wantLength  int
		wantTotal   int
		wantFirst   float64
		wantHasMore bool
	}{
		{
			name:        "default limit",
			path:        "/api/records/recent",
			wantStatus:  http.StatusOK,
			wantLength:  10,
			wantTotal:   50,
			wantFirst:   55,
			wantHasMore: true,
		},
		{
			name:        "offset within cap",
			path:        "/api/records/recent?limit=10&offset=40",
			wantStatus:  http.StatusOK,
			wantLength:  10,
			wantTotal:   50,
			wantFirst:   15,
			wantHasMore: false,
		},
		{
			name:        "limit is clamped to remaining cap",
			path:        "/api/records/recent?limit=10&offset=45",
			wantStatus:  http.StatusOK,
			wantLength:  5,
			wantTotal:   50,
			wantFirst:   10,
			wantHasMore: false,
		},
		{
			name:        "offset beyond cap is empty",
			path:        "/api/records/recent?limit=10&offset=50",
			wantStatus:  http.StatusOK,
			wantLength:  0,
			wantTotal:   50,
			wantHasMore: false,
		},
		{
			name:       "zero limit",
			path:       "/api/records/recent?limit=0",
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "limit above maximum",
			path:       "/api/records/recent?limit=51",
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "negative offset",
			path:       "/api/records/recent?offset=-1",
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "non-numeric limit",
			path:       "/api/records/recent?limit=many",
			wantStatus: http.StatusUnprocessableEntity,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(application,
				httptest.NewRequest(http.MethodGet, test.path, nil), cookie)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s",
					response.Code, test.wantStatus, response.Body.String())
			}
			if test.wantStatus != http.StatusOK {
				return
			}
			var payload recentRecordsResponse
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload.Data) != test.wantLength {
				t.Fatalf("data length = %d, want %d", len(payload.Data), test.wantLength)
			}
			if payload.Total != test.wantTotal {
				t.Fatalf("total = %d, want %d", payload.Total, test.wantTotal)
			}
			if payload.HasMore != test.wantHasMore {
				t.Fatalf("has_more = %t, want %t", payload.HasMore, test.wantHasMore)
			}
			if test.wantLength > 0 {
				if payload.Data[0].Amount == nil || *payload.Data[0].Amount != test.wantFirst {
					t.Fatalf("first amount = %v, want %.0f", payload.Data[0].Amount, test.wantFirst)
				}
			}
		})
	}
}

func TestIdempotencyReplayMismatchAndInFlightConflict(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	ctx := context.Background()

	const body = `{"type":"feed","sub_type":"formula","amount":75}`
	first := newJSONRequest(http.MethodPost, "/api/records", body)
	first.Header.Set("Idempotency-Key", "contract-replay")
	firstResponse := performRequest(application, first, cookie)
	if firstResponse.Code != http.StatusCreated {
		t.Fatalf("first idempotent request status = %d, body = %s",
			firstResponse.Code, firstResponse.Body.String())
	}

	replay := newJSONRequest(http.MethodPost, "/api/records", body)
	replay.Header.Set("Idempotency-Key", "contract-replay")
	replayResponse := performRequest(application, replay, cookie)
	if replayResponse.Code != http.StatusCreated {
		t.Fatalf("replayed request status = %d, body = %s",
			replayResponse.Code, replayResponse.Body.String())
	}
	if replayResponse.Header().Get(idempotencyResponseHeader) != "true" {
		t.Fatalf("replay header = %q, want true", replayResponse.Header().Get(idempotencyResponseHeader))
	}
	if count := tableCount(t, application, "records"); count != 1 {
		t.Fatalf("records after replay = %d, want 1", count)
	}

	mismatch := newJSONRequest(http.MethodPost, "/api/records",
		`{"type":"feed","sub_type":"formula","amount":90}`)
	mismatch.Header.Set("Idempotency-Key", "contract-replay")
	mismatchResponse := performRequest(application, mismatch, cookie)
	assertAPIError(t, mismatchResponse, http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REUSED")

	admin, err := application.queryOne(ctx, "SELECT id FROM users WHERE username = 'admin'")
	if err != nil {
		t.Fatal(err)
	}
	inFlightBody := `{"type":"feed","sub_type":"formula","amount":45}`
	inFlightRequest := newJSONRequest(http.MethodPost, "/api/records", inFlightBody)
	inFlightRequest.Header.Set("Idempotency-Key", "contract-in-flight")
	actor := fmt.Sprintf("user:%d", userID(admin))
	claimed, err := application.claimIdempotencyKey(
		ctx,
		actor,
		"contract-in-flight",
		inFlightRequest.Method,
		inFlightRequest.URL.RequestURI(),
		idempotencyRequestHash(inFlightRequest, []byte(inFlightBody)),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !claimed {
		t.Fatal("failed to claim in-flight idempotency fixture")
	}
	inFlightResponse := performRequest(application, inFlightRequest, cookie)
	assertAPIError(t, inFlightResponse, http.StatusConflict, "IDEMPOTENCY_REQUEST_IN_PROGRESS")
}

func TestIdempotencyFinalizesDetachedFromCanceledRequest(t *testing.T) {
	application := newTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodPost, "/api/records", nil).WithContext(ctx)
	request.RemoteAddr = "203.0.113.20:40000"
	request.Header.Set("Idempotency-Key", "canceled-finalize")
	response := httptest.NewRecorder()

	application.runIdempotentJSON(response, request, []byte(`{"nonce":"a"}`),
		func(target http.ResponseWriter) {
			cancel()
			writeJSON(target, http.StatusCreated, map[string]any{"message": "created"})
		})

	if response.Code != http.StatusCreated {
		t.Fatalf("canceled idempotent response status = %d, body = %s",
			response.Code, response.Body.String())
	}
	var state string
	var status int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT state, response_status FROM idempotency_keys WHERE key = 'canceled-finalize'`,
	).Scan(&state, &status); err != nil {
		t.Fatal(err)
	}
	if state != "succeeded" || status != http.StatusCreated {
		t.Fatalf("finalized idempotency state = %q/%d, want succeeded/%d",
			state, status, http.StatusCreated)
	}
}

func TestIdempotencyReleasesFailedResponsesForRetry(t *testing.T) {
	application := newTestApp(t)
	request := httptest.NewRequest(http.MethodPost, "/api/records", nil)
	request.RemoteAddr = "203.0.113.21:40000"
	request.Header.Set("Idempotency-Key", "failed-retry")

	failed := httptest.NewRecorder()
	application.runIdempotentJSON(failed, request, []byte(`{"nonce":"a"}`),
		func(target http.ResponseWriter) {
			writeValidationError(target, "temporary validation failure", nil)
		})
	if failed.Code != http.StatusUnprocessableEntity {
		t.Fatalf("failed idempotent response status = %d", failed.Code)
	}
	var failedRows int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM idempotency_keys WHERE key = 'failed-retry'`,
	).Scan(&failedRows); err != nil {
		t.Fatal(err)
	}
	if failedRows != 0 {
		t.Fatalf("failed idempotency rows = %d, want 0", failedRows)
	}

	retried := httptest.NewRecorder()
	application.runIdempotentJSON(retried, request, []byte(`{"nonce":"a"}`),
		func(target http.ResponseWriter) {
			writeJSON(target, http.StatusCreated, map[string]any{"message": "created"})
		})
	if retried.Code != http.StatusCreated {
		t.Fatalf("retried idempotent response status = %d, body = %s",
			retried.Code, retried.Body.String())
	}
	if retried.Header().Get(idempotencyResponseHeader) != "" {
		t.Fatal("first successful retry was unexpectedly replayed")
	}
}

func TestStaleInProgressIdempotencyKeyCanBeReclaimed(t *testing.T) {
	application := newTestApp(t)
	request := httptest.NewRequest(http.MethodPost, "/api/records", nil)
	request.RemoteAddr = "203.0.113.22:40000"
	actor := "ip:203.0.113.22"
	const key = "stale-in-progress"
	hash := idempotencyRequestHash(request, []byte(`{"nonce":"a"}`))

	claimed, err := application.claimIdempotencyKey(
		t.Context(), actor, key, request.Method, idempotencyRequestURI(request), hash,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !claimed {
		t.Fatal("initial stale-key fixture was not claimed")
	}
	if _, err := application.db.ExecContext(t.Context(), `
		UPDATE idempotency_keys SET created_at = ? WHERE actor = ? AND key = ?`,
		time.Now().Add(-idempotencyInProgressTimeout-time.Second).Format(apiTimestampLayout),
		actor, key,
	); err != nil {
		t.Fatal(err)
	}

	reclaimed, err := application.claimIdempotencyKey(
		t.Context(), actor, key, request.Method, idempotencyRequestURI(request), hash,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reclaimed {
		t.Fatal("stale in-progress key was not reclaimed")
	}
}

func TestIdempotencyURIRedactsAPIKey(t *testing.T) {
	application := newTestApp(t)
	const apiKey = "contract-api-secret"
	if _, err := application.db.ExecContext(t.Context(), `
		INSERT INTO settings (key, value) VALUES ('ha_api_key', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, apiKey); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost,
		"/api/ha/button/1?api_key="+url.QueryEscape(apiKey)+"&baby_id=1", nil)
	request.Header.Set("Idempotency-Key", "redacted-api-key")
	response := performRequest(application, request, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("HA idempotent request status = %d, body = %s", response.Code, response.Body.String())
	}

	var storedURI string
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT request_uri FROM idempotency_keys WHERE key = 'redacted-api-key'`).Scan(&storedURI); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedURI, apiKey) {
		t.Fatalf("stored idempotency URI contains API key: %s", storedURI)
	}
	parsed, err := url.Parse(storedURI)
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Query().Get("api_key"); got != "[REDACTED]" {
		t.Fatalf("redacted api_key = %q, URI = %s", got, storedURI)
	}
}

func TestHAIdempotencyHashIncludesRequestBody(t *testing.T) {
	application := newTestApp(t)
	const apiKey = "ha-body-secret"
	if _, err := application.db.ExecContext(t.Context(), `
		INSERT INTO settings (key, value) VALUES ('ha_api_key', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, apiKey); err != nil {
		t.Fatal(err)
	}

	press := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost,
			"/api/ha/button/1?api_key="+url.QueryEscape(apiKey), strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", "ha-body-key")
		return performRequest(application, request, nil)
	}

	first := press(`{"source":"first"}`)
	if first.Code != http.StatusOK {
		t.Fatalf("first HA idempotent request status = %d, body = %s",
			first.Code, first.Body.String())
	}
	reused := press(`{"source":"second"}`)
	assertAPIError(t, reused, http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REUSED")
	if count := tableCount(t, application, "records"); count != 1 {
		t.Fatalf("HA records after reused key = %d, want 1", count)
	}
}

func TestLegacyIdempotencySecretsAreRemoved(t *testing.T) {
	application := newTestApp(t)
	insert := func(actor, key, requestURI string) {
		t.Helper()
		if _, err := application.db.ExecContext(t.Context(), `
			INSERT INTO idempotency_keys
				(actor, key, method, request_uri, request_hash, state, created_at, expires_at)
			VALUES (?, ?, 'POST', ?, 'hash', 'succeeded', ?, ?)`,
			actor, key, requestURI,
			time.Now().Format(apiTimestampLayout),
			time.Now().Add(idempotencyRetention).Format(apiTimestampLayout),
		); err != nil {
			t.Fatal(err)
		}
	}

	insert("token:legacy", "sensitive", "/api/ha/button/1?api_key=legacy-secret")
	insert("token:legacy", "benign", "/api/ha/button/1?baby_id=1")
	if err := scrubLegacyIdempotencySecrets(t.Context(), application.db); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM idempotency_keys
		WHERE actor = 'token:legacy'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("idempotency rows after scrub = %d, want 1", count)
	}
	var key string
	if err := application.db.QueryRowContext(t.Context(), `
		SELECT key FROM idempotency_keys
		WHERE actor = 'token:legacy'`).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if key != "benign" {
		t.Fatalf("remaining idempotency key = %q, want benign", key)
	}
}

func TestExpiredIdempotencyKeyCanBeReclaimed(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	const body = `{"type":"feed","sub_type":"formula","amount":55}`

	first := newJSONRequest(http.MethodPost, "/api/records", body)
	first.Header.Set("Idempotency-Key", "expired-key")
	if response := performRequest(application, first, cookie); response.Code != http.StatusCreated {
		t.Fatalf("first request status = %d, body = %s", response.Code, response.Body.String())
	}
	if _, err := application.db.ExecContext(t.Context(), `
		UPDATE idempotency_keys
		SET expires_at = ?
		WHERE key = 'expired-key'`,
		time.Now().Add(-time.Minute).Format(apiTimestampLayout)); err != nil {
		t.Fatal(err)
	}

	retry := newJSONRequest(http.MethodPost, "/api/records", body)
	retry.Header.Set("Idempotency-Key", "expired-key")
	response := performRequest(application, retry, cookie)
	if response.Code != http.StatusCreated {
		t.Fatalf("retry with expired key status = %d, body = %s",
			response.Code, response.Body.String())
	}
	if response.Header().Get(idempotencyResponseHeader) != "" {
		t.Fatalf("expired key unexpectedly replayed: %q",
			response.Header().Get(idempotencyResponseHeader))
	}
	if count := tableCount(t, application, "records"); count != 2 {
		t.Fatalf("records after expired-key reclaim = %d, want 2", count)
	}
}

func TestLoginRateLimitAndSessionVersionInvalidation(t *testing.T) {
	t.Run("login rate limit", func(t *testing.T) {
		application := newTestApp(t)
		for attempt := 1; attempt <= loginMaxFailures; attempt++ {
			response := attemptLogin(t, application, "admin", "wrong-password")
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("failed login %d status = %d, body = %s",
					attempt, response.Code, response.Body.String())
			}
		}
		blocked := attemptLogin(t, application, "admin", "admin123")
		assertAPIError(t, blocked, http.StatusTooManyRequests, "RATE_LIMITED")
		if blocked.Header().Get("Retry-After") == "" {
			t.Fatal("rate-limited login response is missing Retry-After")
		}
	})

	t.Run("password reset invalidates old cookie", func(t *testing.T) {
		application := newTestApp(t)
		oldCookie := loginAsAdmin(t, application)
		admin, err := application.queryOne(t.Context(), "SELECT id FROM users WHERE username = 'admin'")
		if err != nil {
			t.Fatal(err)
		}
		adminID := userID(admin)
		reset := performJSONRequest(t, application, oldCookie, http.MethodPatch,
			"/api/users/"+strconv.FormatInt(adminID, 10), `{"password":"123456"}`)
		if reset.Code != http.StatusOK {
			t.Fatalf("reset password status = %d, body = %s", reset.Code, reset.Body.String())
		}
		newCookie := sessionCookieFromResponse(t, reset, oldCookie)

		oldSession := performRequest(application,
			httptest.NewRequest(http.MethodGet, "/api/records/today", nil), oldCookie)
		assertAPIError(t, oldSession, http.StatusUnauthorized, "UNAUTHORIZED")

		missingUser := performJSONRequest(t, application, newCookie, http.MethodPatch,
			"/api/users/999999", `{"status":"approved"}`)
		assertAPIError(t, missingUser, http.StatusNotFound, "NOT_FOUND")
	})
}

func TestStableVaccineAndHealthDeletePathsUseQueryParameters(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	date := today().Format(apiDateLayout)

	vaccineCreate := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/vaccines/records",
		fmt.Sprintf(`{"vaccine_name":"contract-vaccine","dose_index":1,"vaccinated_date":%q}`, date))
	if vaccineCreate.Code != http.StatusCreated {
		t.Fatalf("stable vaccine create status = %d, body = %s",
			vaccineCreate.Code, vaccineCreate.Body.String())
	}
	vaccineDelete := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/vaccines/records?vaccine_name=contract-vaccine&dose_index=1", nil), cookie)
	if vaccineDelete.Code != http.StatusOK {
		t.Fatalf("stable vaccine delete status = %d, body = %s",
			vaccineDelete.Code, vaccineDelete.Body.String())
	}

	healthCreate := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/health-followups/records",
		fmt.Sprintf(`{"label":"contract-followup","completed_date":%q}`, date))
	if healthCreate.Code != http.StatusCreated {
		t.Fatalf("stable health create status = %d, body = %s",
			healthCreate.Code, healthCreate.Body.String())
	}
	healthDelete := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/health-followups/records?label=contract-followup", nil), cookie)
	if healthDelete.Code != http.StatusOK {
		t.Fatalf("stable health delete status = %d, body = %s",
			healthDelete.Code, healthDelete.Body.String())
	}
}

func TestExplicitBabyScopeAppliesToWriteResponsesAndDateValidation(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	secondBabyID := insertTestBaby(t, application, "二宝")
	date := today().Format(apiDateLayout)

	create := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/records?baby_id="+strconv.FormatInt(secondBabyID, 10),
		`{"type":"feed","sub_type":"formula","amount":90}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create explicit-baby record status = %d, body = %s",
			create.Code, create.Body.String())
	}
	var created struct {
		RecordID    int64   `json:"record_id"`
		TotalFeedML float64 `json:"total_feed_ml"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.RecordID == 0 || created.TotalFeedML != 90 {
		t.Fatalf("explicit-baby create payload = %+v", created)
	}

	defaultSummary := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records/today", nil), cookie)
	var defaultPayload struct {
		TotalFeedML float64 `json:"total_feed_ml"`
	}
	if err := json.Unmarshal(defaultSummary.Body.Bytes(), &defaultPayload); err != nil {
		t.Fatal(err)
	}
	if defaultPayload.TotalFeedML != 0 {
		t.Fatalf("default summary total = %v, want 0", defaultPayload.TotalFeedML)
	}

	explicitSummary := performRequest(application, httptest.NewRequest(http.MethodGet,
		"/api/records/today?baby_id="+strconv.FormatInt(secondBabyID, 10), nil), cookie)
	var explicitPayload struct {
		TotalFeedML float64 `json:"total_feed_ml"`
	}
	if err := json.Unmarshal(explicitSummary.Body.Bytes(), &explicitPayload); err != nil {
		t.Fatal(err)
	}
	if explicitPayload.TotalFeedML != 90 {
		t.Fatalf("explicit summary total = %v, want 90", explicitPayload.TotalFeedML)
	}

	explicitRecent := performRequest(application, httptest.NewRequest(http.MethodGet,
		"/api/records/recent?baby_id="+strconv.FormatInt(secondBabyID, 10), nil), cookie)
	if explicitRecent.Code != http.StatusOK {
		t.Fatalf("explicit recent records status = %d, body = %s",
			explicitRecent.Code, explicitRecent.Body.String())
	}
	var explicitRecentPayload recentRecordsResponse
	if err := json.Unmarshal(explicitRecent.Body.Bytes(), &explicitRecentPayload); err != nil {
		t.Fatal(err)
	}
	if len(explicitRecentPayload.Data) != 1 || explicitRecentPayload.Data[0].BabyID != secondBabyID {
		t.Fatalf("explicit recent records = %+v", explicitRecentPayload.Data)
	}
	defaultRecent := performRequest(application,
		httptest.NewRequest(http.MethodGet, "/api/records/recent", nil), cookie)
	var defaultRecentPayload recentRecordsResponse
	if err := json.Unmarshal(defaultRecent.Body.Bytes(), &defaultRecentPayload); err != nil {
		t.Fatal(err)
	}
	if len(defaultRecentPayload.Data) != 0 {
		t.Fatalf("default baby recent records = %+v, want empty", defaultRecentPayload.Data)
	}

	for _, path := range []string{
		"/api/records/today?date=invalid",
		"/api/vaccines/day-records?date=invalid",
		"/api/health-followups/day-records?date=invalid",
		"/api/ha/status?date=invalid",
	} {
		response := performRequest(application, httptest.NewRequest(http.MethodGet, path, nil), cookie)
		assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
	}

	invalidDelete := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/records/"+strconv.FormatInt(created.RecordID, 10)+"?date=invalid", nil), cookie)
	assertAPIError(t, invalidDelete, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
	if count := recordCountForBaby(t, application, secondBabyID, "feed"); count != 1 {
		t.Fatalf("record count after invalid delete date = %d, want 1", count)
	}

	validDelete := performRequest(application, httptest.NewRequest(http.MethodDelete,
		"/api/records/"+strconv.FormatInt(created.RecordID, 10)+
			"?date="+date+"&baby_id="+strconv.FormatInt(secondBabyID, 10), nil), cookie)
	if validDelete.Code != http.StatusOK {
		t.Fatalf("valid delete status = %d, body = %s", validDelete.Code, validDelete.Body.String())
	}
	if count := recordCountForBaby(t, application, secondBabyID, "feed"); count != 0 {
		t.Fatalf("record count after valid delete = %d, want 0", count)
	}
}

func TestClearDataValidatesInputBeforeMutation(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	create := performJSONRequest(t, application, cookie, http.MethodPost, "/api/records",
		`{"type":"feed","sub_type":"formula","amount":60}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create record status = %d, body = %s", create.Code, create.Body.String())
	}

	invalidDate := performRequest(application,
		httptest.NewRequest(http.MethodPost, "/api/data/clear?date=invalid", nil), cookie)
	assertAPIError(t, invalidDate, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
	if count := tableCount(t, application, "records"); count != 1 {
		t.Fatalf("records after invalid clear date = %d, want 1", count)
	}

	invalidBody := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/data/clear", `{"unexpected":true}`)
	assertAPIError(t, invalidBody, http.StatusBadRequest, "INVALID_REQUEST")
	if count := tableCount(t, application, "records"); count != 1 {
		t.Fatalf("records after invalid clear body = %d, want 1", count)
	}

	valid := performJSONRequest(t, application, cookie, http.MethodPost,
		"/api/data/clear", `{"_date":"`+today().Format(apiDateLayout)+`"}`)
	if valid.Code != http.StatusOK {
		t.Fatalf("valid clear status = %d, body = %s", valid.Code, valid.Body.String())
	}
	if count := tableCount(t, application, "records"); count != 0 {
		t.Fatalf("records after valid clear = %d, want 0", count)
	}
}

func newJSONRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	return request
}

func performJSONRequest(
	t *testing.T,
	application *App,
	cookie *http.Cookie,
	method, path, body string,
) *httptest.ResponseRecorder {
	t.Helper()
	return performRequest(application, newJSONRequest(method, path, body), cookie)
}

func assertAPIError(
	t *testing.T,
	response *httptest.ResponseRecorder,
	status int,
	code string,
) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d, body = %s", response.Code, status, response.Body.String())
	}
	var payload apiErrorEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error envelope: %v, body = %s", err, response.Body.String())
	}
	if payload.Error.Code != code || payload.Error.Message == "" {
		t.Fatalf("error = %+v, want code %s with message", payload.Error, code)
	}
}
