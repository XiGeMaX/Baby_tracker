package app

import (
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	if strings.TrimSpace(input.Username) == "" || input.Password == "" {
		writeValidationError(w, "请输入用户名和密码", nil)
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	rateKeys := loginRateKeys(r, input.Username)
	if allowed, retryAfter := a.loginLimiter.allow(rateKeys, time.Now()); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds()+0.999)))
		writeError(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后重试")
		return
	}
	user, err := a.userByUsername(r.Context(), input.Username)
	passwordHash := dummyPasswordHash
	if err == nil {
		passwordHash = stringValue(user["password_hash"])
	}
	if err != nil || !checkPassword(passwordHash, input.Password) {
		a.loginLimiter.failure(rateKeys, time.Now())
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	switch stringValue(user["status"]) {
	case "pending":
		writeError(w, http.StatusForbidden, "账号待审批，请等待管理员审核")
		return
	case "rejected":
		writeError(w, http.StatusForbidden, "账号已被拒绝，请联系管理员")
		return
	}
	activeBabyID, err := a.firstBabyID(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载宝宝信息失败")
		return
	}
	a.loginLimiter.success(rateKeys[1])
	a.setSession(w, sessionStateForUser(user, activeBabyID))
	a.addLog(r.Context(), user, "登录", "user", userID(user), "用户 "+stringValue(user["username"])+" 登录")
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        "登录成功",
		"active_baby_id": activeBabyID,
		"user":           apiUserDTOFromMap(user),
	})
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	state := requestStateFrom(r.Context())
	if state != nil && state.User != nil {
		a.addLog(r.Context(), state.User, "登出", "user", userID(state.User), "用户 "+stringValue(state.User["username"])+" 登出")
	}
	clearSession(w)
	writeJSON(w, http.StatusOK, map[string]any{"message": "已退出"})
}

func (a *App) register(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Nickname string `json:"nickname"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	input.Nickname = strings.TrimSpace(input.Nickname)
	if input.Nickname == "" {
		input.Nickname = input.Username
	}
	usernameLength := len([]rune(input.Username))
	if usernameLength < minUsernameLength {
		writeValidationError(w, "用户名至少3个字符", nil)
		return
	}
	if usernameLength > maxUsernameLength {
		writeValidationError(w, "用户名不能超过64个字符", nil)
		return
	}
	if len([]rune(input.Nickname)) > maxNicknameLength {
		writeValidationError(w, "昵称不能超过64个字符", nil)
		return
	}
	if !isPasswordLengthValid(input.Password) {
		writeValidationError(w, passwordLengthError, nil)
		return
	}
	if allowed, retryAfter := a.registrationLimiter.allow(requestIP(r), time.Now()); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds()+0.999)))
		writeError(w, http.StatusTooManyRequests, "注册尝试过于频繁，请稍后重试")
		return
	}
	result, err := a.db.ExecContext(r.Context(),
		"INSERT INTO users (username, password_hash, nickname, role, status) VALUES (?, ?, ?, 'user', 'pending')",
		input.Username, hashPassword(input.Password), input.Nickname,
	)
	if err != nil {
		if isUniqueConstraintError(err) {
			writeErrorCode(w, http.StatusConflict, "USERNAME_ALREADY_EXISTS", "用户名已存在", nil)
			return
		}
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}
	id, _ := result.LastInsertId()
	a.addLog(r.Context(), nil, "注册", "user", id, "新用户注册: "+input.Username)
	writeJSON(w, http.StatusCreated, map[string]any{"message": "注册成功，请等待管理员审批"})
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	state := requestStateFrom(r.Context())
	if state == nil || state.User == nil {
		writeJSON(w, http.StatusOK, map[string]any{"user": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": apiUserDTOFromMap(state.User),
	})
}

func (a *App) updateNickname(w http.ResponseWriter, r *http.Request) {
	state := requestStateFrom(r.Context())
	if state == nil || !isApproved(state.User) {
		writeError(w, http.StatusUnauthorized, "未登录")
		return
	}
	var input struct {
		Nickname string `json:"nickname"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	input.Nickname = strings.TrimSpace(input.Nickname)
	if input.Nickname == "" {
		writeValidationError(w, "昵称不能为空", nil)
		return
	}
	if len([]rune(input.Nickname)) > maxNicknameLength {
		writeValidationError(w, "昵称不能超过64个字符", nil)
		return
	}
	oldName := stringValue(state.User["nickname"])
	result, err := a.db.ExecContext(r.Context(),
		"UPDATE users SET nickname = ? WHERE id = ?", input.Nickname, userID(state.User))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新昵称失败")
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	a.addLog(r.Context(), state.User, "修改昵称", "user", userID(state.User), "'"+oldName+"' -> '"+input.Nickname+"'")
	writeJSON(w, http.StatusOK, map[string]any{"message": "昵称已更新"})
}

func (a *App) setupAdminPassword(w http.ResponseWriter, r *http.Request) {
	state := requestStateFrom(r.Context())
	if state == nil || !isAdmin(state.User) {
		writeError(w, http.StatusForbidden, "仅管理员可以设置管理密码")
		return
	}
	var input struct {
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	if !isPasswordLengthValid(input.Password) {
		writeValidationError(w, adminPasswordLengthErr, nil)
		return
	}
	if subtle.ConstantTimeCompare([]byte(input.Password), []byte(input.ConfirmPassword)) != 1 {
		writeValidationError(w, "两次输入的密码不一致", nil)
		return
	}
	var sessionVersion int64
	if err := a.db.QueryRowContext(r.Context(), `
		UPDATE users
		SET password_hash = ?, session_version = session_version + 1
		WHERE id = ?
		RETURNING session_version`,
		hashPassword(input.Password), userID(state.User),
	).Scan(&sessionVersion); err != nil {
		writeError(w, http.StatusInternalServerError, "设置管理密码失败")
		return
	}
	if err := a.markAdminPasswordInitialized(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "保存管理密码状态失败")
		return
	}
	a.addLog(r.Context(), state.User, "设置管理密码", "user", userID(state.User), "为 "+stringValue(state.User["username"])+" 设置管理密码")
	session, _ := a.sessionFromRequest(r)
	a.setSession(w, sessionState{
		UserID:         userID(state.User),
		ActiveBabyID:   session.ActiveBabyID,
		SessionVersion: sessionVersion,
	})
	writeJSON(w, http.StatusOK, map[string]any{"message": "管理密码已设置"})
}
