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
	SyncEdits     bool     `json:"sync_edits"`
	SyncDeletes   bool     `json:"sync_deletes"`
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

func normalizeBabyInput(input babyInput) (babyInput, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = "宝宝"
	}
	gender := strings.TrimSpace(input.Gender)
	if gender == "" {
		gender = "male"
	}
	if gender != "male" && gender != "female" {
		return babyInput{}, errors.New("性别只能是 male 或 female")
	}
	birthDate := strings.TrimSpace(input.BirthDate)
	if birthDate == "" {
		birthDate = today().Format("2006-01-02")
	}
	if _, err := parseDate(birthDate); err != nil {
		return babyInput{}, errors.New("出生日期格式无效")
	}
	weight := 3.0
	if input.Weight != nil {
		weight = *input.Weight
	}
	if err := validateFinite(weight, "体重", minBabyWeight, maxBabyWeight); err != nil {
		return babyInput{}, errors.New(err.Error())
	}
	premature := 0
	if input.IsPremature != nil && bool(*input.IsPremature) {
		premature = 1
	}
	color, err := normalizeBabyColor(input.Color)
	if err != nil {
		return babyInput{}, err
	}
	return babyInput{
		Name:        name,
		Gender:      gender,
		BirthDate:   birthDate,
		Weight:      &weight,
		IsPremature: boolPointerFlexible(premature != 0),
		Color:       color,
	}, nil
}

func applyBabyPatch(existing babyDTO, input babyPatchInput) (babyInput, error) {
	weight := existing.Weight
	premature := existing.IsPremature
	state := babyInput{
		Name:        existing.Name,
		Gender:      existing.Gender,
		BirthDate:   existing.BirthDate,
		Weight:      &weight,
		IsPremature: boolPointerFlexible(premature),
		Color:       existing.Color,
	}
	if input.Name.Set {
		if input.Name.Value == nil {
			return babyInput{}, errors.New("name 不能为 null")
		}
		state.Name = *input.Name.Value
	}
	if input.Gender.Set {
		if input.Gender.Value == nil {
			return babyInput{}, errors.New("gender 不能为 null")
		}
		state.Gender = *input.Gender.Value
	}
	if input.BirthDate.Set {
		if input.BirthDate.Value == nil {
			return babyInput{}, errors.New("birth_date 不能为 null")
		}
		state.BirthDate = *input.BirthDate.Value
	}
	if input.Weight.Set {
		if input.Weight.Value == nil {
			return babyInput{}, errors.New("weight 不能为 null")
		}
		state.Weight = input.Weight.Value
	}
	if input.IsPremature.Set {
		if input.IsPremature.Value == nil {
			return babyInput{}, errors.New("is_premature 不能为 null")
		}
		state.IsPremature = boolPointerFlexible(bool(*input.IsPremature.Value))
	}
	if input.Color.Set {
		if input.Color.Value == nil {
			return babyInput{}, errors.New("color 不能为 null")
		}
		state.Color = *input.Color.Value
	}
	return normalizeBabyInput(state)
}

func boolPointerFlexible(value bool) *flexibleBool {
	converted := flexibleBool(value)
	return &converted
}

func (a *App) getBabies(w http.ResponseWriter, r *http.Request) {
	page, pageSize, err := paginationParams(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	total, err := a.countRows(r.Context(), "SELECT COUNT(*) FROM babies")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿列表失败")
		return
	}
	rows, err := a.queryBabyDTOs(r.Context(),
		"SELECT "+babySelectColumns+" FROM babies ORDER BY id LIMIT ? OFFSET ?",
		pageSize, pageOffset(page, pageSize))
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
		"data":           rows,
		"babies":         rows,
		"active_baby_id": activeBabyID,
		"pagination":     paginationFor(total, page, pageSize),
	})
}

func (a *App) createBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可添加婴儿")
		return
	}
	raw, err := readJSONBody(w, r, false)
	if err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	var input babyInput
	if err := decodeJSONPayload(raw, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	baby, err := normalizeBabyInput(input)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	a.runIdempotentJSON(w, r, raw, func(target http.ResponseWriter) {
		result, err := a.db.ExecContext(r.Context(),
			`INSERT INTO babies (name, gender, birth_date, weight, is_premature, color)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			baby.Name, baby.Gender, baby.BirthDate, *baby.Weight,
			boolToInt(bool(*baby.IsPremature)), baby.Color,
		)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "添加婴儿失败")
			return
		}
		id, _ := result.LastInsertId()
		a.addLog(r.Context(), user, "添加婴儿", "baby", id, baby.Name)
		created, err := a.babyDTOByID(r.Context(), id)
		if err != nil {
			writeError(target, http.StatusInternalServerError, "加载婴儿信息失败")
			return
		}
		writeJSON(target, http.StatusCreated, map[string]any{
			"message": "已添加",
			"baby":    created,
		})
	})
}

func (a *App) updateBabyByID(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可修改")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	a.updateBabyRecord(w, r, user, id)
}

func (a *App) activateBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	a.activateBabyByID(w, r, user, id)
}

func (a *App) activateBabyByID(w http.ResponseWriter, r *http.Request, user map[string]any, id int64) {
	if !isApproved(user) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	baby, err := a.babyDTOByID(r.Context(), id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	session, _ := a.sessionFromRequest(r)
	a.setSession(w, sessionState{
		UserID:         userID(user),
		ActiveBabyID:   id,
		SessionVersion: session.SessionVersion,
	})
	if state := requestStateFrom(r.Context()); state != nil {
		state.ActiveBabyID = id
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        "已切换",
		"active_baby_id": id,
		"baby":           baby,
	})
}

func (a *App) updateAuthPreferences(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	var input authPreferencesInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	if input.ActiveBabyID <= 0 {
		writeValidationError(w, "active_baby_id 必须是正整数", nil)
		return
	}
	a.activateBabyByID(w, r, user, input.ActiveBabyID)
}

func (a *App) updateBabyRecord(w http.ResponseWriter, r *http.Request, user map[string]any, id int64) {
	existing, err := a.babyDTOByID(r.Context(), id)
	if isNoRows(err) {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	var input babyPatchInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	baby, err := applyBabyPatch(existing, input)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	result, err := a.db.ExecContext(r.Context(),
		`UPDATE babies
		 SET name = ?, gender = ?, birth_date = ?, weight = ?, is_premature = ?, color = ?
		 WHERE id = ?`,
		baby.Name, baby.Gender, baby.BirthDate, *baby.Weight,
		boolToInt(bool(*baby.IsPremature)), baby.Color, id,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新婴儿信息失败")
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	a.addLog(r.Context(), user, "修改婴儿信息", "baby", id, baby.Name)
	updated, err := a.babyDTOByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已更新", "baby": updated})
}

func (a *App) deleteBaby(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "仅管理员可删除婴儿")
		return
	}
	id, ok := requirePathID(w, r)
	if !ok {
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除婴儿失败")
		return
	}
	defer tx.Rollback()
	baby, err := queryOneTx(r.Context(), tx, "SELECT name FROM babies WHERE id = ?", id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "未找到婴儿信息")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	var count int
	if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM babies").Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "删除婴儿失败")
		return
	}
	if count <= 1 {
		writeError(w, http.StatusConflict, "至少保留一个婴儿")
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
		session, _ := a.sessionFromRequest(r)
		a.setSession(w, sessionState{
			UserID:         userID(user),
			ActiveBabyID:   remainingID,
			SessionVersion: session.SessionVersion,
		})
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
	if r.Method == http.MethodPatch {
		var patch syncSettingsPatchInput
		if err := decodeJSON(w, r, &patch); err != nil {
			writeRequestDecodeError(w, err)
			return
		}
		if !patch.Enabled.Set && !patch.SyncEdits.Set && !patch.SyncDeletes.Set &&
			!patch.RecordTypes.Set && !patch.TargetBabyIDs.Set {
			writeValidationError(w, "至少提交一个同步设置项", nil)
			return
		}
		existing, err := a.readSyncSettings(r.Context(), a.db)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "加载同步设置失败")
			return
		}
		input = existing
		if patch.Enabled.Set {
			if patch.Enabled.Value == nil {
				writeValidationError(w, "enabled 不能为 null", nil)
				return
			}
			input.Enabled = *patch.Enabled.Value
		}
		if patch.SyncEdits.Set {
			if patch.SyncEdits.Value == nil {
				writeValidationError(w, "sync_edits 不能为 null", nil)
				return
			}
			input.SyncEdits = *patch.SyncEdits.Value
		}
		if patch.SyncDeletes.Set {
			if patch.SyncDeletes.Value == nil {
				writeValidationError(w, "sync_deletes 不能为 null", nil)
				return
			}
			input.SyncDeletes = *patch.SyncDeletes.Value
		}
		if patch.RecordTypes.Set {
			if patch.RecordTypes.Value == nil {
				writeValidationError(w, "record_types 不能为 null", nil)
				return
			}
			input.RecordTypes = append([]string{}, (*patch.RecordTypes.Value)...)
		}
		if patch.TargetBabyIDs.Set {
			if patch.TargetBabyIDs.Value == nil {
				writeValidationError(w, "target_baby_ids 不能为 null", nil)
				return
			}
			input.TargetBabyIDs = append([]int64{}, (*patch.TargetBabyIDs.Value)...)
		}
	} else if err := decodeJSON(w, r, &input); err != nil {
		writeRequestDecodeError(w, err)
		return
	}
	sourceID, err := a.requestBabyID(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
		return
	}
	normalized, err := a.normalizeSyncSettings(r.Context(), a.db, input, sourceID)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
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
		SyncEdits:     settings.SyncEdits,
		SyncDeletes:   settings.SyncDeletes,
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
		SyncEdits:     input.SyncEdits,
		SyncDeletes:   input.SyncDeletes,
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
