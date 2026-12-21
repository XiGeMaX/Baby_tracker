package app

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

const (
	elderUIMinScale   int64 = 100
	elderUIMaxScale   int64 = 140
	elderTextMinScale int64 = 100
	elderTextMaxScale int64 = 200
)

func (a *App) getBaby(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	baby, err := a.babyDTOByID(r.Context(), babyID)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "未找到宝宝信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载宝宝信息失败")
		return
	}
	writeJSON(w, http.StatusOK, baby)
}

func (a *App) updateBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可修改")
		return
	}
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a.updateBabyRecord(w, r, user, babyID)
}

func (a *App) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := a.settingsMap(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载设置失败")
		return
	}
	admin := isAdmin(apiUser(r))
	filtered := make(map[string]string, len(settings))
	for key, value := range settings {
		if isAllowedSettingKey(key, admin) {
			filtered[key] = value
		}
	}
	writeJSON(w, http.StatusOK, filtered)
}

func (a *App) updateSettings(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	var input map[string]any
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	admin := isAdmin(user)
	if len(input) == 0 {
		writeValidationError(w, "至少提交一个设置项", nil)
		return
	}
	for key := range input {
		if !isAllowedSettingKey(key, admin) {
			if isAllowedSettingKey(key, true) {
				writeError(w, http.StatusForbidden, "仅管理员可修改该设置")
				return
			}
			writeValidationError(w, "不支持的设置项: "+key, nil)
			return
		}
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新设置失败")
		return
	}
	defer tx.Rollback()
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value, validationMessage := normalizeSettingValue(key, input[key])
		if validationMessage != "" {
			writeValidationError(w, validationMessage, map[string]string{"key": key})
			return
		}
		if _, err := tx.ExecContext(r.Context(),
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now','localtime')`,
			key, value); err != nil {
			writeError(w, http.StatusInternalServerError, "更新设置失败")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "更新设置失败")
		return
	}
	detail, _ := json.Marshal(input)
	a.addLog(r.Context(), user, "修改设置", "settings", 0, string(detail))
	writeJSON(w, http.StatusOK, map[string]any{"message": "设置已更新"})
}

func normalizeSettingValue(key string, value any) (string, string) {
	switch key {
	case "show_lunar":
		enabled, ok := normalizeSettingBool(value)
		if !ok {
			return "", "show_lunar 必须是 1、0、true 或 false"
		}
		if enabled {
			return "1", ""
		}
		return "0", ""
	case "feeds_per_day":
		parsed, ok := settingInteger(value)
		if !ok || parsed < 1 || parsed > 24 {
			return "", "feeds_per_day 需在 1-24 之间"
		}
		return strconv.FormatInt(parsed, 10), ""
	case "reminder_interval_min":
		parsed, ok := settingInteger(value)
		if !ok || parsed < 15 || parsed > 1440 {
			return "", "reminder_interval_min 需在 15-1440 之间"
		}
		return strconv.FormatInt(parsed, 10), ""
	case "custom_daily_target":
		raw := strings.TrimSpace(stringValue(value))
		if raw == "" {
			return "", ""
		}
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || validateFinite(parsed, "custom_daily_target", 0, 5000) != nil {
			return "", "custom_daily_target 需在 0-5000 之间"
		}
		return raw, ""
	case "milk_coefficients":
		raw := strings.TrimSpace(stringValue(value))
		var coefficients map[string]float64
		if err := json.Unmarshal([]byte(raw), &coefficients); err != nil {
			return "", "milk_coefficients 必须是数值对象"
		}
		for name, coefficient := range coefficients {
			if strings.TrimSpace(name) == "" || validateFinite(coefficient, name, 0, 100000) != nil {
				return "", "milk_coefficients 包含无效数值"
			}
		}
		return raw, ""
	default:
		return "", "不支持的设置项"
	}
}

func normalizeSettingBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case json.Number:
		switch typed.String() {
		case "1":
			return true, true
		case "0":
			return false, true
		}
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes", "on":
			return true, true
		case "0", "false", "no", "off":
			return false, true
		}
	}
	return false, false
}

func settingInteger(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed, err == nil
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	default:
		return 0, false
	}
}

func (a *App) getMilkEstimate(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	babyValue, err := a.babyDTOByID(r.Context(), babyID)
	if err != nil && !isNoRows(err) {
		writeError(w, http.StatusInternalServerError, "加载宝宝信息失败")
		return
	}
	var baby *babyDTO
	if err == nil {
		baby = &babyValue
	}
	settings, err := a.settingsMap(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载设置失败")
		return
	}
	estimate, err := estimateMilk(baby, settings)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, estimate)
}

func (a *App) getUsers(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	page, pageSize, err := paginationParams(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	total, err := a.countRows(r.Context(), "SELECT COUNT(*) FROM users")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载用户失败")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT id, username, nickname, role, status, is_primary_admin, elder_mode,
		       elder_ui_scale, elder_text_scale, created_at
		FROM users ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		pageSize, pageOffset(page, pageSize))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载用户失败")
		return
	}
	defer rows.Close()
	users := make([]userDTO, 0)
	for rows.Next() {
		var user userDTO
		var isPrimaryAdmin, elderMode int64
		if err := rows.Scan(
			&user.ID, &user.Username, &user.Nickname, &user.Role, &user.Status,
			&isPrimaryAdmin, &elderMode, &user.ElderUIScale, &user.ElderTextScale,
			&user.CreatedAt,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "加载用户失败")
			return
		}
		user.IsPrimaryAdmin = isPrimaryAdmin == 1
		user.ElderMode = elderMode == 1
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "加载用户失败")
		return
	}
	writePaginated(w, users, total, page, pageSize)
}

func (a *App) approveUser(w http.ResponseWriter, r *http.Request) {
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	a.patchUserByID(w, r, id, userPatchInput{Status: Optional[string]{
		Set: true, Value: stringPointer("approved"),
	}})
}

func (a *App) rejectUser(w http.ResponseWriter, r *http.Request) {
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	a.patchUserByID(w, r, id, userPatchInput{Status: Optional[string]{
		Set: true, Value: stringPointer("rejected"),
	}})
}

func (a *App) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	target, err := a.queryOne(r.Context(),
		"SELECT id, username, role, status FROM users WHERE id = ?", id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载用户失败")
		return
	}
	if stringValue(target["role"]) == "admin" {
		writeError(w, http.StatusConflict, "不能删除管理员")
		return
	}
	result, err := a.db.ExecContext(r.Context(), "DELETE FROM users WHERE id = ?", id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除用户失败")
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	a.addLog(r.Context(), apiUser(r), "删除用户", "user", id, stringValue(target["username"]))
	writeJSON(w, http.StatusOK, map[string]any{"message": "已删除"})
}

func (a *App) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	a.patchUserByID(w, r, id, userPatchInput{Password: Optional[string]{
		Set: true, Value: stringPointer(input.Password),
	}})
}

func (a *App) updateUsername(w http.ResponseWriter, r *http.Request) {
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Username string `json:"username"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	a.patchUserByID(w, r, id, userPatchInput{Username: Optional[string]{
		Set: true, Value: &input.Username,
	}})
}

func (a *App) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	var input userPatchInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	a.patchUserByID(w, r, id, input)
}

func (a *App) patchUserByID(w http.ResponseWriter, r *http.Request, id int64, input userPatchInput) {
	actor := apiUser(r)
	if !isAdmin(actor) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	target, err := a.queryOne(r.Context(), `
		SELECT id, username, role, status, session_version, is_primary_admin,
		       elder_mode, elder_ui_scale, elder_text_scale
		FROM users WHERE id = ?`, id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载用户失败")
		return
	}
	if !input.Status.Set && !input.Username.Set && !input.Password.Set &&
		!input.Role.Set && !input.ElderMode.Set &&
		!input.ElderUIScale.Set && !input.ElderTextScale.Set {
		writeValidationError(w, "至少提交一个用户字段", nil)
		return
	}
	if input.Password.Set && stringValue(target["role"]) == "admin" &&
		id != userID(actor) && !isPrimaryAdmin(actor) {
		writeError(w, http.StatusForbidden, "仅主管理员可重置其他管理员密码")
		return
	}

	updates := make([]string, 0, 8)
	args := make([]any, 0, 9)
	logParts := make([]string, 0, 5)
	passwordChanged := false
	finalStatus := stringValue(target["status"])
	if input.Status.Set {
		if input.Status.Value == nil {
			writeValidationError(w, "status 不能为 null", nil)
			return
		}
		status := strings.TrimSpace(*input.Status.Value)
		if status != "pending" && status != "approved" && status != "rejected" {
			writeValidationError(w, "status 只能是 pending、approved 或 rejected", nil)
			return
		}
		finalStatus = status
	}
	finalRole := stringValue(target["role"])
	if input.Role.Set {
		if !isPrimaryAdmin(actor) {
			writeError(w, http.StatusForbidden, "仅主管理员可调整管理员权限")
			return
		}
		if input.Role.Value == nil {
			writeValidationError(w, "role 不能为 null", nil)
			return
		}
		role := strings.TrimSpace(*input.Role.Value)
		if role != "admin" && role != "user" {
			writeValidationError(w, "role 只能是 admin 或 user", nil)
			return
		}
		if intValue(target["is_primary_admin"]) == 1 {
			writeError(w, http.StatusConflict, "不能调整主管理员权限")
			return
		}
		finalRole = role
	}
	if finalRole == "admin" && finalStatus != "approved" {
		writeError(w, http.StatusConflict, "管理员账号必须保持已批准状态")
		return
	}
	if input.Status.Set {
		updates = append(updates, "status = ?")
		args = append(args, finalStatus)
		logParts = append(logParts, "状态→"+finalStatus)
	}
	if input.Role.Set {
		updates = append(updates, "role = ?", "is_primary_admin = 0")
		args = append(args, finalRole)
		if finalRole == "admin" {
			logParts = append(logParts, "提升为管理员")
		} else {
			logParts = append(logParts, "取消管理员")
		}
	}
	if input.Username.Set {
		if input.Username.Value == nil {
			writeValidationError(w, "username 不能为 null", nil)
			return
		}
		username := strings.TrimSpace(*input.Username.Value)
		usernameLength := len([]rune(username))
		if usernameLength < 2 {
			writeValidationError(w, "用户名至少2个字符", nil)
			return
		}
		if usernameLength > maxUsernameLength {
			writeValidationError(w, "用户名不能超过64个字符", nil)
			return
		}
		updates = append(updates, "username = ?")
		args = append(args, username)
		logParts = append(logParts, stringValue(target["username"])+"→"+username)
	}
	if input.Password.Set {
		if input.Password.Value == nil || !isPasswordLengthValid(*input.Password.Value) {
			writeValidationError(w, passwordLengthError, nil)
			return
		}
		updates = append(updates, "password_hash = ?", "session_version = session_version + 1")
		args = append(args, hashPassword(*input.Password.Value))
		logParts = append(logParts, "重置密码")
		passwordChanged = true
	}
	finalElderMode, finalUIScale, finalTextScale := normalizeElderMode(target)
	if input.ElderMode.Set {
		if input.ElderMode.Value == nil {
			writeValidationError(w, "elder_mode 不能为 null", nil)
			return
		}
		finalElderMode = bool(*input.ElderMode.Value)
		updates = append(updates, "elder_mode = ?")
		if finalElderMode {
			args = append(args, 1)
			logParts = append(logParts, "开启长辈模式")
		} else {
			args = append(args, 0)
			logParts = append(logParts, "关闭长辈模式")
		}
	}
	if input.ElderUIScale.Set {
		if input.ElderUIScale.Value == nil ||
			*input.ElderUIScale.Value < elderUIMinScale ||
			*input.ElderUIScale.Value > elderUIMaxScale {
			writeValidationError(w, "elder_ui_scale 需在 100-140 之间", nil)
			return
		}
		finalUIScale = *input.ElderUIScale.Value
		updates = append(updates, "elder_ui_scale = ?")
		args = append(args, finalUIScale)
		logParts = append(logParts, "界面"+strconv.FormatInt(finalUIScale, 10)+"%")
	}
	if input.ElderTextScale.Set {
		if input.ElderTextScale.Value == nil ||
			*input.ElderTextScale.Value < elderTextMinScale ||
			*input.ElderTextScale.Value > elderTextMaxScale {
			writeValidationError(w, "elder_text_scale 需在 100-200 之间", nil)
			return
		}
		finalTextScale = *input.ElderTextScale.Value
		updates = append(updates, "elder_text_scale = ?")
		args = append(args, finalTextScale)
		logParts = append(logParts, "文字"+strconv.FormatInt(finalTextScale, 10)+"%")
	}
	args = append(args, id)
	query := "UPDATE users SET " + strings.Join(updates, ", ") +
		" WHERE id = ? RETURNING session_version, role, elder_mode, elder_ui_scale, elder_text_scale"
	var sessionVersion, elderMode, storedUIScale, storedTextScale int64
	var updatedRole string
	if err := a.db.QueryRowContext(r.Context(), query, args...).Scan(
		&sessionVersion, &updatedRole, &elderMode, &storedUIScale, &storedTextScale,
	); err != nil {
		if isUniqueConstraintError(err) {
			writeErrorCode(w, http.StatusConflict, "USERNAME_ALREADY_EXISTS", "用户名已存在", nil)
			return
		}
		writeError(w, http.StatusInternalServerError, "更新用户失败")
		return
	}
	a.addLog(r.Context(), apiUser(r), "更新用户", "user", id, strings.Join(logParts, "; "))
	if passwordChanged && id == userID(apiUser(r)) {
		session, _ := a.sessionFromRequest(r)
		a.setSession(w, sessionState{
			UserID:         id,
			ActiveBabyID:   session.ActiveBabyID,
			SessionVersion: sessionVersion,
		})
	}
	updatedUsername := stringValue(target["username"])
	if input.Username.Set && input.Username.Value != nil {
		updatedUsername = strings.TrimSpace(*input.Username.Value)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":          "用户已更新",
		"username":         updatedUsername,
		"role":             updatedRole,
		"elder_mode":       elderMode == 1,
		"elder_ui_scale":   storedUIScale,
		"elder_text_scale": storedTextScale,
	})
}

func (a *App) getAuditLogs(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	page, pageSize, err := paginationParams(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	total, err := a.countRows(r.Context(), "SELECT COUNT(*) FROM audit_logs")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载操作日志失败")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT id, user_id, username, action, target_type, target_id, detail, created_at
		FROM audit_logs ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		pageSize, pageOffset(page, pageSize))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载操作日志失败")
		return
	}
	defer rows.Close()
	logs := make([]auditLogDTO, 0)
	for rows.Next() {
		value, err := scanAuditLog(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "加载操作日志失败")
			return
		}
		logs = append(logs, value)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "加载操作日志失败")
		return
	}
	writePaginated(w, logs, total, page, pageSize)
}

func (a *App) getStats(w http.ResponseWriter, r *http.Request) {
	row, err := a.queryOne(r.Context(), `
		SELECT COUNT(*) AS total_records,
		       COALESCE(SUM(CASE WHEN type = 'feed' THEN 1 ELSE 0 END), 0) AS total_feeds,
		       COALESCE(SUM(CASE WHEN type = 'feed' THEN amount ELSE 0 END), 0) AS total_ml,
		       COUNT(DISTINCT date(timestamp)) AS tracked_days
		FROM records`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载统计失败")
		return
	}
	pending, err := a.queryOne(r.Context(),
		"SELECT COUNT(*) AS c FROM users WHERE status = 'pending'")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载统计失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_records": row["total_records"],
		"total_feeds":   row["total_feeds"],
		"total_ml":      round(floatValue(row["total_ml"])),
		"tracked_days":  row["tracked_days"],
		"pending_users": pending["c"],
	})
}
