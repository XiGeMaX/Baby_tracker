package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	jsonBodyLimit                int64 = 2 << 20
	defaultPageSize                    = 50
	maxPageSize                        = 200
	apiTimestampLayout                 = "2006-01-02 15:04:05"
	apiDateLayout                      = "2006-01-02"
	idempotencyRetention               = 30 * 24 * time.Hour
	idempotencyInProgressTimeout       = 5 * time.Minute
	idempotencyFinalizeTimeout         = 5 * time.Second
	idempotencyResponseHeader          = "X-Idempotency-Replayed"
)

type apiErrorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type pagination struct {
	Page       int `json:"page"`
	PageSize   int `json:"pageSize"`
	TotalItems int `json:"totalItems"`
	TotalPages int `json:"totalPages"`
}

type paginatedResponse[T any] struct {
	Data       []T        `json:"data"`
	Pagination pagination `json:"pagination"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeErrorCode(w, status, apiErrorCode(status), message, nil)
}

func writeErrorCode(w http.ResponseWriter, status int, code, message string, details any) {
	writeJSON(w, status, apiErrorEnvelope{Error: apiError{
		Code:    code,
		Message: message,
		Details: details,
	}})
}

func writeValidationError(w http.ResponseWriter, message string, details any) {
	writeErrorCode(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", message, details)
}

func apiErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "INVALID_REQUEST"
	case http.StatusUnauthorized:
		return "UNAUTHORIZED"
	case http.StatusForbidden:
		return "FORBIDDEN"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusMethodNotAllowed:
		return "METHOD_NOT_ALLOWED"
	case http.StatusConflict:
		return "CONFLICT"
	case http.StatusUnprocessableEntity:
		return "VALIDATION_ERROR"
	case http.StatusTooManyRequests:
		return "RATE_LIMITED"
	case http.StatusRequestEntityTooLarge:
		return "PAYLOAD_TOO_LARGE"
	case http.StatusUnsupportedMediaType:
		return "UNSUPPORTED_MEDIA_TYPE"
	default:
		if status >= http.StatusInternalServerError {
			return "INTERNAL_ERROR"
		}
		return "REQUEST_FAILED"
	}
}

func readJSONBody(w http.ResponseWriter, r *http.Request, allowEmpty bool) ([]byte, error) {
	if r.Body == nil {
		if allowEmpty {
			return nil, nil
		}
		return nil, io.EOF
	}
	reader := http.MaxBytesReader(w, r.Body, jsonBodyLimit)
	raw, err := io.ReadAll(reader)
	_ = r.Body.Close()
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if allowEmpty {
			return nil, nil
		}
		return nil, io.EOF
	}
	return raw, nil
}

func decodeJSONPayload(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain exactly one JSON document")
		}
		return err
	}
	return nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	raw, err := readJSONBody(w, r, false)
	if err != nil {
		return err
	}
	return decodeJSONPayload(raw, target)
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, target any) error {
	raw, err := readJSONBody(w, r, true)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	return decodeJSONPayload(raw, target)
}

func decodePathOrOptionalJSON(w http.ResponseWriter, r *http.Request, target any) error {
	return decodeOptionalJSON(w, r, target)
}

func writeRequestDecodeError(w http.ResponseWriter, err error) {
	var maxBytesError *http.MaxBytesError
	if errors.As(err, &maxBytesError) {
		writeError(w, http.StatusRequestEntityTooLarge, "请求体超过大小限制")
		return
	}
	writeError(w, http.StatusBadRequest, "请求格式无效")
}

func firstQueryValue(r *http.Request, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(r.URL.Query().Get(key)); value != "" {
			return value
		}
	}
	return ""
}

func firstQueryInt(r *http.Request, keys ...string) int64 {
	for _, key := range keys {
		raw := strings.TrimSpace(r.URL.Query().Get(key))
		if raw == "" {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			return value
		}
	}
	return 0
}

func dateQueryValue(r *http.Request, key, fallback string) (string, error) {
	value := queryValue(r, key, fallback)
	if _, err := parseDate(value); err != nil {
		return "", errors.New("日期格式无效，需 YYYY-MM-DD")
	}
	return value, nil
}

func parseTimestamp(value string) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := time.ParseInLocation(apiTimestampLayout, value, time.Local)
	if err != nil || parsed.Format(apiTimestampLayout) != value {
		return "", fmt.Errorf("timestamp must use %s", apiTimestampLayout)
	}
	return value, nil
}

func validateFinite(value float64, field string, minValue, maxValue float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < minValue || value > maxValue {
		return fmt.Errorf("%s must be between %s and %s", field, formatNumber(minValue), formatNumber(maxValue))
	}
	return nil
}

func validateOptionalFinite(value *float64, field string, minValue, maxValue float64) error {
	if value == nil {
		return nil
	}
	return validateFinite(*value, field, minValue, maxValue)
}

func normalizePageSize(value int) int {
	if value <= 0 {
		return defaultPageSize
	}
	if value > maxPageSize {
		return maxPageSize
	}
	return value
}

func paginationParams(r *http.Request) (int, int, error) {
	page := 1
	pageSize := defaultPageSize
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return 0, 0, errors.New("page must be a positive integer")
		}
		page = parsed
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("pageSize")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxPageSize {
			return 0, 0, fmt.Errorf("pageSize must be between 1 and %d", maxPageSize)
		}
		pageSize = parsed
	}
	maxInt := int(^uint(0) >> 1)
	if page > maxInt/pageSize {
		return 0, 0, errors.New("page is too large")
	}
	return page, pageSize, nil
}

func requiredCalendarYear(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("year"))
	if raw == "" {
		return 0, errors.New("year is required")
	}
	year, err := strconv.Atoi(raw)
	if err != nil || year < 1 || year > 9999 {
		return 0, errors.New("year must be an integer between 1 and 9999")
	}
	return year, nil
}

func pageOffset(page, pageSize int) int {
	return (page - 1) * pageSize
}

func paginationFor(total, page, pageSize int) pagination {
	totalPages := 0
	if total > 0 {
		totalPages = total / pageSize
		if total%pageSize != 0 {
			totalPages++
		}
	}
	return pagination{
		Page:       page,
		PageSize:   pageSize,
		TotalItems: total,
		TotalPages: totalPages,
	}
}

func writePaginated[T any](w http.ResponseWriter, data []T, total, page, pageSize int) {
	if data == nil {
		data = []T{}
	}
	writeJSON(w, http.StatusOK, paginatedResponse[T]{
		Data:       data,
		Pagination: paginationFor(total, page, pageSize),
	})
}

func requirePathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeValidationError(w, "资源 ID 必须是正整数", map[string]string{"id": raw})
		return 0, false
	}
	return id, true
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint failed") ||
		strings.Contains(message, "constraint failed: unique")
}
