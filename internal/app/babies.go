package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	syncSettingsKey  = "sync_settings"
	defaultBabyColor = "#00e5a0"
)

var babyColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var syncRecordTypes = map[string]bool{
	"feed":       true,
	"excrete":    true,
	"supplement": true,
	"symptom":    true,
	"vaccine":    true,
}

type syncSettings struct {
	Enabled       bool     `json:"enabled"`
	RecordTypes   []string `json:"record_types"`
	TargetBabyIDs []int64  `json:"target_baby_ids"`
}

type babyScopedContextKey struct{}

func withBabyID(ctx context.Context, babyID int64) context.Context {
	return context.WithValue(ctx, babyScopedContextKey{}, babyID)
}

func (a *App) firstBabyID(ctx context.Context) (int64, error) {
	var id int64
	err := a.db.QueryRowContext(ctx, "SELECT id FROM babies ORDER BY id LIMIT 1").Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("no baby configured")
	}
	if err != nil {
		return 0, fmt.Errorf("query first baby: %w", err)
	}
	return id, nil
}

func (a *App) resolveActiveBabyID(ctx context.Context, requested int64) (int64, error) {
	if requested > 0 {
		exists, err := a.babyExists(ctx, requested)
		if err != nil {
			return 0, err
		}
		if exists {
			return requested, nil
		}
	}
	return a.firstBabyID(ctx)
}

func (a *App) resolveExplicitBabyID(ctx context.Context, requested int64) (int64, error) {
	if requested <= 0 {
		return a.firstBabyID(ctx)
	}
	exists, err := a.babyExists(ctx, requested)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, fmt.Errorf("baby %d does not exist", requested)
	}
	return requested, nil
}

func (a *App) babyExists(ctx context.Context, babyID int64) (bool, error) {
	if babyID <= 0 {
		return false, nil
	}
	var exists int
	err := a.db.QueryRowContext(ctx, "SELECT 1 FROM babies WHERE id = ?", babyID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check baby %d: %w", babyID, err)
	}
	return true, nil
}

func (a *App) effectiveBabyID(ctx context.Context) (int64, error) {
	if babyID, ok := ctx.Value(babyScopedContextKey{}).(int64); ok && babyID > 0 {
		return a.resolveExplicitBabyID(ctx, babyID)
	}
	if state := requestStateFrom(ctx); state != nil && state.ActiveBabyID > 0 {
		return state.ActiveBabyID, nil
	}
	return a.firstBabyID(ctx)
}

func (a *App) requestBabyID(r *http.Request) (int64, error) {
	if state := requestStateFrom(r.Context()); state != nil && state.ActiveBabyID > 0 {
		return state.ActiveBabyID, nil
	}
	return a.firstBabyID(r.Context())
}

func parseBabyID(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("baby_id 必须是正整数")
	}
	return id, nil
}

func normalizeBabyColor(value string) (string, error) {
	color := strings.TrimSpace(value)
	if color == "" {
		return defaultBabyColor, nil
	}
	if !babyColorPattern.MatchString(color) {
		return "", errors.New("主题色必须是 #RRGGBB 格式")
	}
	return strings.ToLower(color), nil
}

func (a *App) requestScopedBabyID(r *http.Request) (int64, error) {
	id, err := parseBabyID(r.URL.Query().Get("baby_id"))
	if err != nil {
		return 0, err
	}
	if id > 0 {
		return a.resolveExplicitBabyID(r.Context(), id)
	}
	return a.requestBabyID(r)
}

func (a *App) scopedContext(ctx context.Context, requestedBabyID int64) (context.Context, error) {
	id, err := a.resolveExplicitBabyID(ctx, requestedBabyID)
	if err != nil {
		return ctx, err
	}
	return withBabyID(ctx, id), nil
}

func normalizeBabyInput(input map[string]any) (map[string]any, error) {
	name := strings.TrimSpace(stringValue(input["name"]))
	if name == "" {
		name = "宝宝"
	}
	gender := strings.TrimSpace(stringValue(input["gender"]))
	if gender != "female" {
		gender = "male"
	}
	birthDate := strings.TrimSpace(stringValue(input["birth_date"]))
	if birthDate == "" {
		birthDate = today().Format("2006-01-02")
	}
	if _, err := parseDate(birthDate); err != nil {
		return nil, errors.New("出生日期格式无效")
	}
	weight := floatValue(input["weight"])
	if weight <= 0 || weight > maxGrowthWeight {
		weight = 3.0
	}
	premature := 0
	if boolValue(input["is_premature"]) {
		premature = 1
	}
	color, err := normalizeBabyColor(stringValue(input["color"]))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"name":         name,
		"gender":       gender,
		"birth_date":   birthDate,
		"weight":       weight,
		"is_premature": premature,
		"color":        color,
	}, nil
}

func (a *App) getBabies(w http.ResponseWriter, r *http.Request) {
	rows, err := a.queryMaps(r.Context(),
		"SELECT * FROM babies ORDER BY id")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿列表失败")
		return
	}
	activeBabyID, err := a.requestBabyID(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"babies":         rows,
		"active_baby_id": activeBabyID,
	})
}

func (a *App) createBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可添加婴儿")
		return
	}
	var input map[string]any
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	baby, err := normalizeBabyInput(input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := a.db.ExecContext(r.Context(),
		`INSERT INTO babies (name, gender, birth_date, weight, is_premature, color)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		baby["name"], baby["gender"], baby["birth_date"], baby["weight"], baby["is_premature"], baby["color"],
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "添加婴儿失败")
		return
	}
	id, _ := result.LastInsertId()
	a.addLog(r.Context(), user, "添加婴儿", "baby", id, stringValue(baby["name"]))
	created, err := a.queryOne(r.Context(), "SELECT * FROM babies WHERE id = ?", id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message": "已添加",
		"baby":    created,
	})
}

func (a *App) updateBabyByID(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可修改")
		return
	}
	id := pathID(r)
	existing, err := a.queryOne(r.Context(), "SELECT * FROM babies WHERE id = ?", id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	var input map[string]any
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	for key, value := range existing {
		if _, ok := input[key]; !ok {
			input[key] = value
		}
	}
	baby, err := normalizeBabyInput(input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := a.db.ExecContext(r.Context(),
		`UPDATE babies
		 SET name = ?, gender = ?, birth_date = ?, weight = ?, is_premature = ?, color = ?
		 WHERE id = ?`,
		baby["name"], baby["gender"], baby["birth_date"], baby["weight"], baby["is_premature"], baby["color"], id,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "更新婴儿信息失败")
		return
	}
	a.addLog(r.Context(), user, "修改婴儿信息", "baby", id, stringValue(baby["name"]))
	updated, err := a.queryOne(r.Context(), "SELECT * FROM babies WHERE id = ?", id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已更新", "baby": updated})
}

func (a *App) activateBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	id := pathID(r)
	baby, err := a.queryOne(r.Context(), "SELECT * FROM babies WHERE id = ?", id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	a.setSession(w, sessionState{UserID: userID(user), ActiveBabyID: id})
	if state := requestStateFrom(r.Context()); state != nil {
		state.ActiveBabyID = id
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        "已切换",
		"active_baby_id": id,
		"baby":           baby,
	})
}

func (a *App) deleteBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可删除婴儿")
		return
	}
	id := pathID(r)
	if id <= 0 {
		writeError(w, http.StatusBadRequest, "婴儿 ID 无效")
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除婴儿失败")
		return
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM babies").Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "删除婴儿失败")
		return
	}
	if count <= 1 {
		writeError(w, http.StatusBadRequest, "至少保留一个婴儿")
		return
	}
	baby, err := queryOneTx(r.Context(), tx, "SELECT * FROM babies WHERE id = ?", id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	for _, table := range []string{
		"records",
		"weight_logs",
		"vaccine_records",
		"vaccine_plan_overrides",
		"vaccine_plan_deleted",
		"vaccine_custom_plans",
		"health_followup_records",
		"health_followup_overrides",
		"countdown_events",
	} {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM "+table+" WHERE baby_id = ?", id); err != nil {
			writeError(w, http.StatusInternalServerError, "删除婴儿数据失败")
			return
		}
	}
	if err := removeBabyFromSyncTargets(r.Context(), tx, id); err != nil {
		writeError(w, http.StatusInternalServerError, "更新同步设置失败")
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM babies WHERE id = ?", id); err != nil {
		writeError(w, http.StatusInternalServerError, "删除婴儿失败")
		return
	}
	var remainingID int64
	if err := tx.QueryRowContext(r.Context(),
		"SELECT id FROM babies ORDER BY id LIMIT 1").Scan(&remainingID); err != nil {
		writeError(w, http.StatusInternalServerError, "切换婴儿失败")
		return
	}
	activeID := id
	if state := requestStateFrom(r.Context()); state != nil {
		switch {
		case state.ActiveBabyID == id:
			activeID = remainingID
		case state.ActiveBabyID > 0:
			activeID = state.ActiveBabyID
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "删除婴儿失败")
		return
	}
	if state := requestStateFrom(r.Context()); state != nil && state.ActiveBabyID == id {
		state.ActiveBabyID = remainingID
		a.setSession(w, sessionState{UserID: userID(user), ActiveBabyID: remainingID})
	}
	a.addLog(r.Context(), user, "删除婴儿", "baby", id, stringValue(baby["name"]))
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        "已删除",
		"active_baby_id": activeID,
	})
}

func (a *App) getSyncSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := a.readSyncSettings(r.Context(), a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载同步设置失败")
		return
	}
	sourceID, err := a.requestBabyID(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	writeJSON(w, http.StatusOK, filterSyncSettingsForSource(settings, sourceID))
}

func (a *App) updateSyncSettings(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可修改")
		return
	}
	var input syncSettings
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	sourceID, err := a.requestBabyID(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	normalized, err := a.normalizeSyncSettings(r.Context(), a.db, input, sourceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	body, err := json.Marshal(normalized)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存同步设置失败")
		return
	}
	if _, err := a.db.ExecContext(r.Context(),
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now','localtime')`,
		syncSettingsKey, string(body),
	); err != nil {
		writeError(w, http.StatusInternalServerError, "保存同步设置失败")
		return
	}
	a.addLog(r.Context(), user, "修改同步设置", "settings", 0, string(body))
	writeJSON(w, http.StatusOK, normalized)
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (a *App) readSyncSettings(ctx context.Context, queryer queryRower) (syncSettings, error) {
	var raw string
	err := queryer.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key = ?", syncSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(raw) == "" {
		return syncSettings{RecordTypes: []string{}, TargetBabyIDs: []int64{}}, nil
	}
	if err != nil {
		return syncSettings{}, fmt.Errorf("query sync settings: %w", err)
	}
	var settings syncSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return syncSettings{}, fmt.Errorf("decode sync settings: %w", err)
	}
	if settings.RecordTypes == nil {
		settings.RecordTypes = []string{}
	}
	if settings.TargetBabyIDs == nil {
		settings.TargetBabyIDs = []int64{}
	}
	return settings, nil
}

func filterSyncSettingsForSource(settings syncSettings, sourceID int64) syncSettings {
	targets := make([]int64, 0, len(settings.TargetBabyIDs))
	for _, targetID := range settings.TargetBabyIDs {
		if targetID != sourceID {
			targets = append(targets, targetID)
		}
	}
	return syncSettings{
		Enabled:       settings.Enabled && len(targets) > 0,
		RecordTypes:   append([]string{}, settings.RecordTypes...),
		TargetBabyIDs: targets,
	}
}

type babyChecker interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (a *App) normalizeSyncSettings(
	ctx context.Context,
	queryer babyChecker,
	input syncSettings,
	sourceID int64,
) (syncSettings, error) {
	types := make(map[string]bool, len(input.RecordTypes))
	for _, recordType := range input.RecordTypes {
		recordType = strings.TrimSpace(recordType)
		if !syncRecordTypes[recordType] {
			return syncSettings{}, fmt.Errorf("不支持的同步记录类型: %s", recordType)
		}
		types[recordType] = true
	}
	targets := make(map[int64]bool, len(input.TargetBabyIDs))
	for _, babyID := range input.TargetBabyIDs {
		if babyID <= 0 || babyID == sourceID {
			continue
		}
		var exists int
		err := queryer.QueryRowContext(ctx, "SELECT 1 FROM babies WHERE id = ?", babyID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return syncSettings{}, fmt.Errorf("目标婴儿 %d 不存在", babyID)
		}
		if err != nil {
			return syncSettings{}, fmt.Errorf("校验目标婴儿失败: %w", err)
		}
		targets[babyID] = true
	}
	if input.Enabled && (len(types) == 0 || len(targets) == 0) {
		return syncSettings{}, errors.New("开启同时记录时，请至少选择一个类型和一个目标婴儿")
	}
	recordTypes := make([]string, 0, len(types))
	for _, allowed := range []string{"feed", "excrete", "supplement", "symptom", "vaccine"} {
		if types[allowed] {
			recordTypes = append(recordTypes, allowed)
		}
	}
	targetBabyIDs := make([]int64, 0, len(targets))
	for babyID := range targets {
		targetBabyIDs = append(targetBabyIDs, babyID)
	}
	sort.Slice(targetBabyIDs, func(left, right int) bool {
		return targetBabyIDs[left] < targetBabyIDs[right]
	})
	return syncSettings{
		Enabled:       input.Enabled,
		RecordTypes:   recordTypes,
		TargetBabyIDs: targetBabyIDs,
	}, nil
}

func removeBabyFromSyncTargets(ctx context.Context, tx *sql.Tx, babyID int64) error {
	var raw string
	err := tx.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key = ?", syncSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("query sync settings: %w", err)
	}
	var settings syncSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return fmt.Errorf("decode sync settings: %w", err)
	}
	filtered := make([]int64, 0, len(settings.TargetBabyIDs))
	for _, targetID := range settings.TargetBabyIDs {
		if targetID != babyID {
			filtered = append(filtered, targetID)
		}
	}
	settings.TargetBabyIDs = filtered
	body, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("encode sync settings: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE settings SET value = ?, updated_at = datetime('now','localtime') WHERE key = ?",
		string(body), syncSettingsKey); err != nil {
		return fmt.Errorf("update sync settings: %w", err)
	}
	return nil
}

func queryOneTx(ctx context.Context, tx *sql.Tx, query string, args ...any) (map[string]any, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	values := make([]any, len(columns))
	destinations := make([]any, len(columns))
	for index := range values {
		destinations[index] = &values[index]
	}
	if err := rows.Scan(destinations...); err != nil {
		return nil, err
	}
	result := make(map[string]any, len(columns))
	for index, column := range columns {
		result[column] = values[index]
	}
	return result, rows.Err()
}
