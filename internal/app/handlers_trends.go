package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	minGrowthWeight = 0.1
	maxGrowthWeight = 100.0
	minGrowthHeight = 10.0
	maxGrowthHeight = 250.0
)

type growthQueryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (a *App) getGrowthLogs(w http.ResponseWriter, r *http.Request) {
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
		"SELECT COUNT(*) FROM weight_logs WHERE baby_id = ?", babyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载成长记录失败")
		return
	}
	rows, err := a.queryGrowthLogDTOs(r.Context(),
		"SELECT "+growthLogSelectColumns+
			" FROM weight_logs WHERE baby_id = ? ORDER BY recorded_date DESC, id DESC LIMIT ? OFFSET ?",
		babyID, pageSize, pageOffset(page, pageSize))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载成长记录失败")
		return
	}
	writePaginated(w, rows, total, page, pageSize)
}

func (a *App) addGrowthLog(w http.ResponseWriter, r *http.Request) {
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
	var input growthCreateInput
	if err := decodeJSONPayload(raw, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	values, err := normalizeGrowthInput(input)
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
		tx, err := a.db.BeginTx(r.Context(), nil)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "记录成长数据失败")
			return
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(r.Context(),
			"INSERT INTO weight_logs (baby_id, weight, height, recorded_date, note) VALUES (?, ?, ?, ?, ?)",
			babyID, optionalFloatValue(values.Weight), optionalFloatValue(values.Height),
			values.RecordedDate, values.Note)
		if err == nil {
			err = updateBabyWeightFromLatest(r.Context(), tx, babyID)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			writeError(target, http.StatusInternalServerError, "记录成长数据失败")
			return
		}
		id, _ := result.LastInsertId()
		a.addLog(r.Context(), user, "记录成长数据", "growth_log", id,
			growthValuesLogLabel(values))
		created, err := a.growthLogDTOByID(r.Context(), id, babyID)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "加载成长记录失败")
			return
		}
		writeJSON(target, http.StatusCreated, map[string]any{
			"message": "已记录",
			"data":    created,
		})
	})
}

func (a *App) updateGrowthLog(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusForbidden, "无权限")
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
	existing, err := a.growthLogDTOByID(r.Context(), id, babyID)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "成长记录不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载成长记录失败")
		return
	}
	var input growthPatchInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	values, err := applyGrowthPatch(existing, input)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新成长数据失败")
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(),
		"UPDATE weight_logs SET weight = ?, height = ?, recorded_date = ?, note = ? WHERE id = ? AND baby_id = ?",
		optionalFloatValue(values.Weight), optionalFloatValue(values.Height),
		values.RecordedDate, values.Note, id, babyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新成长数据失败")
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(w, http.StatusNotFound, "成长记录不存在")
		return
	}
	if err := updateBabyWeightFromLatest(r.Context(), tx, babyID); err != nil {
		writeError(w, http.StatusInternalServerError, "更新成长数据失败")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "更新成长数据失败")
		return
	}
	a.addLog(r.Context(), user, "编辑成长数据", "growth_log", id, growthValuesLogLabel(values))
	updated, err := a.growthLogDTOByID(r.Context(), id, babyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载成长记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已更新", "data": updated})
}

func (a *App) deleteGrowthLog(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可删除")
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
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除成长数据失败")
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(),
		"DELETE FROM weight_logs WHERE id = ? AND baby_id = ?", id, babyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除成长数据失败")
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(w, http.StatusNotFound, "成长记录不存在")
		return
	}
	if err := updateBabyWeightFromLatest(r.Context(), tx, babyID); err != nil {
		writeError(w, http.StatusInternalServerError, "删除成长数据失败")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "删除成长数据失败")
		return
	}
	a.addLog(r.Context(), user, "删除成长数据", "growth_log", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"message": "已删除"})
}

func growthValuesLogLabel(values growthValues) string {
	parts := make([]string, 0, 2)
	if values.Weight != nil {
		parts = append(parts, formatNumber(*values.Weight)+"kg")
	}
	if values.Height != nil {
		parts = append(parts, formatNumber(*values.Height)+"cm")
	}
	return fmt.Sprintf("%s @ %s", strings.Join(parts, " / "), values.RecordedDate)
}

func growthLogLabel(weight float64, hasWeight bool, height float64, hasHeight bool, recordedDate string) string {
	values := growthValues{RecordedDate: recordedDate}
	if hasWeight {
		values.Weight = &weight
	}
	if hasHeight {
		values.Height = &height
	}
	return growthValuesLogLabel(values)
}

func updateBabyWeightFromLatest(ctx context.Context, queryer growthQueryer, babyID int64) error {
	var weight float64
	err := queryer.QueryRowContext(ctx,
		`SELECT weight FROM weight_logs
		 WHERE baby_id = ? AND weight IS NOT NULL
		 ORDER BY recorded_date DESC, id DESC LIMIT 1`, babyID).Scan(&weight)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("query latest weight: %w", err)
	}
	if _, err := queryer.ExecContext(ctx,
		"UPDATE babies SET weight = ? WHERE id = ?", weight, babyID); err != nil {
		return fmt.Errorf("update latest baby weight: %w", err)
	}
	return nil
}

func (a *App) getTrends(w http.ResponseWriter, r *http.Request) {
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	days := queryInt(r, "days", 14)
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	mode := queryValue(r, "mode", "day")
	if mode != "day" && mode != "month" && mode != "hour" {
		mode = "day"
	}
	growthDays := queryInt(r, "growth_days", queryInt(r, "weight_days", days))
	if growthDays < 1 {
		growthDays = 1
	}
	if growthDays > 1825 {
		growthDays = 1825
	}
	hourDate := strings.TrimSpace(r.URL.Query().Get("date"))
	if _, err := parseDate(hourDate); err != nil {
		hourDate = ""
	}

	todayDate := today()
	startDate := todayDate.AddDate(0, 0, -(days - 1))
	growthStart := todayDate.AddDate(0, 0, -(growthDays - 1))
	startString := startDate.Format("2006-01-02")

	var (
		feedData    []map[string]any
		excreteData []map[string]any
		foodData    []map[string]any
	)
	periodFormat := "%Y-%m-%d"
	if mode == "month" {
		periodFormat = "%Y-%m"
	} else if mode == "hour" {
		periodFormat = "%H"
	}
	periodExpr := "CAST(strftime('" + periodFormat + "', timestamp) AS INTEGER)"
	if mode != "hour" {
		periodExpr = "strftime('" + periodFormat + "', timestamp)"
	}
	feedQuery := `SELECT ` + periodExpr + ` AS period,
		       COALESCE(SUM(amount), 0) AS total_ml,
		       COUNT(*) AS feed_count
		FROM records
		WHERE baby_id = ? AND type = 'feed' AND sub_type != 'solid_food'`
	excreteQuery := `SELECT ` + periodExpr + ` AS period,
		       SUM(CASE WHEN sub_type IN ('urine','both') THEN 1 ELSE 0 END) AS urine_count,
		       SUM(CASE WHEN sub_type IN ('stool','both') THEN 1 ELSE 0 END) AS stool_count
		FROM records
		WHERE baby_id = ? AND type = 'excrete'`
	foodQuery := `SELECT ` + periodExpr + ` AS period,
		       food_unit,
		       COALESCE(SUM(amount), 0) AS total_amount,
		       COUNT(*) AS food_count
		FROM records
		WHERE baby_id = ? AND type = 'feed' AND sub_type = 'solid_food'`
	if mode == "hour" && hourDate != "" {
		feedData, err = a.queryMaps(r.Context(), feedQuery+" AND date(timestamp) = ? GROUP BY period ORDER BY period", babyID, hourDate)
		if err == nil {
			excreteData, err = a.queryMaps(r.Context(), excreteQuery+" AND date(timestamp) = ? GROUP BY period ORDER BY period", babyID, hourDate)
		}
		if err == nil {
			foodData, err = a.queryMaps(r.Context(), foodQuery+" AND date(timestamp) = ? GROUP BY period, food_unit ORDER BY period", babyID, hourDate)
		}
	} else {
		feedData, err = a.queryMaps(r.Context(), feedQuery+" AND timestamp >= ? GROUP BY period ORDER BY period", babyID, startString)
		if err == nil {
			excreteData, err = a.queryMaps(r.Context(), excreteQuery+" AND timestamp >= ? GROUP BY period ORDER BY period", babyID, startString)
		}
		if err == nil {
			foodData, err = a.queryMaps(r.Context(), foodQuery+" AND timestamp >= ? GROUP BY period, food_unit ORDER BY period", babyID, startString)
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载趋势失败")
		return
	}

	feedMap := indexByPeriod(feedData)
	excreteMap := indexByPeriod(excreteData)
	daily := make([]map[string]any, 0)
	switch mode {
	case "hour":
		for hour := 0; hour < 24; hour++ {
			key := fmt.Sprint(hour)
			feed := feedMap[key]
			excrete := excreteMap[key]
			daily = append(daily, map[string]any{
				"label":       fmt.Sprintf("%02d:00", hour),
				"feed_ml":     mapNumeric(feed, "total_ml"),
				"feed_count":  mapNumeric(feed, "feed_count"),
				"urine_count": mapNumeric(excrete, "urine_count"),
				"stool_count": mapNumeric(excrete, "stool_count"),
			})
		}
	case "month":
		cursor := time.Date(startDate.Year(), startDate.Month(), 1, 0, 0, 0, 0, startDate.Location())
		endMonth := time.Date(todayDate.Year(), todayDate.Month(), 1, 0, 0, 0, 0, todayDate.Location())
		for !cursor.After(endMonth) {
			key := cursor.Format("2006-01")
			feed := feedMap[key]
			excrete := excreteMap[key]
			daily = append(daily, map[string]any{
				"label":       key,
				"feed_ml":     mapNumeric(feed, "total_ml"),
				"feed_count":  mapNumeric(feed, "feed_count"),
				"urine_count": mapNumeric(excrete, "urine_count"),
				"stool_count": mapNumeric(excrete, "stool_count"),
			})
			cursor = cursor.AddDate(0, 1, 0)
		}
	default:
		for offset := 0; offset < days; offset++ {
			key := startDate.AddDate(0, 0, offset).Format("2006-01-02")
			feed := feedMap[key]
			excrete := excreteMap[key]
			daily = append(daily, map[string]any{
				"label":       key,
				"date":        key,
				"feed_ml":     mapNumeric(feed, "total_ml"),
				"feed_count":  mapNumeric(feed, "feed_count"),
				"urine_count": mapNumeric(excrete, "urine_count"),
				"stool_count": mapNumeric(excrete, "stool_count"),
			})
		}
	}

	feedHours, err := a.queryMaps(r.Context(), `
		SELECT CAST(strftime('%H', timestamp) AS INTEGER) AS hour, COUNT(*) AS count
		FROM records WHERE baby_id = ? AND type = 'feed' AND timestamp >= ?
		GROUP BY hour ORDER BY hour`, babyID, startString)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载趋势失败")
		return
	}
	feedHoursByDay, err := a.queryMaps(r.Context(), `
		SELECT date(timestamp) AS date,
		       CAST(strftime('%H', timestamp) AS INTEGER) AS hour,
		       COUNT(*) AS count
		FROM records WHERE baby_id = ? AND type = 'feed' AND timestamp >= ?
		GROUP BY date, hour ORDER BY date, hour`, babyID, startString)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载趋势失败")
		return
	}
	growthLogs, err := a.queryMaps(r.Context(), `
			SELECT id, weight, height, recorded_date, note FROM weight_logs
			WHERE baby_id = ? AND recorded_date >= ? ORDER BY recorded_date, id`, babyID, growthStart.Format("2006-01-02"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载成长数据失败")
		return
	}
	babyValue, err := a.babyDTOByID(r.Context(), babyID)
	if err != nil && !isNoRows(err) {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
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
		writeError(w, http.StatusInternalServerError, "计算奶量失败")
		return
	}
	foodByUnit := make(map[string][]map[string]any)
	for _, row := range foodData {
		unit := stringValue(row["food_unit"])
		if unit == "" {
			unit = "g"
		}
		foodByUnit[unit] = append(foodByUnit[unit], row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"daily":             daily,
		"feed_hours":        feedHours,
		"feed_hours_by_day": feedHoursByDay,
		"food_by_unit":      foodByUnit,
		"growth":            growthLogs,
		"growth_days":       growthDays,
		"weights":           growthLogs,
		"target_ml":         estimate["daily_target_ml"],
		"days":              days,
		"weight_days":       growthDays,
		"mode":              mode,
	})
}

func indexByPeriod(rows []map[string]any) map[string]map[string]any {
	result := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		result[stringValue(row["period"])] = row
	}
	return result
}

func mapNumeric(row map[string]any, key string) any {
	if row == nil {
		return 0
	}
	return row[key]
}
