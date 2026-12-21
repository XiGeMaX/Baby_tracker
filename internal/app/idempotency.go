package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (a *App) runIdempotentJSON(
	w http.ResponseWriter,
	r *http.Request,
	rawBody []byte,
	handler func(http.ResponseWriter),
) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		handler(w)
		return
	}
	if len(key) > 200 {
		writeValidationError(w, "Idempotency-Key 长度不能超过 200 个字符", nil)
		return
	}

	actor := idempotencyActor(r)
	requestHash := idempotencyRequestHash(r, rawBody)
	claimed, err := a.claimIdempotencyKey(
		r.Context(), actor, key, r.Method, idempotencyRequestURI(r), requestHash,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "处理幂等请求失败")
		return
	}
	if !claimed {
		a.replayIdempotentResponse(w, r.Context(), actor, key, requestHash)
		return
	}

	recorder := newBufferedResponseWriter()
	finalized := false
	defer func() {
		if finalized {
			return
		}
		finalizeCtx, cancel := detachedIdempotencyContext(r.Context())
		defer cancel()
		if err := a.releaseIdempotencyKey(finalizeCtx, actor, key); err != nil {
			a.logger.Error("release interrupted idempotent request", "key", key, "error", err)
		}
	}()
	handler(recorder)
	finalizeCtx, cancel := detachedIdempotencyContext(r.Context())
	defer cancel()
	if recorder.statusCode() < http.StatusOK || recorder.statusCode() >= http.StatusMultipleChoices {
		finalized = true
		if err := a.releaseIdempotencyKey(finalizeCtx, actor, key); err != nil {
			a.logger.Error("release failed idempotent request", "key", key, "error", err)
		}
		recorder.copyTo(w)
		return
	}

	finalized = true
	if err := a.completeIdempotencyKey(
		finalizeCtx, actor, key, recorder.statusCode(), recorder.body.Bytes(),
	); err != nil {
		a.logger.Error("store idempotent response", "key", key, "error", err)
		writeError(w, http.StatusInternalServerError, "保存幂等响应失败")
		return
	}
	recorder.copyTo(w)
}

func detachedIdempotencyContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), idempotencyFinalizeTimeout)
}

func idempotencyActor(r *http.Request) string {
	if user := apiUser(r); user != nil && userID(user) > 0 {
		return fmt.Sprintf("user:%d", userID(user))
	}
	if token := bearerToken(r); token != "" {
		sum := sha256.Sum256([]byte(token))
		return "token:" + hex.EncodeToString(sum[:])
	}
	if token := strings.TrimSpace(r.Header.Get("X-API-Key")); token != "" {
		sum := sha256.Sum256([]byte(token))
		return "token:" + hex.EncodeToString(sum[:])
	}
	if token := strings.TrimSpace(r.URL.Query().Get("api_key")); token != "" {
		sum := sha256.Sum256([]byte(token))
		return "token:" + hex.EncodeToString(sum[:])
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return "ip:" + host
	}
	if remote := strings.TrimSpace(r.RemoteAddr); remote != "" {
		return "ip:" + remote
	}
	return "anonymous"
}

func idempotencyRequestHash(r *http.Request, body []byte) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(r.Method))
	_, _ = hash.Write([]byte{'\n'})
	_, _ = hash.Write([]byte(idempotencyRequestURI(r)))
	_, _ = hash.Write([]byte{'\n'})
	_, _ = hash.Write(body)
	return hex.EncodeToString(hash.Sum(nil))
}

func idempotencyRequestURI(r *http.Request) string {
	query := r.URL.Query()
	redacted := false
	for key := range query {
		if isSensitiveQueryKey(key) {
			query[key] = []string{"[REDACTED]"}
			redacted = true
		}
	}
	path := r.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	if r.URL.RawQuery == "" && !redacted {
		return path
	}
	return path + "?" + query.Encode()
}

func isSensitiveQueryKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "api_key", "access_token", "token", "password", "secret":
		return true
	default:
		return false
	}
}

func scrubLegacyIdempotencySecrets(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx,
		"SELECT actor, key, request_uri FROM idempotency_keys")
	if err != nil {
		return fmt.Errorf("inspect idempotency request URIs: %w", err)
	}
	type key struct {
		actor string
		key   string
	}
	var sensitiveKeys []key
	for rows.Next() {
		var actor, idempotencyKey, requestURI string
		if err := rows.Scan(&actor, &idempotencyKey, &requestURI); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan idempotency request URI: %w", err)
		}
		parsed, err := url.ParseRequestURI(requestURI)
		if err != nil {
			sensitiveKeys = append(sensitiveKeys, key{actor: actor, key: idempotencyKey})
			continue
		}
		for queryKey := range parsed.Query() {
			if isSensitiveQueryKey(queryKey) {
				sensitiveKeys = append(sensitiveKeys, key{actor: actor, key: idempotencyKey})
				break
			}
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close idempotency request URIs: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate idempotency request URIs: %w", err)
	}
	for _, item := range sensitiveKeys {
		if _, err := db.ExecContext(ctx,
			"DELETE FROM idempotency_keys WHERE actor = ? AND key = ?",
			item.actor, item.key,
		); err != nil {
			return fmt.Errorf("remove legacy idempotency secret: %w", err)
		}
	}
	return nil
}

func (a *App) claimIdempotencyKey(
	ctx context.Context,
	actor, key, method, requestURI, requestHash string,
) (bool, error) {
	now := time.Now()
	nowString := now.Format(apiTimestampLayout)
	expiresAt := now.Add(idempotencyRetention).Format(apiTimestampLayout)
	interruptedBefore := now.Add(-idempotencyInProgressTimeout).Format(apiTimestampLayout)
	if _, err := a.db.ExecContext(ctx,
		`DELETE FROM idempotency_keys
		 WHERE expires_at <= ? OR (state = 'in_progress' AND created_at <= ?)`,
		nowString, interruptedBefore); err != nil {
		return false, fmt.Errorf("remove expired idempotency keys: %w", err)
	}
	result, err := a.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO idempotency_keys
			(actor, key, method, request_uri, request_hash, state, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, 'in_progress', ?, ?)`,
		actor, key, method, requestURI, requestHash,
		nowString, expiresAt,
	)
	if err != nil {
		return false, fmt.Errorf("claim idempotency key: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("inspect idempotency claim: %w", err)
	}
	return affected == 1, nil
}

func (a *App) releaseIdempotencyKey(ctx context.Context, actor, key string) error {
	result, err := a.db.ExecContext(ctx, `
		DELETE FROM idempotency_keys
		WHERE actor = ? AND key = ? AND state = 'in_progress'`,
		actor, key,
	)
	if err != nil {
		return fmt.Errorf("release idempotency key: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("inspect idempotency release: %w", err)
	}
	if affected != 1 {
		return errors.New("idempotency key is no longer in progress")
	}
	return nil
}

func (a *App) completeIdempotencyKey(
	ctx context.Context,
	actor, key string,
	status int,
	body []byte,
) error {
	result, err := a.db.ExecContext(ctx, `
		UPDATE idempotency_keys
		SET state = 'succeeded', response_status = ?, response_body = ?
		WHERE actor = ? AND key = ? AND state = 'in_progress'`,
		status, body, actor, key,
	)
	if err != nil {
		return fmt.Errorf("complete idempotency key: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("inspect idempotency completion: %w", err)
	}
	if affected != 1 {
		return errors.New("idempotency key is no longer in progress")
	}
	return nil
}

func (a *App) replayIdempotentResponse(
	w http.ResponseWriter,
	ctx context.Context,
	actor, key, requestHash string,
) {
	var (
		storedHash     string
		state          string
		responseStatus sql.NullInt64
		responseBody   []byte
		expiresAt      string
	)
	err := a.db.QueryRowContext(ctx, `
		SELECT request_hash, state, response_status, response_body, expires_at
		FROM idempotency_keys
		WHERE actor = ? AND key = ?`, actor, key).Scan(
		&storedHash, &state, &responseStatus, &responseBody, &expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "读取幂等响应失败")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取幂等响应失败")
		return
	}
	expiry, parseErr := time.ParseInLocation(apiTimestampLayout, expiresAt, time.Local)
	if parseErr == nil && !time.Now().Before(expiry) {
		_, _ = a.db.ExecContext(ctx,
			"DELETE FROM idempotency_keys WHERE actor = ? AND key = ?", actor, key)
		writeErrorCode(w, http.StatusConflict, "IDEMPOTENCY_KEY_EXPIRED",
			"Idempotency-Key 已超过 30 天保留期", nil)
		return
	}
	if storedHash != requestHash {
		writeErrorCode(w, http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REUSED",
			"Idempotency-Key 已被不同请求复用", nil)
		return
	}
	if state != "succeeded" || !responseStatus.Valid {
		writeErrorCode(w, http.StatusConflict, "IDEMPOTENCY_REQUEST_IN_PROGRESS",
			"相同 Idempotency-Key 的请求仍在处理中", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set(idempotencyResponseHeader, "true")
	w.WriteHeader(int(responseStatus.Int64))
	_, _ = w.Write(responseBody)
}

type bufferedResponseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newBufferedResponseWriter() *bufferedResponseWriter {
	return &bufferedResponseWriter{header: make(http.Header)}
}

func (w *bufferedResponseWriter) Header() http.Header {
	return w.header
}

func (w *bufferedResponseWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
}

func (w *bufferedResponseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *bufferedResponseWriter) statusCode() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *bufferedResponseWriter) copyTo(target http.ResponseWriter) {
	for key, values := range w.header {
		for _, value := range values {
			target.Header().Add(key, value)
		}
	}
	target.WriteHeader(w.statusCode())
	_, _ = target.Write(w.body.Bytes())
}
