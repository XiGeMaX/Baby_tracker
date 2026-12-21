package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/scrypt"
)

const (
	sessionCookieName      = "baby_tracker_session"
	sessionLifetime        = 30 * 24 * time.Hour
	minPasswordLength      = 6
	maxPasswordLength      = 128
	minUsernameLength      = 3
	maxUsernameLength      = 64
	maxNicknameLength      = 64
	passwordLengthError    = "密码长度应为 6-128 位"
	adminPasswordLengthErr = "管理密码长度应为 6-128 位"
	dummyPasswordHash      = "pbkdf2:sha256:600000$test-salt$a0517ff63f490f853971bb304215bd2e02e0f49196297eed927e5650c9cc7479"
)

type sessionState struct {
	UserID         int64 `json:"user_id,omitempty"`
	ActiveBabyID   int64 `json:"active_baby_id,omitempty"`
	SessionVersion int64 `json:"session_version,omitempty"`
	ExpiresAt      int64 `json:"expires_at"`
}

type requestState struct {
	User         map[string]any
	ActiveBabyID int64
}

type requestStateKey struct{}

func requestStateFrom(ctx context.Context) *requestState {
	state, _ := ctx.Value(requestStateKey{}).(*requestState)
	return state
}

func (a *App) sessionFromRequest(r *http.Request) (sessionState, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return sessionState{}, false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 2 {
		return sessionState{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return sessionState{}, false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return sessionState{}, false
	}
	expected := a.sign(payload)
	if subtle.ConstantTimeCompare(signature, expected) != 1 {
		return sessionState{}, false
	}
	var state sessionState
	if err := json.Unmarshal(payload, &state); err != nil {
		return sessionState{}, false
	}
	if state.ExpiresAt <= time.Now().Unix() {
		return sessionState{}, false
	}
	return state, true
}

func (a *App) setSession(w http.ResponseWriter, state sessionState) {
	state.ExpiresAt = time.Now().Add(sessionLifetime).Unix()
	payload, _ := json.Marshal(state)
	token := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(a.sign(payload))
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionLifetime.Seconds()),
		Expires:  time.Now().Add(sessionLifetime),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *App) refreshSessionAfterRestore(w http.ResponseWriter, r *http.Request) {
	state := requestStateFrom(r.Context())
	if state == nil || state.User == nil {
		return
	}
	user, err := a.loadUser(r.Context(), userID(state.User))
	if err != nil || !isApproved(user) {
		clearSession(w)
		return
	}
	session, _ := a.sessionFromRequest(r)
	activeBabyID := session.ActiveBabyID
	if resolved, resolveErr := a.resolveActiveBabyID(r.Context(), activeBabyID); resolveErr == nil {
		activeBabyID = resolved
	}
	a.setSession(w, sessionStateForUser(user, activeBabyID))
}

func (a *App) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, []byte(a.cfg.SessionSecret))
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func isPasswordLengthValid(password string) bool {
	length := utf8.RuneCountInString(password)
	return length >= minPasswordLength && length <= maxPasswordLength
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic("crypto/rand unavailable")
	}
	saltText := base64.RawURLEncoding.EncodeToString(salt)
	digest := pbkdf2.Key([]byte(password), []byte(saltText), 600000, 32, sha256.New)
	return "pbkdf2:sha256:600000$" + saltText + "$" + hex.EncodeToString(digest)
}

func checkPassword(stored, password string) bool {
	switch {
	case strings.HasPrefix(stored, "$2a$"), strings.HasPrefix(stored, "$2b$"), strings.HasPrefix(stored, "$2y$"):
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil
	case strings.HasPrefix(stored, "pbkdf2:"):
		return checkPBKDF2(stored, password)
	case strings.HasPrefix(stored, "scrypt:"):
		return checkScrypt(stored, password)
	default:
		return false
	}
}

func checkPBKDF2(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 {
		return false
	}
	header := strings.Split(parts[0], ":")
	if len(header) < 3 || header[1] != "sha256" {
		return false
	}
	iterations, err := strconv.Atoi(header[2])
	if err != nil || iterations <= 0 {
		return false
	}
	want, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	got := pbkdf2.Key([]byte(password), []byte(parts[1]), iterations, len(want), sha256.New)
	return subtle.ConstantTimeCompare(got, want) == 1
}

func checkScrypt(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 {
		return false
	}
	header := strings.Split(parts[0], ":")
	if len(header) != 4 {
		return false
	}
	n, errN := strconv.Atoi(header[1])
	r, errR := strconv.Atoi(header[2])
	p, errP := strconv.Atoi(header[3])
	if errN != nil || errR != nil || errP != nil || n <= 1 || r <= 0 || p <= 0 {
		return false
	}
	want, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	got, err := scrypt.Key([]byte(password), []byte(parts[1]), n, r, p, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

func (a *App) loadUser(ctx context.Context, id int64) (map[string]any, error) {
	if id <= 0 {
		return nil, errors.New("invalid user id")
	}
	return a.queryOne(ctx, `
		SELECT id, username, password_hash, nickname, role, status, session_version,
		       is_primary_admin, elder_mode, elder_ui_scale, elder_text_scale, created_at
		FROM users WHERE id = ?`, id)
}

func sessionStateForUser(user map[string]any, activeBabyID int64) sessionState {
	return sessionState{
		UserID:         userID(user),
		ActiveBabyID:   activeBabyID,
		SessionVersion: intValue(user["session_version"]),
	}
}

func isApproved(user map[string]any) bool {
	return user != nil && stringValue(user["status"]) == "approved"
}

func isAdmin(user map[string]any) bool {
	return isApproved(user) && stringValue(user["role"]) == "admin"
}

func isPrimaryAdmin(user map[string]any) bool {
	return isAdmin(user) && intValue(user["is_primary_admin"]) == 1
}

func normalizeElderMode(user map[string]any) (bool, int64, int64) {
	uiScale := intValue(user["elder_ui_scale"])
	if uiScale < elderUIMinScale || uiScale > elderUIMaxScale {
		uiScale = 100
	}
	textScale := intValue(user["elder_text_scale"])
	if textScale < elderTextMinScale || textScale > elderTextMaxScale {
		textScale = 100
	}
	return intValue(user["elder_mode"]) == 1, uiScale, textScale
}

func percentRatio(percent int64) string {
	return strconv.FormatFloat(float64(percent)/100, 'f', 2, 64)
}

func userID(user map[string]any) int64 {
	return intValue(user["id"])
}

func userDisplayName(user map[string]any) string {
	name := stringValue(user["nickname"])
	if name == "" {
		name = stringValue(user["username"])
	}
	return name
}

func userInitial(user map[string]any) string {
	name := userDisplayName(user)
	for _, r := range name {
		return string(r)
	}
	return ""
}

func (a *App) adminPasswordSetupRequired(ctx context.Context, user map[string]any) bool {
	if !isAdmin(user) {
		return false
	}
	row, err := a.queryOne(ctx, "SELECT value FROM settings WHERE key = 'admin_password_initialized'")
	if err != nil {
		return true
	}
	return stringValue(row["value"]) != "1"
}

func (a *App) markAdminPasswordInitialized(ctx context.Context) error {
	_, err := a.db.ExecContext(ctx,
		"INSERT INTO settings (key, value, updated_at) VALUES ('admin_password_initialized', '1', datetime('now','localtime')) "+
			"ON CONFLICT(key) DO UPDATE SET value = '1', updated_at = datetime('now','localtime')",
	)
	return err
}

func (a *App) markAdminPasswordSetupRequired(ctx context.Context) error {
	_, err := a.db.ExecContext(ctx,
		"INSERT INTO settings (key, value, updated_at) VALUES ('admin_password_initialized', '0', datetime('now','localtime')) "+
			"ON CONFLICT(key) DO UPDATE SET value = '0', updated_at = datetime('now','localtime')",
	)
	return err
}

func (a *App) addLog(ctx context.Context, user map[string]any, action, targetType string, targetID int64, detail string) {
	var id any
	if userID(user) > 0 {
		id = userID(user)
	}
	username := "system"
	if user != nil {
		username = userDisplayName(user)
	}
	_, _ = a.db.ExecContext(ctx,
		"INSERT INTO audit_logs (user_id, username, action, target_type, target_id, detail) VALUES (?, ?, ?, ?, ?, ?)",
		id, username, action, targetType, targetID, detail,
	)
}

func (a *App) addHALog(ctx context.Context, action, targetType string, targetID int64, detail string) {
	admin, _ := a.queryOne(ctx, "SELECT id, username, nickname FROM users WHERE role = 'admin' LIMIT 1")
	var id any
	username := "HA"
	if admin != nil {
		id = userID(admin)
		username = "HA/" + userDisplayName(admin)
	}
	_, _ = a.db.ExecContext(ctx,
		"INSERT INTO audit_logs (user_id, username, action, target_type, target_id, detail) VALUES (?, ?, ?, ?, ?, ?)",
		id, username, action, targetType, targetID, detail,
	)
}

func randomToken(byteCount int) string {
	raw := make([]byte, byteCount)
	if _, err := rand.Read(raw); err != nil {
		panic("crypto/rand unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}
