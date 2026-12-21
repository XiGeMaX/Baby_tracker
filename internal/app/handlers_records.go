package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	recentRecordsDefaultLimit = 10
	recentRecordsMax          = 50
)

type recentRecordsResponse struct {
	Data    []recordDTO `json:"data"`
	Limit   int         `json:"limit"`
	Offset  int         `json:"offset"`
	Total   int         `json:"total"`
	HasMore bool        `json:"has_more"`
}

func apiUser(r *http.Request) map[string]any {
	state := requestStateFrom(r.Context())
	if state == nil {
		return nil
	}
	return state.User
}

func (a *App) getQuickButtons(w http.ResponseWriter, r *http.Request) {
	page, pageSize, err := paginationParams(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	where := " WHERE is_active = 1"
	args := []any{}
	if isAdmin(apiUser(r)) {
		where = ""
	}
	total, err := a.countRows(r.Context(), "SELECT COUNT(*) FROM quick_buttons"+where)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载按钮失败")
		return
	}
	rows, err := a.queryQuickButtonDTOs(r.Context(),
		"SELECT "+quickButtonSelectColumns+" FROM quick_buttons"+where+
			" ORDER BY sort_order, id LIMIT ? OFFSET ?",
		append(args, pageSize, pageOffset(page, pageSize))...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载按钮失败")
		return
	}
	writePaginated(w, rows, total, page, pageSize)
}

func (a *App) createQuickButton(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	raw, err := readJSONBody(w, r, false)
	if err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	var input quickButtonCreateInput
	if err := decodeJSONPayload(raw, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	input.Type = strings.TrimSpace(input.Type)
	input.SubType = strings.TrimSpace(input.SubType)
	input.Label = strings.TrimSpace(input.Label)
	input.FoodUnit = strings.TrimSpace(input.FoodUnit)
	if err := validateQuickButtonState(input.Type, input.SubType, input.Label, input.Amount, input.SortOrder); err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	sortOrder := int64(0)
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	amount := float64(0)
	if input.Amount != nil {
		amount = *input.Amount
	}
	isActive := true
	if input.IsActive != nil {
		isActive = bool(*input.IsActive)
	}
	a.runIdempotentJSON(w, r, raw, func(target http.ResponseWriter) {
		tx, err := a.db.BeginTx(r.Context(), nil)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "添加按钮失败")
			return
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(r.Context(),
			"UPDATE quick_buttons SET sort_order = sort_order + 1 WHERE sort_order >= ?", sortOrder); err != nil {
			writeError(target, http.StatusInternalServerError, "添加按钮失败")
			return
		}
		result, err := tx.ExecContext(r.Context(),
			`INSERT INTO quick_buttons
			 (type, sub_type, label, amount, sort_order, is_active, food_unit)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			input.Type, input.SubType, input.Label, amount, sortOrder, boolToInt(isActive), input.FoodUnit,
		)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "添加按钮失败")
			return
		}
		if err := tx.Commit(); err != nil {
			writeError(target, http.StatusInternalServerError, "添加按钮失败")
			return
		}
		id, _ := result.LastInsertId()
		a.addLog(r.Context(), user, "添加按钮", "quick_button", id, input.Label)
		writeJSON(target, http.StatusCreated, map[string]any{"message": "已添加", "id": id})
	})
}

func (a *App) updateQuickButton(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	existing, err := a.quickButtonDTOByID(r.Context(), id, false)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "按钮不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载按钮失败")
		return
	}
	var input quickButtonPatchInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	typ, subType, label := existing.Type, existing.SubType, existing.Label
	amount, sortOrder, isActive, foodUnit := existing.Amount, existing.SortOrder, existing.IsActive, existing.FoodUnit
	if input.Type.Set {
		if input.Type.Value == nil {
			writeValidationError(w, "type 不能为 null", nil)
			return
		}
		typ = strings.TrimSpace(*input.Type.Value)
	}
	if input.SubType.Set {
		if input.SubType.Value == nil {
			writeValidationError(w, "sub_type 不能为 null", nil)
			return
		}
		subType = strings.TrimSpace(*input.SubType.Value)
	}
	if input.Label.Set {
		if input.Label.Value == nil {
			writeValidationError(w, "label 不能为 null", nil)
			return
		}
		label = strings.TrimSpace(*input.Label.Value)
	}
	if input.Amount.Set {
		if input.Amount.Value == nil {
			writeValidationError(w, "amount 不能为 null", nil)
			return
		}
		amount = *input.Amount.Value
	}
	if input.SortOrder.Set {
		if input.SortOrder.Value == nil {
			writeValidationError(w, "sort_order 不能为 null", nil)
			return
		}
		sortOrder = *input.SortOrder.Value
	}
	if input.IsActive.Set {
		if input.IsActive.Value == nil {
			writeValidationError(w, "is_active 不能为 null", nil)
			return
		}
		isActive = bool(*input.IsActive.Value)
	}
	if input.FoodUnit.Set {
		foodUnit = optionalStringValue(input.FoodUnit.Value)
	}
	if err := validateQuickButtonState(typ, subType, label, &amount, &sortOrder); err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}

	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新按钮失败")
		return
	}
	defer tx.Rollback()
	if input.SortOrder.Set {
		oldOrder := existing.SortOrder
		newOrder := sortOrder
		if oldOrder != newOrder {
			if newOrder > oldOrder {
				_, err = tx.ExecContext(r.Context(),
					"UPDATE quick_buttons SET sort_order = sort_order - 1 WHERE sort_order > ? AND sort_order <= ? AND id != ?",
					oldOrder, newOrder, id)
			} else {
				_, err = tx.ExecContext(r.Context(),
					"UPDATE quick_buttons SET sort_order = sort_order + 1 WHERE sort_order >= ? AND sort_order < ? AND id != ?",
					newOrder, oldOrder, id)
			}
			if err != nil {
				writeError(w, http.StatusInternalServerError, "更新按钮排序失败")
				return
			}
		}
	}
	result, err := tx.ExecContext(r.Context(), `
		UPDATE quick_buttons
		SET type = ?, sub_type = ?, label = ?, amount = ?, sort_order = ?, is_active = ?, food_unit = ?
		WHERE id = ?`,
		typ, subType, label, amount, sortOrder, boolToInt(isActive), foodUnit, id,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新按钮失败")
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(w, http.StatusNotFound, "按钮不存在")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "更新按钮失败")
		return
	}
	a.addLog(r.Context(), user, "修改按钮", "quick_button", id, label)
	writeJSON(w, http.StatusOK, map[string]any{"message": "已更新"})
}

func (a *App) reorderQuickButtons(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	var input struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	seen := make(map[int64]bool, len(input.IDs))
	for _, id := range input.IDs {
		if id <= 0 || seen[id] {
			writeValidationError(w, "ids 必须包含不重复的正整数", nil)
			return
		}
		seen[id] = true
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新排序失败")
		return
	}
	defer tx.Rollback()
	for index, id := range input.IDs {
		result, err := tx.ExecContext(r.Context(),
			"UPDATE quick_buttons SET sort_order = ? WHERE id = ?", index+1, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "更新排序失败")
			return
		}
		if affected, _ := result.RowsAffected(); affected == 0 {
			writeError(w, http.StatusNotFound, "按钮不存在")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "更新排序失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "排序已更新"})
}

func (a *App) deleteQuickButton(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	existing, err := a.queryOne(r.Context(), "SELECT sort_order FROM quick_buttons WHERE id = ?", id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "按钮不存在")
		return
	}
	if err != nil && !isNoRows(err) {
		writeError(w, http.StatusInternalServerError, "删除按钮失败")
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除按钮失败")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM quick_buttons WHERE id = ?", id); err != nil {
		writeError(w, http.StatusInternalServerError, "删除按钮失败")
		return
	}
	if existing != nil {
		if _, err := tx.ExecContext(r.Context(),
			"UPDATE quick_buttons SET sort_order = sort_order - 1 WHERE sort_order > ?",
			intValue(existing["sort_order"])); err != nil {
			writeError(w, http.StatusInternalServerError, "删除按钮失败")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "删除按钮失败")
		return
	}
	a.addLog(r.Context(), user, "删除按钮", "quick_button", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"message": "已删除"})
}

func (a *App) quickRecord(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	button, err := a.quickButtonDTOByID(r.Context(), id, true)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "按钮不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载按钮失败")
		return
	}
	raw, err := readJSONBody(w, r, true)
	if err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	var input quickRecordInput
	if len(raw) > 0 {
		if err := decodeJSONPayload(raw, &input); err != nil {
			writeError(w, http.StatusBadRequest, "请求格式无效")
			return
		}
	}
	timestamp := strings.TrimSpace(input.Timestamp)
	if timestamp == "" {
		timestamp = nowTimestamp()
	}
	timestamp, err = parseTimestamp(timestamp)
	if err != nil {
		writeValidationError(w, "timestamp 格式无效，需 YYYY-MM-DD HH:MM:SS", nil)
		return
	}
	targetDate := strings.TrimSpace(input.Date)
	if targetDate != "" {
		if _, err := parseDate(targetDate); err != nil {
			writeValidationError(w, "date 格式无效，需 YYYY-MM-DD", nil)
			return
		}
	}
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a.runIdempotentJSON(w, r, raw, func(target http.ResponseWriter) {
		recordID, syncedBabyIDs, syncedRecordIDs, err := a.createRecordSynced(r.Context(), babyID, recordCreateValues{
			UserID:    userID(user),
			Type:      button.Type,
			SubType:   button.SubType,
			Amount:    pointerFloatAsAny(button.Amount),
			Timestamp: timestamp,
			FoodUnit:  button.FoodUnit,
		})
		if err != nil {
			writeError(target, http.StatusInternalServerError, "记录失败")
			return
		}
		a.addLog(r.Context(), user, "快速记录", "record", recordID,
			fmt.Sprintf("%s @ %s", button.Label, timestamp))
		summary, err := a.todaySummaryData(withBabyID(r.Context(), babyID), targetDate, user)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "加载今日概览失败")
			return
		}
		if len(syncedBabyIDs) > 0 {
			summary["synced_baby_ids"] = syncedBabyIDs
			summary["synced_record_ids"] = syncedRecordIDs
		}
		summary["message"] = "记录成功"
		summary["record_id"] = recordID
		writeJSON(target, http.StatusCreated, summary)
	})
}

func (a *App) recordDates(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, pageSize, err := paginationParams(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	total, err := a.countRows(r.Context(),
		"SELECT COUNT(DISTINCT substr(timestamp, 1, 10)) FROM records WHERE baby_id = ?", babyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载日期失败")
		return
	}
	rows, err := a.queryMaps(r.Context(),
		`SELECT DISTINCT substr(timestamp, 1, 10) AS d
		 FROM records WHERE baby_id = ? ORDER BY d LIMIT ? OFFSET ?`,
		babyID, pageSize, pageOffset(page, pageSize))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载日期失败")
		return
	}
	dates := make([]string, 0, len(rows))
	for _, row := range rows {
		if date := stringValue(row["d"]); date != "" {
			dates = append(dates, date)
		}
	}
	writePaginated(w, dates, total, page, pageSize)
}

func (a *App) getRecord(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	record, err := a.recordDTOByID(r.Context(), id, babyID)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "记录不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载记录失败")
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (a *App) getRecords(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	recordDate := queryValue(r, "date", today().Format("2006-01-02"))
	if _, err := parseDate(recordDate); err != nil {
		writeValidationError(w, "日期格式无效，需 YYYY-MM-DD", nil)
		return
	}
	recordType := strings.TrimSpace(r.URL.Query().Get("type"))
	if recordType != "" && !validRecordType(recordType) {
		writeValidationError(w, "无效的记录类型", nil)
		return
	}
	page, pageSize, err := paginationParams(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	start, end := dayRange(recordDate)
	where := " WHERE baby_id = ? AND timestamp >= ? AND timestamp <= ?"
	args := []any{babyID, start, end}
	if recordType != "" {
		where += " AND type = ?"
		args = append(args, recordType)
	}
	total, err := a.countRows(r.Context(), "SELECT COUNT(*) FROM records"+where, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载记录失败")
		return
	}
	query := "SELECT " + recordSelectColumns + " FROM records" + where +
		" ORDER BY timestamp DESC, id DESC LIMIT ? OFFSET ?"
	rows, err := a.queryRecordDTOs(r.Context(),
		query, append(args, pageSize, pageOffset(page, pageSize))...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载记录失败")
		return
	}
	writePaginated(w, rows, total, page, pageSize)
}

func (a *App) getRecentRecords(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	limit := recentRecordsDefaultLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 || parsed > recentRecordsMax {
			writeValidationError(w, fmt.Sprintf("limit 必须是 1 到 %d 的整数", recentRecordsMax), nil)
			return
		}
		limit = parsed
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 0 {
			writeValidationError(w, "offset 必须是非负整数", nil)
			return
		}
		offset = parsed
	}

	storedTotal, err := a.countRows(r.Context(),
		"SELECT COUNT(*) FROM records WHERE baby_id = ?", babyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载最近记录失败")
		return
	}
	total := storedTotal
	if total > recentRecordsMax {
		total = recentRecordsMax
	}
	if offset >= total {
		writeJSON(w, http.StatusOK, recentRecordsResponse{
			Data:   []recordDTO{},
			Limit:  limit,
			Offset: offset,
			Total:  total,
		})
		return
	}
	if remaining := total - offset; limit > remaining {
		limit = remaining
	}

	rows, err := a.queryRecordDTOs(r.Context(),
		"SELECT "+recordSelectColumns+
			" FROM records WHERE baby_id = ? ORDER BY timestamp DESC, id DESC LIMIT ? OFFSET ?",
		babyID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载最近记录失败")
		return
	}
	writeJSON(w, http.StatusOK, recentRecordsResponse{
		Data:    rows,
		Limit:   limit,
		Offset:  offset,
		Total:   total,
		HasMore: offset+len(rows) < total,
	})
}

func (a *App) createRecord(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	raw, err := readJSONBody(w, r, false)
	if err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	var input recordCreateInput
	if err := decodeJSONPayload(raw, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	values, err := normalizeRecordCreateInput(input, userID(user))
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a.runIdempotentJSON(w, r, raw, func(target http.ResponseWriter) {
		recordID, syncedBabyIDs, syncedRecordIDs, err := a.createRecordSynced(r.Context(), babyID, values)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "创建记录失败")
			return
		}
		a.addLog(r.Context(), user, "创建记录", "record", recordID,
			fmt.Sprintf("%s/%s %sml", values.Type, values.SubType, stringValue(values.Amount)))
		summary, err := a.todaySummaryData(withBabyID(r.Context(), babyID), input.ResponseDay, user)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "加载今日概览失败")
			return
		}
		if len(syncedBabyIDs) > 0 {
			summary["synced_baby_ids"] = syncedBabyIDs
			summary["synced_record_ids"] = syncedRecordIDs
		}
		summary["message"] = "记录成功"
		summary["record_id"] = recordID
		writeJSON(target, http.StatusCreated, summary)
	})
}

func (a *App) updateRecord(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	existing, err := a.recordDTOByID(r.Context(), id, babyID)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "记录不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载记录失败")
		return
	}
	var input recordPatchInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	values, err := applyRecordPatch(recordCreateValuesFromDTO(existing), input)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	affected, err := a.updateRecordSynced(r.Context(), id, babyID, existing.Type, values)
	if err != nil {
		if isNoRows(err) {
			writeError(w, http.StatusNotFound, "记录不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "更新记录失败")
		return
	}
	a.addLog(r.Context(), user, "编辑记录", "record", id, recordChangesFromValues(existing, values))
	responseDay := ""
	if input.ResponseDay.Set && input.ResponseDay.Value != nil {
		responseDay = *input.ResponseDay.Value
	}
	summary, err := a.todaySummaryData(withBabyID(r.Context(), babyID), responseDay, user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载今日概览失败")
		return
	}
	summary["message"] = "已更新"
	if affected > 1 {
		summary["synced_record_count"] = affected - 1
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) deleteRecord(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	responseDate, err := dateQueryValue(r, "date", today().Format(apiDateLayout))
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	existing, err := a.recordDTOByID(r.Context(), id, babyID)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "记录不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载记录失败")
		return
	}
	affected, err := a.deleteRecordSynced(r.Context(), id, babyID, existing.Type)
	if err != nil {
		if isNoRows(err) {
			writeError(w, http.StatusNotFound, "记录不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除记录失败")
		return
	}
	a.addLog(r.Context(), user, "删除记录", "record", id,
		fmt.Sprintf("%s/%s %sml @ %s", existing.Type, existing.SubType,
			stringValue(existing.Amount), existing.Timestamp))
	summary, err := a.todaySummaryData(withBabyID(r.Context(), babyID), responseDate, user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载今日概览失败")
		return
	}
	summary["message"] = "已删除"
	if affected > 1 {
		summary["synced_record_count"] = affected - 1
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) todaySummary(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	targetDate, err := dateQueryValue(r, "date", today().Format(apiDateLayout))
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	summary, err := a.todaySummaryData(
		withBabyID(r.Context(), babyID),
		targetDate,
		apiUser(r),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载今日概览失败")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) latestFeed(ctx context.Context) (*recordDTO, error) {
	babyID, err := a.effectiveBabyID(ctx)
	if err != nil {
		return nil, err
	}
	record, err := scanRecord(a.db.QueryRowContext(ctx,
		"SELECT "+recordSelectColumns+
			" FROM records WHERE baby_id = ? AND type = 'feed' ORDER BY timestamp DESC, id DESC LIMIT 1",
		babyID))
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (a *App) todaySummaryData(ctx context.Context, targetDate string, user map[string]any) (map[string]any, error) {
	if strings.TrimSpace(targetDate) == "" {
		targetDate = today().Format("2006-01-02")
	}
	if _, err := parseDate(targetDate); err != nil {
		return nil, fmt.Errorf("invalid date: %w", err)
	}
	babyID, err := a.effectiveBabyID(ctx)
	if err != nil {
		return nil, err
	}
	babyValue, err := a.babyDTOByID(ctx, babyID)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	var baby *babyDTO
	if err == nil {
		baby = &babyValue
	}
	settings, err := a.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	estimate, err := estimateMilk(baby, settings)
	if err != nil {
		return nil, err
	}
	start, end := dayRange(targetDate)
	records, err := a.queryMaps(ctx,
		`SELECT type, sub_type, amount FROM records
		 WHERE baby_id = ? AND timestamp >= ? AND timestamp <= ? AND type IN ('feed', 'excrete')
		 ORDER BY timestamp ASC, id ASC`, babyID, start, end)
	if err != nil {
		return nil, err
	}
	var (
		totalFeedML float64
		feedCount   int64
		urineCount  int64
		stoolCount  int64
	)
	for _, record := range records {
		switch stringValue(record["type"]) {
		case "feed":
			if stringValue(record["sub_type"]) == "solid_food" {
				continue
			}
			feedCount++
			totalFeedML += floatValue(record["amount"])
		case "excrete":
			switch stringValue(record["sub_type"]) {
			case "urine", "both":
				urineCount++
			}
			switch stringValue(record["sub_type"]) {
			case "stool", "both":
				stoolCount++
			}
		}
	}
	targetML := intValue(estimate["daily_target_ml"])
	remainingML := math.Max(0, float64(targetML)-totalFeedML)
	feedsPerDay := intValue(estimate["estimated_feeds_per_day"])
	perFeedML := intValue(estimate["per_feed_ml"])
	if feedCount > 0 && totalFeedML > 0 {
		avgPerFeed := totalFeedML / float64(feedCount)
		dynamicFeeds := maxInt64(feedCount, round(float64(targetML)/avgPerFeed))
		if dynamicFeeds > feedCount {
			perFeedML = round(remainingML / float64(dynamicFeeds-feedCount))
		} else {
			perFeedML = round(avgPerFeed)
		}
		feedsPerDay = dynamicFeeds
	}
	feedsLeft := maxInt64(0, feedsPerDay-feedCount)
	feedProgress := 0.0
	if targetML > 0 {
		feedProgress = math.Min(1, totalFeedML/float64(targetML))
	}
	lastFeed, err := a.latestFeed(ctx)
	if err != nil {
		return nil, err
	}
	var lastFeedTime any
	if lastFeed != nil {
		lastFeedTime = lastFeed.Timestamp
	}
	recent, err := a.queryRecordDTOs(ctx,
		"SELECT "+recordSelectColumns+
			" FROM records WHERE baby_id = ? ORDER BY timestamp DESC, id DESC LIMIT 5", babyID)
	if err != nil {
		return nil, err
	}
	buttons := make([]quickButtonDTO, 0)
	if isApproved(user) {
		buttons, err = a.queryQuickButtonDTOs(ctx,
			"SELECT "+quickButtonSelectColumns+
				" FROM quick_buttons WHERE is_active = 1 ORDER BY sort_order, id")
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"date":                    targetDate,
		"total_feed_ml":           round(totalFeedML),
		"feed_count":              feedCount,
		"target_ml":               targetML,
		"remaining_ml":            round(remainingML),
		"estimated_feeds_per_day": feedsPerDay,
		"estimated_feeds_left":    feedsLeft,
		"feed_progress":           math.Round(feedProgress*1000) / 1000,
		"per_feed_ml":             perFeedML,
		"urine_count":             urineCount,
		"stool_count":             stoolCount,
		"last_feed_time":          lastFeedTime,
		"estimate":                estimate,
		"recent_records":          recent,
		"quick_buttons":           buttons,
		"logged_in":               isApproved(user),
		"is_admin":                isAdmin(user),
	}, nil
}

func (a *App) settingsMap(ctx context.Context) (map[string]string, error) {
	rows, err := a.queryMaps(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return nil, err
	}
	settings := make(map[string]string, len(rows))
	for _, row := range rows {
		settings[stringValue(row["key"])] = stringValue(row["value"])
	}
	return settings, nil
}

func estimateMilk(baby *babyDTO, settings map[string]string) (map[string]any, error) {
	coefficients := map[string]float64{
		"day0": 60, "day1": 60, "day2_3": 80, "day4_7": 100, "day8_14": 120,
		"day15_28": 135, "month1_3": 150, "month4_6": 150, "month4_6_cap": 900,
		"month6_12_base": 800, "month6_12_decay": 30, "month6_12_min": 600,
		"year1_plus": 500,
	}
	if raw := strings.TrimSpace(settings["milk_coefficients"]); raw != "" {
		var custom map[string]float64
		if err := json.Unmarshal([]byte(raw), &custom); err == nil {
			for key, value := range custom {
				coefficients[key] = value
			}
		}
	}
	feedsPerDay := 8
	if parsed, err := strconv.Atoi(settings["feeds_per_day"]); err == nil && parsed > 0 {
		feedsPerDay = parsed
	}
	customTarget := strings.TrimSpace(settings["custom_daily_target"])
	var (
		target float64
		method string
		detail string
	)
	if customTarget != "" {
		parsed, err := strconv.ParseFloat(customTarget, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid custom target: %w", err)
		}
		target = parsed
		method = "custom"
		detail = fmt.Sprintf("自定义目标: %.0fml/天", target)
	} else if baby != nil && baby.Weight > 0 {
		birthDate, err := parseDate(baby.BirthDate)
		if err != nil {
			return nil, fmt.Errorf("invalid birth date: %w", err)
		}
		ageDays := int(civilDaysBetween(birthDate, today()))
		weight := baby.Weight
		coefficientFor := func(age int, key, label string) (float64, string, string) {
			coefficient := coefficients[key]
			value := weight * coefficient
			return value, "weight",
				fmt.Sprintf("%s: %s × %.0fml/kg = %.0fml/天", label, formatNumber(weight), coefficient, value)
		}
		switch {
		case ageDays <= 0:
			target = coefficients["day0"]
			method = "weight"
			detail = fmt.Sprintf("出生首日: 固定 %.0fml/天", target)
		case ageDays <= 1:
			target, method, detail = coefficientFor(ageDays, "day1", "日龄1天")
		case ageDays <= 3:
			target, method, detail = coefficientFor(ageDays, "day2_3", fmt.Sprintf("日龄%d天", ageDays))
		case ageDays <= 7:
			target, method, detail = coefficientFor(ageDays, "day4_7", fmt.Sprintf("日龄%d天", ageDays))
		case ageDays <= 14:
			target, method, detail = coefficientFor(ageDays, "day8_14", fmt.Sprintf("日龄%d天", ageDays))
		case ageDays <= 28:
			target, method, detail = coefficientFor(ageDays, "day15_28", fmt.Sprintf("日龄%d天", ageDays))
		case ageDays <= 90:
			target, method, detail = coefficientFor(ageDays, "month1_3", fmt.Sprintf("%d月龄", ageDays/30))
		case ageDays <= 180:
			coefficient := coefficients["month4_6"]
			cap := coefficients["month4_6_cap"]
			target = math.Min(weight*coefficient, cap)
			method = "weight"
			detail = fmt.Sprintf("%d月龄: %s × %.0fml/kg = %.0fml/天(上限%.0fml)",
				ageDays/30, formatNumber(weight), coefficient, target, cap)
		case ageDays <= 365:
			ageMonths := ageDays / 30
			target = math.Max(
				coefficients["month6_12_min"],
				coefficients["month6_12_base"]-float64(ageMonths-6)*coefficients["month6_12_decay"],
			)
			method = "age_monthly"
			detail = fmt.Sprintf("%d月龄: 月均参考 %.0fml/天", ageMonths, target)
		default:
			target = coefficients["year1_plus"]
			method = "age_monthly"
			detail = fmt.Sprintf("1岁以上: 建议 %.0fml/天", target)
		}
	} else {
		target = 500
		method = "default"
		detail = "默认值: 500ml/天"
	}
	perFeed := int64(0)
	if feedsPerDay > 0 {
		perFeed = round(target / float64(feedsPerDay))
	}
	if perFeed < 10 {
		perFeed = 10
	}
	coefficientMap := make(map[string]any, len(coefficients))
	for key, value := range coefficients {
		coefficientMap[key] = value
	}
	return map[string]any{
		"daily_target_ml":         round(target),
		"per_feed_ml":             perFeed,
		"estimated_feeds_per_day": feedsPerDay,
		"method":                  method,
		"calculation_detail":      detail,
		"coefficients":            coefficientMap,
	}, nil
}

func recordChangesFromValues(existing recordDTO, updated recordCreateValues) string {
	changes := make([]string, 0, 9)
	appendChange := func(field string, oldValue, newValue any) {
		oldText := stringValue(oldValue)
		newText := stringValue(newValue)
		if oldText != newText {
			changes = append(changes, fmt.Sprintf("%s: '%s'->'%s'", field, oldText, newText))
		}
	}
	appendChange("type", existing.Type, updated.Type)
	appendChange("sub_type", existing.SubType, updated.SubType)
	appendChange("amount", optionalFloatValue(existing.Amount), updated.Amount)
	appendChange("duration", optionalIntValue(existing.Duration), updated.Duration)
	appendChange("color", existing.Color, updated.Color)
	appendChange("consistency", existing.Consistency, updated.Consistency)
	appendChange("temperature", optionalFloatValue(existing.Temperature), updated.Temperature)
	appendChange("note", existing.Note, updated.Note)
	appendChange("timestamp", existing.Timestamp, updated.Timestamp)
	appendChange("food_unit", existing.FoodUnit, updated.FoodUnit)
	if len(changes) == 0 {
		return "无变更"
	}
	sort.Strings(changes)
	return strings.Join(changes, "; ")
}

func nullableNumber(value any) any {
	if value == nil || strings.TrimSpace(stringValue(value)) == "" {
		return nil
	}
	return floatValue(value)
}

func pointerFloatAsAny(value float64) any {
	return value
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func dayRange(date string) (string, string) {
	return date + " 00:00:00", date + " 23:59:59"
}

func nowTimestamp() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func formatNumber(value float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", value), "0"), ".")
}
