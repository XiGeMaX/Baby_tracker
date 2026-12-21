package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type backupTable struct {
	Columns []string         `json:"columns"`
	Rows    []map[string]any `json:"rows"`
}

type backupPayload struct {
	Version    any                    `json:"version"`
	ExportedAt string                 `json:"exported_at"`
	Tables     map[string]backupTable `json:"tables"`
}

const currentBackupVersion = 6

var backupColumns = map[string][]string{
	"babies":                    {"id", "name", "gender", "birth_date", "weight", "is_premature", "color", "created_at"},
	"records":                   {"id", "baby_id", "sync_group_id", "user_id", "type", "sub_type", "amount", "duration", "color", "consistency", "temperature", "note", "timestamp", "food_unit", "created_at"},
	"settings":                  {"id", "key", "value", "updated_at"},
	"users":                     {"id", "username", "password_hash", "nickname", "role", "status", "session_version", "is_primary_admin", "elder_mode", "elder_ui_scale", "elder_text_scale", "created_at"},
	"quick_buttons":             {"id", "type", "sub_type", "label", "amount", "sort_order", "is_active", "food_unit", "created_at"},
	"weight_logs":               {"id", "baby_id", "weight", "height", "recorded_date", "note", "created_at"},
	"vaccine_records":           {"id", "baby_id", "sync_group_id", "vaccine_name", "dose_index", "vaccinated_date", "note", "created_at"},
	"vaccine_plan_overrides":    {"baby_id", "vaccine_name", "dose_index", "custom_due_date"},
	"vaccine_plan_deleted":      {"baby_id", "vaccine_name", "dose_index"},
	"vaccine_custom_plans":      {"id", "baby_id", "vaccine_name", "dose_index", "due_date", "note", "created_at"},
	"health_followup_records":   {"id", "baby_id", "label", "completed_date", "note", "created_at"},
	"health_followup_overrides": {"baby_id", "label", "custom_due_date"},
	"countdown_events":          {"id", "baby_id", "title", "target_date", "note", "created_at"},
}

var restoreOrder = []string{
	"babies", "users", "settings", "quick_buttons", "records", "weight_logs",
	"vaccine_records", "vaccine_plan_overrides", "vaccine_plan_deleted",
	"vaccine_custom_plans", "health_followup_records", "health_followup_overrides",
	"countdown_events",
}

func (a *App) exportCSV(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	rows, err := a.queryMaps(r.Context(), `
		SELECT records.*, babies.name AS baby_name
		FROM records
		LEFT JOIN babies ON babies.id = records.baby_id
		ORDER BY records.timestamp DESC, records.id DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出失败")
		return
	}
	typeMap := map[string]string{
		"feed": "喂养", "excrete": "排泄", "symptom": "症状", "supplement": "补充",
	}
	subTypeMap := map[string]string{
		"breast_left": "母乳(左)", "breast_right": "母乳(右)", "formula": "配方奶", "water": "水",
		"urine": "尿", "stool": "便", "both": "尿+便", "vomit": "呕吐", "fever": "发热",
		"jaundice": "黄疸", "rash": "皮疹", "vitamin_d": "维D", "vitamin_ad": "维AD",
		"iron": "铁剂", "calcium": "钙剂", "dha": "DHA", "probiotics": "益生菌",
	}
	var output bytes.Buffer
	output.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(&output)
	_ = writer.Write([]string{"ID", "宝宝", "类型", "子类型", "量(ml)", "时长(分)", "颜色", "性状", "体温", "备注", "时间"})
	for _, row := range rows {
		typ := stringValue(row["type"])
		subType := stringValue(row["sub_type"])
		if label := typeMap[typ]; label != "" {
			typ = label
		}
		if label := subTypeMap[subType]; label != "" {
			subType = label
		}
		_ = writer.Write([]string{
			cellString(row["id"]),
			cellString(row["baby_name"]),
			cellString(typ),
			cellString(subType),
			cellString(row["amount"]),
			cellString(row["duration"]),
			cellString(row["color"]),
			cellString(row["consistency"]),
			cellString(row["temperature"]),
			cellString(row["note"]),
			cellString(row["timestamp"]),
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		writeError(w, http.StatusInternalServerError, "导出失败")
		return
	}
	filename := "baby_records_" + today().Format("2006-01-02") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(output.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(output.Bytes())
	a.addLog(r.Context(), apiUser(r), "导出CSV", "data", 0,
		fmt.Sprintf("%d条记录", len(rows)))
}

func (a *App) backupExport(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	payload := backupPayload{
		Version:    currentBackupVersion,
		ExportedAt: time.Now().Format(time.RFC3339Nano),
		Tables:     make(map[string]backupTable, len(backupColumns)),
	}
	tableNames := make([]string, 0, len(backupColumns))
	for table := range backupColumns {
		tableNames = append(tableNames, table)
	}
	sort.Strings(tableNames)
	for _, table := range tableNames {
		columns := backupColumns[table]
		rows, err := a.queryMaps(r.Context(),
			"SELECT "+strings.Join(columns, ",")+" FROM "+table)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "导出备份失败")
			return
		}
		payload.Tables[table] = backupTable{Columns: columns, Rows: rows}
	}
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出备份失败")
		return
	}
	filename := "baby_backup_" + today().Format("2006-01-02") + ".json"
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	a.addLog(r.Context(), apiUser(r), "导出备份", "data", 0, "完整数据库备份")
}

func (a *App) backupRestore(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	// #nosec G120 -- the request body is capped to 64 MiB before parsing.
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeError(w, http.StatusRequestEntityTooLarge, "备份文件超过大小限制")
		} else {
			writeError(w, http.StatusBadRequest, "文件解析失败")
		}
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择备份文件")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取备份文件失败")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var payload backupPayload
	if err := decoder.Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "文件解析失败: "+err.Error())
		return
	}
	if payload.Version == nil || payload.Tables == nil {
		writeError(w, http.StatusBadRequest, "无效的备份文件格式")
		return
	}
	version, err := backupVersionNumber(payload.Version)
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份版本无效")
		return
	}
	if version > currentBackupVersion {
		writeError(w, http.StatusBadRequest, "备份版本高于当前支持版本")
		return
	}
	if version < 2 {
		legacyBabyID := int64(0)
		if babies, ok := payload.Tables["babies"]; ok {
			for _, row := range babies.Rows {
				id := intValue(row["id"])
				if id > 0 && (legacyBabyID == 0 || id < legacyBabyID) {
					legacyBabyID = id
				}
			}
		}
		if legacyBabyID == 0 {
			legacyBabyID, err = a.firstBabyID(r.Context())
			if err != nil {
				writeError(w, http.StatusBadRequest, "备份缺少可用的宝宝归属")
				return
			}
		}
		for _, table := range babyScopedBackupTables {
			data, ok := payload.Tables[table]
			if !ok {
				continue
			}
			hasBabyID := false
			for _, column := range data.Columns {
				if column == "baby_id" {
					hasBabyID = true
					break
				}
			}
			if !hasBabyID {
				data.Columns = append(data.Columns, "baby_id")
			}
			for index := range data.Rows {
				if data.Rows[index] == nil {
					data.Rows[index] = map[string]any{}
				}
				if data.Rows[index]["baby_id"] == nil {
					data.Rows[index]["baby_id"] = legacyBabyID
				}
			}
			payload.Tables[table] = data
		}
	}
	if users, ok := payload.Tables["users"]; ok {
		hasSessionVersion := false
		for _, column := range users.Columns {
			if column == "session_version" {
				hasSessionVersion = true
				break
			}
		}
		if !hasSessionVersion {
			users.Columns = append(users.Columns, "session_version")
			legacySessionVersion := time.Now().UnixNano()
			if legacySessionVersion <= 1 {
				legacySessionVersion = 2
			}
			for index := range users.Rows {
				if users.Rows[index] == nil {
					users.Rows[index] = map[string]any{}
				}
				users.Rows[index]["session_version"] = legacySessionVersion
			}
			payload.Tables["users"] = users
		}
	}

	// Validate every supplied table before changing the database so malformed
	// files cannot leave a partial restore behind.
	for table, data := range payload.Tables {
		allowedColumns, ok := backupColumns[table]
		if !ok {
			writeError(w, http.StatusBadRequest, "备份文件包含未知的数据表")
			return
		}
		allowed := make(map[string]bool, len(allowedColumns))
		for _, column := range allowedColumns {
			allowed[column] = true
		}
		seenColumns := make(map[string]bool, len(data.Columns))
		for _, column := range data.Columns {
			if !allowed[column] || seenColumns[column] {
				writeError(w, http.StatusBadRequest, "备份文件包含无效的数据列")
				return
			}
			seenColumns[column] = true
		}
		if len(data.Rows) > 0 && len(data.Columns) == 0 {
			writeError(w, http.StatusBadRequest, "备份文件缺少数据列")
			return
		}
		if table == "babies" && seenColumns["color"] {
			for _, row := range data.Rows {
				color, colorErr := normalizeBabyColor(stringValue(row["color"]))
				if colorErr != nil {
					writeError(w, http.StatusBadRequest, "备份中的宝宝主题色格式无效")
					return
				}
				row["color"] = color
			}
		}
	}

	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "恢复备份失败")
		return
	}
	defer tx.Rollback()
	counts := make(map[string]int, len(restoreOrder))
	for _, table := range restoreOrder {
		data, ok := payload.Tables[table]
		if !ok {
			continue
		}
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM "+table); err != nil {
			writeError(w, http.StatusInternalServerError, "恢复备份失败")
			return
		}
		placeholders := make([]string, len(data.Columns))
		for index := range placeholders {
			placeholders[index] = "?"
		}
		query := "INSERT INTO " + table + " (" + strings.Join(data.Columns, ",") +
			") VALUES (" + strings.Join(placeholders, ",") + ")"
		count := 0
		for _, row := range data.Rows {
			values := make([]any, len(data.Columns))
			for index, column := range data.Columns {
				values[index] = row[column]
			}
			result, err := tx.ExecContext(r.Context(), query, values...)
			if err != nil {
				writeError(w, http.StatusBadRequest, "备份数据无效: "+err.Error())
				return
			}
			if affected, affectedErr := result.RowsAffected(); affectedErr == nil {
				count += int(affected)
			}
		}
		counts[table] = count
	}
	if err := ensurePrimaryAdmin(r.Context(), tx); err != nil {
		writeError(w, http.StatusInternalServerError, "恢复主管理员状态失败")
		return
	}
	if err := validateRestoredDatabase(r.Context(), tx); err != nil {
		var consistencyErr backupConsistencyError
		if errors.As(err, &consistencyErr) {
			writeError(w, http.StatusBadRequest, consistencyErr.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "校验恢复数据失败")
		}
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "恢复备份失败")
		return
	}
	a.refreshSessionAfterRestore(w, r)
	detail, _ := json.Marshal(counts)
	a.addLog(r.Context(), apiUser(r), "恢复备份", "data", 0, "恢复: "+string(detail))
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "备份已恢复",
		"counts":  counts,
	})
}

var babyScopedBackupTables = []string{
	"records",
	"weight_logs",
	"vaccine_records",
	"vaccine_plan_overrides",
	"vaccine_plan_deleted",
	"vaccine_custom_plans",
	"health_followup_records",
	"health_followup_overrides",
	"countdown_events",
}

type backupConsistencyError struct {
	message string
}

func (e backupConsistencyError) Error() string {
	return e.message
}

func validateRestoredDatabase(ctx context.Context, tx *sql.Tx) error {
	var babyCount int64
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM babies").Scan(&babyCount); err != nil {
		return fmt.Errorf("count restored babies: %w", err)
	}
	if babyCount == 0 {
		return backupConsistencyError{message: "备份至少需要保留一个宝宝"}
	}

	var approvedAdminCount int64
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE role = 'admin' AND status = 'approved'",
	).Scan(&approvedAdminCount); err != nil {
		return fmt.Errorf("count restored administrators: %w", err)
	}
	if approvedAdminCount == 0 {
		return backupConsistencyError{message: "备份至少需要保留一个已批准的管理员"}
	}

	referenceChecks := []struct {
		label string
		query string
	}{
		{
			label: "日常记录",
			query: `SELECT COUNT(*) FROM records AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "成长记录",
			query: `SELECT COUNT(*) FROM weight_logs AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "疫苗记录",
			query: `SELECT COUNT(*) FROM vaccine_records AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "疫苗计划调整",
			query: `SELECT COUNT(*) FROM vaccine_plan_overrides AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "已删除疫苗计划",
			query: `SELECT COUNT(*) FROM vaccine_plan_deleted AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "自定义疫苗计划",
			query: `SELECT COUNT(*) FROM vaccine_custom_plans AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "健康随访记录",
			query: `SELECT COUNT(*) FROM health_followup_records AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "健康随访计划调整",
			query: `SELECT COUNT(*) FROM health_followup_overrides AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
		{
			label: "倒数日",
			query: `SELECT COUNT(*) FROM countdown_events AS item
				WHERE NOT EXISTS (SELECT 1 FROM babies WHERE babies.id = item.baby_id)`,
		},
	}
	for _, check := range referenceChecks {
		var invalidCount int64
		if err := tx.QueryRowContext(ctx, check.query).Scan(&invalidCount); err != nil {
			return fmt.Errorf("validate restored %s references: %w", check.label, err)
		}
		if invalidCount > 0 {
			return backupConsistencyError{
				message: fmt.Sprintf("备份中的%s引用了不存在的宝宝", check.label),
			}
		}
	}
	return nil
}

func backupVersionNumber(value any) (int, error) {
	switch version := value.(type) {
	case json.Number:
		parsed, err := version.Int64()
		return int(parsed), err
	case float64:
		return int(version), nil
	case int:
		return version, nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(version))
		return parsed, err
	default:
		return 0, fmt.Errorf("unsupported backup version type %T", value)
	}
}

func (a *App) clearData(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	var input struct {
		Date        string `json:"date"`
		ResponseDay string `json:"_date"`
	}
	if err := decodeOptionalJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	targetDate := strings.TrimSpace(r.URL.Query().Get("date"))
	if targetDate == "" {
		targetDate = strings.TrimSpace(input.Date)
	}
	if targetDate == "" {
		targetDate = strings.TrimSpace(input.ResponseDay)
	}
	if targetDate != "" {
		if _, err := parseDate(targetDate); err != nil {
			writeValidationError(w, "日期格式无效，需 YYYY-MM-DD", nil)
			return
		}
	}
	if _, err := a.db.ExecContext(r.Context(), "DELETE FROM records"); err != nil {
		writeError(w, http.StatusInternalServerError, "清除数据失败")
		return
	}
	a.addLog(r.Context(), user, "清除数据", "data", 0, "清除所有记录")
	summary, err := a.todaySummaryData(r.Context(), targetDate, user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载今日概览失败")
		return
	}
	summary["message"] = "所有记录已清除"
	writeJSON(w, http.StatusOK, summary)
}

func cellString(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return csvSafeText(typed)
	case []byte:
		return csvSafeText(string(typed))
	case float64:
		return formatNumber(typed)
	case float32:
		return formatNumber(float64(typed))
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(typed)
	default:
		return csvSafeText(fmt.Sprint(typed))
	}
}

func csvSafeText(value string) string {
	if value == "" {
		return ""
	}
	switch value[0] {
	case '\t', '\r', '\n':
		return "'" + value
	}
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + value
	default:
		return value
	}
}
