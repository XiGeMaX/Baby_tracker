package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (a *App) registerMCPFullTools(server *mcp.Server) {
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_get_vaccine_schedule",
		"读取疫苗计划",
		"读取当前宝宝的完整疫苗计划、接种状态和历史接种记录汇总。需要完全权限。",
	), a.mcpGetVaccineSchedule)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_get_health_schedule",
		"读取健康随访计划",
		"读取当前宝宝的完整健康随访计划、完成状态和计划日期。需要完全权限。",
	), a.mcpGetHealthSchedule)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_countdowns",
		"列出倒数日",
		"列出全部倒数日事件、目标日期和剩余天数。需要完全权限。",
	), a.mcpListCountdowns)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_get_settings",
		"读取业务设置",
		"读取奶量目标、喂养次数等业务设置。密钥与控制面配置不会返回。需要完全权限。",
	), a.mcpGetSettings)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_get_stats",
		"读取全量统计",
		"读取全部历史的记录数、喂养数、总奶量、记录天数和待审批用户数。需要完全权限。",
	), a.mcpGetStats)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_users",
		"列出用户",
		"列出用户 ID、用户名、昵称、角色、审批状态和创建时间。不会返回密码哈希。需要完全权限。",
	), a.mcpListUsers)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_audit_logs",
		"读取审计日志",
		"按时间倒序读取管理、记录和 MCP 操作日志。需要完全权限。",
	), a.mcpListAuditLogs)

	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_update_baby",
		"修改宝宝资料",
		"修改宝宝姓名、性别、出生日期、体重、早产标记或主题色。需要完全权限。",
		true,
	), a.mcpUpdateBaby)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_records",
		"管理日常记录",
		"修改或删除已有喂养、排泄、症状和补充记录。需要完全权限。",
	), a.mcpManageRecords)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_quick_buttons",
		"管理快捷按钮",
		"创建、修改、排序或删除快捷记录按钮。需要完全权限。",
	), a.mcpManageQuickButtons)
	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_update_settings",
		"修改业务设置",
		"批量修改奶量目标、喂养次数等业务设置。密钥、MCP 开关和权限档位不能通过 MCP 修改。",
		true,
	), a.mcpUpdateSettings)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_growth_logs",
		"管理成长记录",
		"修改或删除已有体重和身高记录。需要完全权限。",
	), a.mcpManageGrowthLogs)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_vaccines",
		"管理疫苗记录与计划",
		"删除接种记录、调整计划日期、删除计划或新增自定义疫苗计划。需要完全权限。",
	), a.mcpManageVaccines)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_health_followups",
		"管理健康随访",
		"删除健康随访记录或调整计划日期。需要完全权限。",
	), a.mcpManageHealth)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_countdowns",
		"管理倒数日",
		"新增、修改或删除倒数日事件。需要完全权限。",
	), a.mcpManageCountdowns)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_manage_users",
		"管理用户",
		"批准、拒绝、删除、改名或重置用户密码。需要完全权限。",
	), a.mcpManageUsers)
	mcp.AddTool(server, mcpDestructiveTool(
		"baby_tracker_clear_records",
		"清空日常记录",
		"永久删除全部喂养、排泄、症状和补充记录。必须提供确认短语 CLEAR_ALL_RECORDS。需要完全权限。",
	), a.mcpClearRecords)
}

type mcpGrowthLogsInput struct {
	BabyID    int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	StartDate string `json:"start_date,omitempty" jsonschema:"起始日期，格式 YYYY-MM-DD；基础与进阶档默认最近 30 天"`
	EndDate   string `json:"end_date,omitempty" jsonschema:"结束日期，格式 YYYY-MM-DD；基础与进阶档默认今天"`
	Limit     int    `json:"limit,omitempty" jsonschema:"每页条数，默认 50，最大 200"`
	Offset    int    `json:"offset,omitempty" jsonschema:"分页偏移量，默认 0"`
}

type mcpGrowthLogsOutput struct {
	StartDate string           `json:"start_date" jsonschema:"查询起始日期"`
	EndDate   string           `json:"end_date" jsonschema:"查询结束日期"`
	Logs      []map[string]any `json:"logs" jsonschema:"成长记录列表"`
	Total     int64            `json:"total" jsonschema:"范围内的总记录数"`
	Limit     int              `json:"limit" jsonschema:"当前分页大小"`
	Offset    int              `json:"offset" jsonschema:"当前分页偏移量"`
	HasMore   bool             `json:"has_more" jsonschema:"是否还有下一页"`
}

func (a *App) mcpListGrowthLogs(ctx context.Context, _ *mcp.CallToolRequest, input mcpGrowthLogsInput) (*mcp.CallToolResult, mcpGrowthLogsOutput, error) {
	permission, err := a.requireMCPPermission(ctx, mcpPermissionBasic)
	if err != nil {
		return nil, mcpGrowthLogsOutput{}, err
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpGrowthLogsOutput{}, err
	}
	startDate := strings.TrimSpace(input.StartDate)
	endDate := strings.TrimSpace(input.EndDate)
	if startDate == "" {
		if permission == mcpPermissionFull {
			startDate = "0001-01-01"
		} else {
			startDate = mcpRecentStartDate()
		}
	}
	if endDate == "" {
		endDate = today().Format("2006-01-02")
	}
	startDate, err = normalizeMCPDate(startDate)
	if err != nil {
		return nil, mcpGrowthLogsOutput{}, err
	}
	endDate, err = normalizeMCPDate(endDate)
	if err != nil {
		return nil, mcpGrowthLogsOutput{}, err
	}
	if startDate > endDate {
		return nil, mcpGrowthLogsOutput{}, fmt.Errorf("start_date 不能晚于 end_date")
	}
	if permission != mcpPermissionFull {
		recentStart := mcpRecentStartDate()
		recentEnd := today().Format("2006-01-02")
		if startDate < recentStart || endDate > recentEnd {
			return nil, mcpGrowthLogsOutput{}, fmt.Errorf(
				"当前 MCP 权限为%s，只能访问 %s 至 %s 的成长数据",
				permission.label(),
				recentStart,
				recentEnd,
			)
		}
	}
	limit := input.Limit
	if limit <= 0 {
		limit = mcpDefaultListLimit
	}
	if limit > mcpMaxListLimit {
		limit = mcpMaxListLimit
	}
	offset := input.Offset
	if offset < 0 {
		offset = 0
	}
	countRow, err := a.queryOne(ctx,
		"SELECT COUNT(*) AS total FROM weight_logs WHERE baby_id = ? AND recorded_date >= ? AND recorded_date <= ?",
		babyID, startDate, endDate)
	if err != nil {
		return nil, mcpGrowthLogsOutput{}, fmt.Errorf("统计成长记录失败: %w", err)
	}
	logs, err := a.queryMaps(ctx,
		`SELECT * FROM weight_logs
		 WHERE baby_id = ? AND recorded_date >= ? AND recorded_date <= ?
		 ORDER BY recorded_date DESC, id DESC LIMIT ? OFFSET ?`,
		babyID, startDate, endDate, limit, offset)
	if err != nil {
		return nil, mcpGrowthLogsOutput{}, fmt.Errorf("加载成长记录失败: %w", err)
	}
	total := intValue(countRow["total"])
	return nil, mcpGrowthLogsOutput{
		StartDate: startDate,
		EndDate:   endDate,
		Logs:      logs,
		Total:     total,
		Limit:     limit,
		Offset:    offset,
		HasMore:   int64(offset+len(logs)) < total,
	}, nil
}

type mcpVaccineScheduleOutput struct {
	Schedule []map[string]any `json:"schedule" jsonschema:"完整疫苗计划与接种状态"`
	Overview map[string]any   `json:"overview,omitempty" jsonschema:"疫苗完成和临期汇总"`
	Message  string           `json:"message,omitempty" jsonschema:"需要先处理的问题"`
}

func (a *App) mcpGetVaccineSchedule(ctx context.Context, _ *mcp.CallToolRequest, input mcpBabyInput) (*mcp.CallToolResult, mcpVaccineScheduleOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpVaccineScheduleOutput{}, err
	}
	ctx, err := a.scopedContext(ctx, input.BabyID)
	if err != nil {
		return nil, mcpVaccineScheduleOutput{}, err
	}
	schedule, overview, message, err := a.vaccineScheduleData(ctx)
	if err != nil {
		return nil, mcpVaccineScheduleOutput{}, fmt.Errorf("加载疫苗计划失败: %w", err)
	}
	return nil, mcpVaccineScheduleOutput{Schedule: schedule, Overview: overview, Message: message}, nil
}

type mcpHealthScheduleOutput struct {
	Schedule []map[string]any `json:"schedule" jsonschema:"完整健康随访计划与完成状态"`
	Overview map[string]any   `json:"overview,omitempty" jsonschema:"健康随访汇总"`
	Message  string           `json:"message,omitempty" jsonschema:"需要先处理的问题"`
}

func (a *App) mcpGetHealthSchedule(ctx context.Context, _ *mcp.CallToolRequest, input mcpBabyInput) (*mcp.CallToolResult, mcpHealthScheduleOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpHealthScheduleOutput{}, err
	}
	ctx, err := a.scopedContext(ctx, input.BabyID)
	if err != nil {
		return nil, mcpHealthScheduleOutput{}, err
	}
	schedule, overview, message, err := a.healthScheduleData(ctx)
	if err != nil {
		return nil, mcpHealthScheduleOutput{}, fmt.Errorf("加载健康随访计划失败: %w", err)
	}
	return nil, mcpHealthScheduleOutput{Schedule: schedule, Overview: overview, Message: message}, nil
}

type mcpCountdownsOutput struct {
	Countdowns []map[string]any `json:"countdowns" jsonschema:"全部倒数日事件"`
}

func (a *App) mcpListCountdowns(ctx context.Context, _ *mcp.CallToolRequest, input mcpBabyInput) (*mcp.CallToolResult, mcpCountdownsOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpCountdownsOutput{}, err
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpCountdownsOutput{}, err
	}
	rows, err := a.queryMaps(ctx,
		"SELECT * FROM countdown_events WHERE baby_id = ? ORDER BY target_date, id", babyID)
	if err != nil {
		return nil, mcpCountdownsOutput{}, fmt.Errorf("加载倒数日失败: %w", err)
	}
	todayDate := today()
	for _, row := range rows {
		target, err := parseDate(stringValue(row["target_date"]))
		if err != nil {
			row["days_left"] = nil
			continue
		}
		row["days_left"] = int(civilDaysBetween(todayDate, target))
	}
	return nil, mcpCountdownsOutput{Countdowns: rows}, nil
}

type mcpSettingsOutput struct {
	Settings map[string]string `json:"settings" jsonschema:"可公开读取的业务设置"`
}

func (a *App) mcpGetSettings(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyInput) (*mcp.CallToolResult, mcpSettingsOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpSettingsOutput{}, err
	}
	settings, err := a.settingsMap(ctx)
	if err != nil {
		return nil, mcpSettingsOutput{}, fmt.Errorf("加载设置失败: %w", err)
	}
	for key := range settings {
		if !isAllowedMCPSettingKey(key) {
			delete(settings, key)
		}
	}
	return nil, mcpSettingsOutput{Settings: settings}, nil
}

func isMCPControlPlaneSetting(key string) bool {
	switch strings.TrimSpace(key) {
	case mcpEnabledSetting, mcpPermissionSetting:
		return true
	default:
		return false
	}
}

func isAllowedMCPSettingKey(key string) bool {
	key = strings.TrimSpace(key)
	return adminSettingKeys[key] &&
		!isSensitiveSettingKey(key) &&
		!isMCPControlPlaneSetting(key)
}

type mcpStatsOutput struct {
	Stats map[string]any `json:"stats" jsonschema:"全量业务统计"`
}

func (a *App) mcpGetStats(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyInput) (*mcp.CallToolResult, mcpStatsOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpStatsOutput{}, err
	}
	row, err := a.queryOne(ctx, `
		SELECT COUNT(*) AS total_records,
		       COALESCE(SUM(CASE WHEN type = 'feed' THEN 1 ELSE 0 END), 0) AS total_feeds,
		       COALESCE(SUM(CASE WHEN type = 'feed' THEN amount ELSE 0 END), 0) AS total_ml,
		       COUNT(DISTINCT date(timestamp)) AS tracked_days
		FROM records`)
	if err != nil {
		return nil, mcpStatsOutput{}, fmt.Errorf("加载统计失败: %w", err)
	}
	pending, err := a.queryOne(ctx, "SELECT COUNT(*) AS c FROM users WHERE status = 'pending'")
	if err != nil {
		return nil, mcpStatsOutput{}, fmt.Errorf("加载待审批用户数失败: %w", err)
	}
	return nil, mcpStatsOutput{Stats: map[string]any{
		"total_records": row["total_records"],
		"total_feeds":   row["total_feeds"],
		"total_ml":      round(floatValue(row["total_ml"])),
		"tracked_days":  row["tracked_days"],
		"pending_users": pending["c"],
	}}, nil
}

type mcpUsersOutput struct {
	Users []map[string]any `json:"users" jsonschema:"用户列表，不包含密码哈希"`
}

func (a *App) mcpListUsers(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyInput) (*mcp.CallToolResult, mcpUsersOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpUsersOutput{}, err
	}
	users, err := a.queryMaps(ctx,
		"SELECT id, username, nickname, role, status, is_primary_admin, elder_mode, elder_ui_scale, elder_text_scale, created_at FROM users ORDER BY created_at DESC, id DESC")
	if err != nil {
		return nil, mcpUsersOutput{}, fmt.Errorf("加载用户失败: %w", err)
	}
	return nil, mcpUsersOutput{Users: users}, nil
}

type mcpAuditLogsInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"返回条数，默认 100，最大 500"`
}

type mcpAuditLogsOutput struct {
	Logs []map[string]any `json:"logs" jsonschema:"审计日志列表"`
}

func (a *App) mcpListAuditLogs(ctx context.Context, _ *mcp.CallToolRequest, input mcpAuditLogsInput) (*mcp.CallToolResult, mcpAuditLogsOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpAuditLogsOutput{}, err
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	logs, err := a.queryMaps(ctx,
		"SELECT * FROM audit_logs ORDER BY created_at DESC, id DESC LIMIT ?", limit)
	if err != nil {
		return nil, mcpAuditLogsOutput{}, fmt.Errorf("加载操作日志失败: %w", err)
	}
	return nil, mcpAuditLogsOutput{Logs: logs}, nil
}

type mcpGrowthLogInput struct {
	BabyID       int64    `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Weight       *float64 `json:"weight,omitempty" jsonschema:"体重，单位 kg"`
	Height       *float64 `json:"height,omitempty" jsonschema:"身高，单位 cm"`
	RecordedDate string   `json:"recorded_date" jsonschema:"记录日期，格式 YYYY-MM-DD"`
	Note         string   `json:"note,omitempty" jsonschema:"备注"`
}

type mcpGrowthLogOutput struct {
	Message string         `json:"message" jsonschema:"操作结果"`
	Log     map[string]any `json:"log,omitempty" jsonschema:"新增后的成长记录"`
}

func (a *App) mcpAddGrowthLog(ctx context.Context, _ *mcp.CallToolRequest, input mcpGrowthLogInput) (*mcp.CallToolResult, mcpGrowthLogOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionAdvanced); err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	values, err := normalizeGrowthInput(growthCreateInput{
		Weight:       input.Weight,
		Height:       input.Height,
		RecordedDate: input.RecordedDate,
		Note:         input.Note,
	})
	if err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	if _, err := a.validateMCPDateAccess(ctx, values.RecordedDate); err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("记录成长数据失败: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		"INSERT INTO weight_logs (baby_id, weight, height, recorded_date, note) VALUES (?, ?, ?, ?, ?)",
		babyID,
		nullableFloatPointer(values.Weight), nullableFloatPointer(values.Height),
		values.RecordedDate, values.Note)
	if err == nil {
		err = updateBabyWeightFromLatest(ctx, tx, babyID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("记录成长数据失败: %w", err)
	}
	id, _ := result.LastInsertId()
	log, err := a.queryOne(ctx,
		"SELECT * FROM weight_logs WHERE id = ? AND baby_id = ?", id, babyID)
	if err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("成长记录已创建但加载详情失败: %w", err)
	}
	a.addLog(ctx, mcpServiceActor(), "MCP记录成长数据", "growth_log", id,
		growthLogLabel(
			pointerFloat(values.Weight),
			values.Weight != nil,
			pointerFloat(values.Height),
			values.Height != nil,
			values.RecordedDate,
		))
	return nil, mcpGrowthLogOutput{Message: "成长记录已创建", Log: log}, nil
}

func pointerFloat(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

type mcpVaccineRecordInput struct {
	BabyID         int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	VaccineName    string `json:"vaccine_name" jsonschema:"疫苗名称"`
	DoseIndex      int    `json:"dose_index" jsonschema:"第几剂，必须大于 0"`
	VaccinatedDate string `json:"vaccinated_date" jsonschema:"接种日期，格式 YYYY-MM-DD"`
	Note           string `json:"note,omitempty" jsonschema:"备注"`
}

func (a *App) mcpRecordVaccine(ctx context.Context, _ *mcp.CallToolRequest, input mcpVaccineRecordInput) (*mcp.CallToolResult, mcpRecordOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionAdvanced); err != nil {
		return nil, mcpRecordOutput{}, err
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpRecordOutput{}, err
	}
	normalized, err := normalizeVaccineRecordInput(vaccineRecordInput{
		VaccineName:    input.VaccineName,
		DoseIndex:      int64(input.DoseIndex),
		VaccinatedDate: input.VaccinatedDate,
		Note:           input.Note,
	})
	if err != nil {
		return nil, mcpRecordOutput{}, err
	}
	if _, err := a.validateMCPDateAccess(ctx, normalized.VaccinatedDate); err != nil {
		return nil, mcpRecordOutput{}, err
	}
	recordID, syncedBabyIDs, syncedRecordIDs, err := a.createVaccineRecordSynced(
		ctx, babyID, normalized.VaccineName, int(normalized.DoseIndex),
		normalized.VaccinatedDate, normalized.Note,
	)
	if err != nil {
		return nil, mcpRecordOutput{}, fmt.Errorf("记录疫苗失败: %w", err)
	}
	detail := fmt.Sprintf("%s第%d剂 @ %s",
		normalized.VaccineName, normalized.DoseIndex, normalized.VaccinatedDate)
	a.addLog(ctx, mcpServiceActor(), "MCP记录疫苗", "vaccine", 0, detail)
	record := map[string]any{
		"id":              recordID,
		"baby_id":         babyID,
		"vaccine_name":    normalized.VaccineName,
		"dose_index":      normalized.DoseIndex,
		"vaccinated_date": normalized.VaccinatedDate,
		"note":            normalized.Note,
	}
	return nil, mcpRecordOutput{
		Message:         "疫苗记录已保存",
		Record:          record,
		SyncedBabyIDs:   syncedBabyIDs,
		SyncedRecordIDs: syncedRecordIDs,
	}, nil
}

type mcpHealthRecordInput struct {
	BabyID        int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Label         string `json:"label" jsonschema:"健康随访名称"`
	CompletedDate string `json:"completed_date,omitempty" jsonschema:"完成日期，格式 YYYY-MM-DD；省略时使用今天"`
	Note          string `json:"note,omitempty" jsonschema:"备注"`
}

func (a *App) mcpRecordHealthFollowup(ctx context.Context, _ *mcp.CallToolRequest, input mcpHealthRecordInput) (*mcp.CallToolResult, mcpRecordOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionAdvanced); err != nil {
		return nil, mcpRecordOutput{}, err
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpRecordOutput{}, err
	}
	normalized, err := normalizeHealthRecordInput(healthRecordInput{
		Label:         input.Label,
		CompletedDate: input.CompletedDate,
		Note:          input.Note,
	})
	if err != nil {
		return nil, mcpRecordOutput{}, err
	}
	if _, err := a.validateMCPDateAccess(ctx, normalized.CompletedDate); err != nil {
		return nil, mcpRecordOutput{}, err
	}
	if _, err := a.db.ExecContext(ctx,
		"INSERT OR REPLACE INTO health_followup_records (baby_id, label, completed_date, note) VALUES (?, ?, ?, ?)",
		babyID, normalized.Label, normalized.CompletedDate, normalized.Note); err != nil {
		return nil, mcpRecordOutput{}, fmt.Errorf("记录健康随访失败: %w", err)
	}
	a.addLog(ctx, mcpServiceActor(), "MCP记录健康随访", "health", 0,
		normalized.Label+" @ "+normalized.CompletedDate)
	return nil, mcpRecordOutput{Message: "健康随访已记录", Record: map[string]any{
		"baby_id":        babyID,
		"label":          normalized.Label,
		"completed_date": normalized.CompletedDate,
		"note":           normalized.Note,
	}}, nil
}

type mcpUpdateBabyInput struct {
	BabyID      *int64   `json:"baby_id,omitempty" jsonschema:"要修改的宝宝 ID；省略时使用第一个宝宝"`
	Name        *string  `json:"name,omitempty" jsonschema:"宝宝姓名"`
	Gender      *string  `json:"gender,omitempty" jsonschema:"性别：male 或 female"`
	BirthDate   *string  `json:"birth_date,omitempty" jsonschema:"出生日期，格式 YYYY-MM-DD"`
	Weight      *float64 `json:"weight,omitempty" jsonschema:"当前体重，单位 kg"`
	IsPremature *bool    `json:"is_premature,omitempty" jsonschema:"是否早产儿"`
	Color       *string  `json:"color,omitempty" jsonschema:"主题色，格式 #RRGGBB"`
}

type mcpBabyUpdateOutput struct {
	Message string         `json:"message" jsonschema:"操作结果"`
	Baby    map[string]any `json:"baby" jsonschema:"修改后的宝宝资料"`
}

func (a *App) mcpUpdateBaby(ctx context.Context, _ *mcp.CallToolRequest, input mcpUpdateBabyInput) (*mcp.CallToolResult, mcpBabyUpdateOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpBabyUpdateOutput{}, err
	}
	requestedBabyID := int64(0)
	if input.BabyID != nil {
		requestedBabyID = *input.BabyID
	}
	babyID, err := a.resolveExplicitBabyID(ctx, requestedBabyID)
	if err != nil {
		return nil, mcpBabyUpdateOutput{}, err
	}
	baby, err := a.queryOne(ctx, "SELECT * FROM babies WHERE id = ?", babyID)
	if isNoRows(err) {
		return nil, mcpBabyUpdateOutput{}, fmt.Errorf("尚未配置宝宝资料")
	}
	if err != nil {
		return nil, mcpBabyUpdateOutput{}, fmt.Errorf("加载宝宝资料失败: %w", err)
	}
	updates := make([]string, 0, 6)
	args := make([]any, 0, 7)
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, mcpBabyUpdateOutput{}, fmt.Errorf("name 不能为空")
		}
		updates = append(updates, "name = ?")
		args = append(args, name)
	}
	if input.Gender != nil {
		gender := strings.ToLower(strings.TrimSpace(*input.Gender))
		if gender != "male" && gender != "female" {
			return nil, mcpBabyUpdateOutput{}, fmt.Errorf("gender 必须是 male 或 female")
		}
		updates = append(updates, "gender = ?")
		args = append(args, gender)
	}
	if input.BirthDate != nil {
		birthDate := strings.TrimSpace(*input.BirthDate)
		if _, err := parseDate(birthDate); err != nil {
			return nil, mcpBabyUpdateOutput{}, fmt.Errorf("birth_date 格式无效")
		}
		updates = append(updates, "birth_date = ?")
		args = append(args, birthDate)
	}
	if input.Weight != nil {
		if err := validateFinite(*input.Weight, "weight", minBabyWeight, maxBabyWeight); err != nil {
			return nil, mcpBabyUpdateOutput{}, err
		}
		updates = append(updates, "weight = ?")
		args = append(args, *input.Weight)
	}
	if input.IsPremature != nil {
		updates = append(updates, "is_premature = ?")
		args = append(args, boolInt(*input.IsPremature))
	}
	if input.Color != nil {
		color, colorErr := normalizeBabyColor(*input.Color)
		if colorErr != nil {
			return nil, mcpBabyUpdateOutput{}, colorErr
		}
		updates = append(updates, "color = ?")
		args = append(args, color)
	}
	if len(updates) == 0 {
		return nil, mcpBabyUpdateOutput{Message: "没有可更新的字段", Baby: baby}, nil
	}
	args = append(args, intValue(baby["id"]))
	if _, err := a.db.ExecContext(ctx,
		"UPDATE babies SET "+strings.Join(updates, ", ")+" WHERE id = ?", args...); err != nil {
		return nil, mcpBabyUpdateOutput{}, fmt.Errorf("更新宝宝资料失败: %w", err)
	}
	updated, err := a.queryOne(ctx, "SELECT * FROM babies WHERE id = ?", intValue(baby["id"]))
	if err != nil {
		return nil, mcpBabyUpdateOutput{}, fmt.Errorf("加载更新后的宝宝资料失败: %w", err)
	}
	a.addLog(ctx, mcpServiceActor(), "MCP修改宝宝信息", "baby", intValue(baby["id"]), "")
	return nil, mcpBabyUpdateOutput{Message: "宝宝资料已更新", Baby: updated}, nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

type mcpManageRecordsInput struct {
	BabyID      int64    `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Action      string   `json:"action" jsonschema:"操作：update 或 delete"`
	RecordID    int64    `json:"record_id" jsonschema:"记录 ID"`
	Type        *string  `json:"type,omitempty" jsonschema:"记录类型"`
	SubType     *string  `json:"sub_type,omitempty" jsonschema:"记录子类型"`
	Amount      *float64 `json:"amount,omitempty" jsonschema:"数量"`
	Duration    *int     `json:"duration,omitempty" jsonschema:"持续时间，单位分钟"`
	Color       *string  `json:"color,omitempty" jsonschema:"颜色描述"`
	Consistency *string  `json:"consistency,omitempty" jsonschema:"性状描述"`
	Temperature *float64 `json:"temperature,omitempty" jsonschema:"体温，单位摄氏度"`
	Note        *string  `json:"note,omitempty" jsonschema:"备注"`
	Timestamp   *string  `json:"timestamp,omitempty" jsonschema:"记录时间，格式 YYYY-MM-DD HH:MM:SS 或 RFC3339"`
	FoodUnit    *string  `json:"food_unit,omitempty" jsonschema:"辅食单位"`
}

type mcpMutationOutput struct {
	Message string         `json:"message" jsonschema:"操作结果"`
	Record  map[string]any `json:"record,omitempty" jsonschema:"更新后的记录"`
}

func (a *App) mcpManageRecords(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageRecordsInput) (*mcp.CallToolResult, mcpMutationOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpMutationOutput{}, err
	}
	if input.RecordID <= 0 {
		return nil, mcpMutationOutput{}, fmt.Errorf("record_id 必须是正整数")
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpMutationOutput{}, err
	}
	existing, err := a.queryOne(ctx,
		"SELECT * FROM records WHERE id = ? AND baby_id = ?", input.RecordID, babyID)
	if isNoRows(err) {
		return nil, mcpMutationOutput{}, fmt.Errorf("记录不存在")
	}
	if err != nil {
		return nil, mcpMutationOutput{}, fmt.Errorf("加载记录失败: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(input.Action)) {
	case "delete":
		if _, err := a.deleteRecordSynced(
			ctx, input.RecordID, babyID, stringValue(existing["type"]),
		); err != nil {
			if isNoRows(err) {
				return nil, mcpMutationOutput{}, fmt.Errorf("记录不存在")
			}
			return nil, mcpMutationOutput{}, fmt.Errorf("删除记录失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除记录", "record", input.RecordID,
			fmt.Sprintf("%s/%s", stringValue(existing["type"]), stringValue(existing["sub_type"])))
		return nil, mcpMutationOutput{Message: "记录已删除"}, nil
	case "update":
		values := recordCreateValues{
			Type:        stringValue(existing["type"]),
			SubType:     stringValue(existing["sub_type"]),
			Amount:      existing["amount"],
			Duration:    existing["duration"],
			Color:       stringValue(existing["color"]),
			Consistency: stringValue(existing["consistency"]),
			Temperature: existing["temperature"],
			Note:        stringValue(existing["note"]),
			Timestamp:   stringValue(existing["timestamp"]),
			FoodUnit:    stringValue(existing["food_unit"]),
		}
		updatedFields := 0
		if input.Type != nil {
			values.Type = strings.TrimSpace(*input.Type)
			updatedFields++
		}
		if input.SubType != nil {
			values.SubType = strings.TrimSpace(*input.SubType)
			updatedFields++
		}
		if input.Amount != nil {
			values.Amount = *input.Amount
			updatedFields++
		}
		if input.Duration != nil {
			values.Duration = *input.Duration
			updatedFields++
		}
		if input.Color != nil {
			values.Color = strings.TrimSpace(*input.Color)
			updatedFields++
		}
		if input.Consistency != nil {
			values.Consistency = strings.TrimSpace(*input.Consistency)
			updatedFields++
		}
		if input.Temperature != nil {
			values.Temperature = *input.Temperature
			updatedFields++
		}
		if input.Note != nil {
			values.Note = strings.TrimSpace(*input.Note)
			updatedFields++
		}
		if input.Timestamp != nil {
			if strings.TrimSpace(*input.Timestamp) == "" {
				return nil, mcpMutationOutput{}, fmt.Errorf("timestamp 不能为空")
			}
			timestamp, err := normalizeMCPTimestamp(*input.Timestamp)
			if err != nil {
				return nil, mcpMutationOutput{}, err
			}
			if _, err := a.validateMCPTimestampAccess(ctx, timestamp); err != nil {
				return nil, mcpMutationOutput{}, err
			}
			values.Timestamp = timestamp
			updatedFields++
		}
		if input.FoodUnit != nil {
			values.FoodUnit = strings.TrimSpace(*input.FoodUnit)
			updatedFields++
		}
		if updatedFields == 0 {
			return nil, mcpMutationOutput{Message: "没有可更新的字段", Record: existing}, nil
		}
		if err := validateRecordState(
			values.Type,
			values.SubType,
			asFloatPointer(values.Amount),
			asIntPointer(values.Duration),
			asFloatPointer(values.Temperature),
		); err != nil {
			return nil, mcpMutationOutput{}, err
		}
		if _, err := a.updateRecordSynced(
			ctx, input.RecordID, babyID, stringValue(existing["type"]), values,
		); err != nil {
			if isNoRows(err) {
				return nil, mcpMutationOutput{}, fmt.Errorf("记录不存在")
			}
			return nil, mcpMutationOutput{}, fmt.Errorf("更新记录失败: %w", err)
		}
		updated, err := a.queryOne(ctx,
			"SELECT * FROM records WHERE id = ? AND baby_id = ?", input.RecordID, babyID)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("加载更新后的记录失败: %w", err)
		}
		detail, _ := json.Marshal(input)
		a.addLog(ctx, mcpServiceActor(), "MCP编辑记录", "record", input.RecordID, string(detail))
		return nil, mcpMutationOutput{Message: "记录已更新", Record: updated}, nil
	default:
		return nil, mcpMutationOutput{}, fmt.Errorf("action 必须是 update 或 delete")
	}
}

type mcpManageQuickButtonsInput struct {
	Action    string   `json:"action" jsonschema:"操作：create、update、reorder 或 delete"`
	ButtonID  int64    `json:"button_id,omitempty" jsonschema:"按钮 ID；update/delete 需要"`
	Type      *string  `json:"type,omitempty" jsonschema:"记录类型"`
	SubType   *string  `json:"sub_type,omitempty" jsonschema:"记录子类型"`
	Label     *string  `json:"label,omitempty" jsonschema:"显示标签"`
	Amount    *float64 `json:"amount,omitempty" jsonschema:"预设数量"`
	SortOrder *int     `json:"sort_order,omitempty" jsonschema:"排序值"`
	IsActive  *bool    `json:"is_active,omitempty" jsonschema:"是否启用"`
	FoodUnit  *string  `json:"food_unit,omitempty" jsonschema:"辅食单位"`
	ButtonIDs []int64  `json:"button_ids,omitempty" jsonschema:"reorder 时的完整按钮 ID 顺序"`
}

type mcpQuickButtonOutput struct {
	Message string         `json:"message" jsonschema:"操作结果"`
	Button  map[string]any `json:"button,omitempty" jsonschema:"创建或修改后的按钮"`
}

func (a *App) mcpManageQuickButtons(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageQuickButtonsInput) (*mcp.CallToolResult, mcpQuickButtonOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpQuickButtonOutput{}, err
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	switch action {
	case "create":
		recordType := pointerString(input.Type)
		subType := pointerString(input.SubType)
		label := pointerString(input.Label)
		sortOrder := int64(0)
		var sortOrderPointer *int64
		if input.SortOrder != nil {
			sortOrder = int64(*input.SortOrder)
			sortOrderPointer = &sortOrder
		}
		if err := validateQuickButtonState(recordType, subType, label, input.Amount, sortOrderPointer); err != nil {
			return nil, mcpQuickButtonOutput{}, err
		}
		amount := pointerFloat(input.Amount)
		foodUnit := pointerString(input.FoodUnit)
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("创建按钮失败: %w", err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx,
			"UPDATE quick_buttons SET sort_order = sort_order + 1 WHERE sort_order >= ?", sortOrder); err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("创建按钮失败: %w", err)
		}
		result, err := tx.ExecContext(ctx,
			`INSERT INTO quick_buttons
			 (type, sub_type, label, amount, sort_order, is_active, food_unit)
			 VALUES (?, ?, ?, ?, ?, 1, ?)`,
			recordType, strings.TrimSpace(subType), strings.TrimSpace(label), amount, sortOrder, foodUnit)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("创建按钮失败: %w", err)
		}
		id, _ := result.LastInsertId()
		button, _ := a.queryOne(ctx, "SELECT * FROM quick_buttons WHERE id = ?", id)
		a.addLog(ctx, mcpServiceActor(), "MCP添加按钮", "quick_button", id, strings.TrimSpace(label))
		return nil, mcpQuickButtonOutput{Message: "按钮已创建", Button: button}, nil
	case "update":
		if input.ButtonID <= 0 {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("button_id 必须是正整数")
		}
		existing, err := a.queryOne(ctx, "SELECT * FROM quick_buttons WHERE id = ?", input.ButtonID)
		if isNoRows(err) {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("按钮不存在")
		}
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("加载按钮失败: %w", err)
		}
		recordType := stringValue(existing["type"])
		subType := stringValue(existing["sub_type"])
		label := stringValue(existing["label"])
		amount := floatValue(existing["amount"])
		sortOrder := intValue(existing["sort_order"])
		fields := make([]string, 0, 7)
		args := make([]any, 0, 8)
		if input.Type != nil {
			recordType = strings.TrimSpace(*input.Type)
			fields = append(fields, "type = ?")
			args = append(args, recordType)
		}
		if input.SubType != nil {
			subType = strings.TrimSpace(*input.SubType)
			fields = append(fields, "sub_type = ?")
			args = append(args, subType)
		}
		if input.Label != nil {
			label = strings.TrimSpace(*input.Label)
			fields = append(fields, "label = ?")
			args = append(args, label)
		}
		if input.Amount != nil {
			amount = *input.Amount
			fields = append(fields, "amount = ?")
			args = append(args, amount)
		}
		if input.SortOrder != nil {
			sortOrder = int64(*input.SortOrder)
			fields = append(fields, "sort_order = ?")
			args = append(args, sortOrder)
		}
		if input.IsActive != nil {
			fields = append(fields, "is_active = ?")
			args = append(args, boolInt(*input.IsActive))
		}
		if input.FoodUnit != nil {
			fields = append(fields, "food_unit = ?")
			args = append(args, strings.TrimSpace(*input.FoodUnit))
		}
		if len(fields) == 0 {
			return nil, mcpQuickButtonOutput{Message: "没有可更新的字段", Button: existing}, nil
		}
		if err := validateQuickButtonState(recordType, subType, label, &amount, &sortOrder); err != nil {
			return nil, mcpQuickButtonOutput{}, err
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("更新按钮失败: %w", err)
		}
		defer tx.Rollback()
		if input.SortOrder != nil {
			oldOrder := intValue(existing["sort_order"])
			newOrder := int64(*input.SortOrder)
			if oldOrder != newOrder {
				if newOrder > oldOrder {
					_, err = tx.ExecContext(ctx,
						"UPDATE quick_buttons SET sort_order = sort_order - 1 WHERE sort_order > ? AND sort_order <= ? AND id != ?",
						oldOrder, newOrder, input.ButtonID)
				} else {
					_, err = tx.ExecContext(ctx,
						"UPDATE quick_buttons SET sort_order = sort_order + 1 WHERE sort_order >= ? AND sort_order < ? AND id != ?",
						newOrder, oldOrder, input.ButtonID)
				}
			}
		}
		if err == nil {
			args = append(args, input.ButtonID)
			var result sql.Result
			result, err = tx.ExecContext(ctx,
				"UPDATE quick_buttons SET "+strings.Join(fields, ", ")+" WHERE id = ?", args...)
			if err == nil {
				if affected, affectedErr := result.RowsAffected(); affectedErr != nil {
					err = affectedErr
				} else if affected == 0 {
					return nil, mcpQuickButtonOutput{}, fmt.Errorf("按钮不存在")
				}
			}
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("更新按钮失败: %w", err)
		}
		button, err := a.queryOne(ctx, "SELECT * FROM quick_buttons WHERE id = ?", input.ButtonID)
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("加载更新后的按钮失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP修改按钮", "quick_button", input.ButtonID, stringValue(button["label"]))
		return nil, mcpQuickButtonOutput{Message: "按钮已更新", Button: button}, nil
	case "reorder":
		if len(input.ButtonIDs) == 0 {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("button_ids 不能为空")
		}
		seen := make(map[int64]bool, len(input.ButtonIDs))
		for _, id := range input.ButtonIDs {
			if id <= 0 || seen[id] {
				return nil, mcpQuickButtonOutput{}, fmt.Errorf("button_ids 只能包含不重复的正整数")
			}
			seen[id] = true
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("更新排序失败: %w", err)
		}
		defer tx.Rollback()
		for index, id := range input.ButtonIDs {
			result, err := tx.ExecContext(ctx,
				"UPDATE quick_buttons SET sort_order = ? WHERE id = ?", index+1, id)
			if err != nil {
				return nil, mcpQuickButtonOutput{}, fmt.Errorf("更新排序失败: %w", err)
			}
			if affected, err := result.RowsAffected(); err != nil {
				return nil, mcpQuickButtonOutput{}, fmt.Errorf("更新排序失败: %w", err)
			} else if affected == 0 {
				return nil, mcpQuickButtonOutput{}, fmt.Errorf("按钮不存在")
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("更新排序失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP按钮排序", "quick_button", 0, fmt.Sprintf("%d个按钮", len(input.ButtonIDs)))
		return nil, mcpQuickButtonOutput{Message: "按钮排序已更新"}, nil
	case "delete":
		if input.ButtonID <= 0 {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("button_id 必须是正整数")
		}
		existing, err := a.queryOne(ctx, "SELECT sort_order, label FROM quick_buttons WHERE id = ?", input.ButtonID)
		if isNoRows(err) {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("按钮不存在")
		}
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("加载按钮失败: %w", err)
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("删除按钮失败: %w", err)
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(ctx, "DELETE FROM quick_buttons WHERE id = ?", input.ButtonID)
		if err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("删除按钮失败: %w", err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("删除按钮失败: %w", err)
		} else if affected == 0 {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("按钮不存在")
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE quick_buttons SET sort_order = sort_order - 1 WHERE sort_order > ?",
			intValue(existing["sort_order"])); err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("删除按钮失败: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mcpQuickButtonOutput{}, fmt.Errorf("删除按钮失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除按钮", "quick_button", input.ButtonID, stringValue(existing["label"]))
		return nil, mcpQuickButtonOutput{Message: "按钮已删除"}, nil
	default:
		return nil, mcpQuickButtonOutput{}, fmt.Errorf("action 必须是 create、update、reorder 或 delete")
	}
}

func pointerString(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

type mcpSettingValue struct {
	Key   string `json:"key" jsonschema:"设置键"`
	Value string `json:"value" jsonschema:"设置值"`
}

type mcpUpdateSettingsInput struct {
	Settings []mcpSettingValue `json:"settings" jsonschema:"要更新的设置项列表"`
}

func (a *App) mcpUpdateSettings(ctx context.Context, _ *mcp.CallToolRequest, input mcpUpdateSettingsInput) (*mcp.CallToolResult, mcpSettingsOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpSettingsOutput{}, err
	}
	if len(input.Settings) == 0 {
		return nil, mcpSettingsOutput{}, fmt.Errorf("settings 不能为空")
	}
	type normalizedSetting struct {
		key   string
		value string
	}
	normalized := make([]normalizedSetting, 0, len(input.Settings))
	for _, setting := range input.Settings {
		key := strings.TrimSpace(setting.Key)
		if key == "" {
			return nil, mcpSettingsOutput{}, fmt.Errorf("设置 key 不能为空")
		}
		if !isAllowedMCPSettingKey(key) {
			return nil, mcpSettingsOutput{}, fmt.Errorf("设置 %s 不能通过 MCP 修改", key)
		}
		value, validationMessage := normalizeSettingValue(key, setting.Value)
		if validationMessage != "" {
			return nil, mcpSettingsOutput{}, fmt.Errorf("设置 %s 无效: %s", key, validationMessage)
		}
		normalized = append(normalized, normalizedSetting{key: key, value: value})
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mcpSettingsOutput{}, fmt.Errorf("更新设置失败: %w", err)
	}
	defer tx.Rollback()
	keys := make([]string, 0, len(normalized))
	for _, setting := range normalized {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now','localtime')`,
			setting.key, setting.value); err != nil {
			return nil, mcpSettingsOutput{}, fmt.Errorf("更新设置失败: %w", err)
		}
		keys = append(keys, setting.key)
	}
	if err := tx.Commit(); err != nil {
		return nil, mcpSettingsOutput{}, fmt.Errorf("更新设置失败: %w", err)
	}
	sort.Strings(keys)
	a.addLog(ctx, mcpServiceActor(), "MCP修改设置", "settings", 0, strings.Join(keys, ","))
	settings, err := a.settingsMap(ctx)
	if err != nil {
		return nil, mcpSettingsOutput{}, fmt.Errorf("加载设置失败: %w", err)
	}
	for key := range settings {
		if !isAllowedMCPSettingKey(key) {
			delete(settings, key)
		}
	}
	return nil, mcpSettingsOutput{Settings: settings}, nil
}

type mcpManageGrowthLogsInput struct {
	BabyID       int64    `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Action       string   `json:"action" jsonschema:"操作：update 或 delete"`
	LogID        int64    `json:"log_id" jsonschema:"成长记录 ID"`
	Weight       *float64 `json:"weight,omitempty" jsonschema:"体重，单位 kg"`
	Height       *float64 `json:"height,omitempty" jsonschema:"身高，单位 cm"`
	RecordedDate *string  `json:"recorded_date,omitempty" jsonschema:"记录日期，格式 YYYY-MM-DD"`
	Note         *string  `json:"note,omitempty" jsonschema:"备注"`
}

func (a *App) mcpManageGrowthLogs(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageGrowthLogsInput) (*mcp.CallToolResult, mcpGrowthLogOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	if input.LogID <= 0 {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("log_id 必须是正整数")
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	existing, err := a.queryOne(ctx,
		"SELECT * FROM weight_logs WHERE id = ? AND baby_id = ?", input.LogID, babyID)
	if isNoRows(err) {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("成长记录不存在")
	}
	if err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("加载成长记录失败: %w", err)
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	if action == "delete" {
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpGrowthLogOutput{}, fmt.Errorf("删除成长数据失败: %w", err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM weight_logs WHERE id = ? AND baby_id = ?", input.LogID, babyID); err != nil {
			return nil, mcpGrowthLogOutput{}, fmt.Errorf("删除成长数据失败: %w", err)
		}
		if err := updateBabyWeightFromLatest(ctx, tx, babyID); err != nil {
			return nil, mcpGrowthLogOutput{}, fmt.Errorf("更新宝宝体重失败: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mcpGrowthLogOutput{}, fmt.Errorf("删除成长数据失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除成长数据", "growth_log", input.LogID, "")
		return nil, mcpGrowthLogOutput{Message: "成长记录已删除"}, nil
	}
	if action != "update" {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("action 必须是 update 或 delete")
	}
	weight := asFloatPointer(existing["weight"])
	height := asFloatPointer(existing["height"])
	if input.Weight != nil {
		weight = input.Weight
	}
	if input.Height != nil {
		height = input.Height
	}
	values := growthValues{
		Weight:       weight,
		Height:       height,
		RecordedDate: stringValue(existing["recorded_date"]),
		Note:         strings.TrimSpace(stringValue(existing["note"])),
	}
	if input.RecordedDate != nil {
		values.RecordedDate = strings.TrimSpace(*input.RecordedDate)
	}
	if input.Note != nil {
		values.Note = strings.TrimSpace(*input.Note)
	}
	if err := validateGrowthState(values); err != nil {
		return nil, mcpGrowthLogOutput{}, err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("更新成长数据失败: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		"UPDATE weight_logs SET weight = ?, height = ?, recorded_date = ?, note = ? WHERE id = ? AND baby_id = ?",
		nullableFloatPointer(values.Weight), nullableFloatPointer(values.Height),
		values.RecordedDate, values.Note, input.LogID, babyID); err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("更新成长数据失败: %w", err)
	}
	if err := updateBabyWeightFromLatest(ctx, tx, babyID); err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("更新宝宝体重失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("更新成长数据失败: %w", err)
	}
	updated, err := a.queryOne(ctx,
		"SELECT * FROM weight_logs WHERE id = ? AND baby_id = ?", input.LogID, babyID)
	if err != nil {
		return nil, mcpGrowthLogOutput{}, fmt.Errorf("加载更新后的成长记录失败: %w", err)
	}
	a.addLog(ctx, mcpServiceActor(), "MCP编辑成长数据", "growth_log", input.LogID, values.RecordedDate)
	return nil, mcpGrowthLogOutput{Message: "成长记录已更新", Log: updated}, nil
}

type mcpVaccineDose struct {
	DoseIndex int    `json:"dose_index" jsonschema:"第几剂，必须大于 0"`
	DueDate   string `json:"due_date" jsonschema:"计划或接种日期，格式 YYYY-MM-DD"`
	Note      string `json:"note,omitempty" jsonschema:"备注"`
}

type mcpManageVaccinesInput struct {
	BabyID        int64            `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Action        string           `json:"action" jsonschema:"操作：delete_record、set_plan_date、delete_plan、add_custom_plan 或 delete_custom_plan"`
	VaccineName   string           `json:"vaccine_name,omitempty" jsonschema:"疫苗名称"`
	DoseIndex     int              `json:"dose_index,omitempty" jsonschema:"第几剂"`
	CustomDueDate string           `json:"custom_due_date,omitempty" jsonschema:"计划日期，格式 YYYY-MM-DD"`
	Doses         []mcpVaccineDose `json:"doses,omitempty" jsonschema:"自定义疫苗计划剂次"`
}

func (a *App) mcpManageVaccines(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageVaccinesInput) (*mcp.CallToolResult, mcpMutationOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpMutationOutput{}, err
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	name := strings.TrimSpace(input.VaccineName)
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpMutationOutput{}, err
	}
	switch action {
	case "delete_record":
		if name == "" || input.DoseIndex <= 0 || input.DoseIndex > 100 {
			return nil, mcpMutationOutput{}, fmt.Errorf("vaccine_name 和 dose_index 无效")
		}
		if _, err := a.deleteVaccineRecordSynced(ctx, babyID, name, int64(input.DoseIndex)); err != nil {
			if isNoRows(err) {
				return nil, mcpMutationOutput{}, fmt.Errorf("疫苗记录不存在")
			}
			return nil, mcpMutationOutput{}, fmt.Errorf("删除疫苗记录失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除疫苗记录", "vaccine", 0,
			fmt.Sprintf("%s第%d剂", name, input.DoseIndex))
		return nil, mcpMutationOutput{Message: "疫苗记录已删除"}, nil
	case "set_plan_date":
		plan, err := normalizeVaccinePlanInput(vaccinePlanInput{
			VaccineName:   name,
			DoseIndex:     int64(input.DoseIndex),
			CustomDueDate: input.CustomDueDate,
		})
		if err != nil {
			return nil, mcpMutationOutput{}, err
		}
		name = plan.VaccineName
		date := plan.CustomDueDate
		record, err := a.queryOne(ctx,
			"SELECT id FROM vaccine_records WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?",
			babyID, name, plan.DoseIndex)
		if err != nil && !isNoRows(err) {
			return nil, mcpMutationOutput{}, fmt.Errorf("加载疫苗记录失败: %w", err)
		}
		if record != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("已接种的项目不能修改计划日期")
		}
		custom, err := a.queryOne(ctx,
			"SELECT id FROM vaccine_custom_plans WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?",
			babyID, name, plan.DoseIndex)
		if err != nil && !isNoRows(err) {
			return nil, mcpMutationOutput{}, fmt.Errorf("加载自定义疫苗计划失败: %w", err)
		}
		if custom != nil {
			_, err = a.db.ExecContext(ctx,
				"UPDATE vaccine_custom_plans SET due_date = ? WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?",
				date, babyID, name, plan.DoseIndex)
		} else {
			_, err = a.db.ExecContext(ctx,
				"INSERT OR REPLACE INTO vaccine_plan_overrides (baby_id, vaccine_name, dose_index, custom_due_date) VALUES (?, ?, ?, ?)",
				babyID, name, plan.DoseIndex, date)
		}
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("修改计划日期失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP修改疫苗计划", "vaccine", 0,
			fmt.Sprintf("%s第%d剂 → %s", name, plan.DoseIndex, date))
		return nil, mcpMutationOutput{Message: "疫苗计划日期已更新"}, nil
	case "delete_plan":
		if name == "" || input.DoseIndex <= 0 || input.DoseIndex > 100 {
			return nil, mcpMutationOutput{}, fmt.Errorf("vaccine_name 和 dose_index 无效")
		}
		record, err := a.queryOne(ctx,
			"SELECT id FROM vaccine_records WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?",
			babyID, name, input.DoseIndex)
		if err != nil && !isNoRows(err) {
			return nil, mcpMutationOutput{}, fmt.Errorf("加载疫苗记录失败: %w", err)
		}
		if record != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("已接种的项目不能删除计划")
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除疫苗计划失败: %w", err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx,
			"INSERT OR IGNORE INTO vaccine_plan_deleted (baby_id, vaccine_name, dose_index) VALUES (?, ?, ?)",
			babyID, name, input.DoseIndex); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除疫苗计划失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM vaccine_plan_overrides WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?",
			babyID, name, input.DoseIndex); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除疫苗计划失败: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除疫苗计划失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除疫苗计划", "vaccine", 0,
			fmt.Sprintf("%s第%d剂", name, input.DoseIndex))
		return nil, mcpMutationOutput{Message: "疫苗计划已删除"}, nil
	case "add_custom_plan":
		doses := make([]vaccineCustomDoseInput, len(input.Doses))
		for index, dose := range input.Doses {
			doses[index] = vaccineCustomDoseInput{
				DoseIndex: int64(dose.DoseIndex),
				DueDate:   dose.DueDate,
				Note:      dose.Note,
			}
		}
		plan, err := normalizeVaccineCustomPlanInput(vaccineCustomPlanInput{
			VaccineName: name,
			Doses:       doses,
		})
		if err != nil {
			return nil, mcpMutationOutput{}, err
		}
		name = plan.VaccineName
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("添加疫苗计划失败: %w", err)
		}
		defer tx.Rollback()
		todayString := today().Format("2006-01-02")
		added := 0
		for _, dose := range plan.Doses {
			doseIndex := int(dose.DoseIndex)
			if dose.DueDate == todayString {
				_, _, _, err = a.insertVaccineSyncedTx(
					ctx, tx, babyID, name, doseIndex, dose.DueDate, dose.Note,
				)
			} else {
				_, err = tx.ExecContext(ctx,
					`INSERT OR REPLACE INTO vaccine_custom_plans
					 (baby_id, vaccine_name, dose_index, due_date, note) VALUES (?, ?, ?, ?, ?)`,
					babyID, name, doseIndex, dose.DueDate, dose.Note)
			}
			if err != nil {
				return nil, mcpMutationOutput{}, fmt.Errorf("添加疫苗计划失败: %w", err)
			}
			added++
		}
		if err := tx.Commit(); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("添加疫苗计划失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP添加疫苗计划", "vaccine", 0,
			fmt.Sprintf("%s %d剂", name, added))
		return nil, mcpMutationOutput{Message: fmt.Sprintf("已添加 %d 剂", added)}, nil
	case "delete_custom_plan":
		if name == "" || input.DoseIndex <= 0 || input.DoseIndex > 100 {
			return nil, mcpMutationOutput{}, fmt.Errorf("vaccine_name 和 dose_index 无效")
		}
		result, err := a.db.ExecContext(ctx,
			"DELETE FROM vaccine_custom_plans WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?",
			babyID, name, input.DoseIndex)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除自定义疫苗计划失败: %w", err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除自定义疫苗计划失败: %w", err)
		} else if affected == 0 {
			return nil, mcpMutationOutput{}, fmt.Errorf("自定义疫苗计划不存在")
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除自定义疫苗计划", "vaccine", 0,
			fmt.Sprintf("%s第%d剂", name, input.DoseIndex))
		return nil, mcpMutationOutput{Message: "自定义疫苗计划已删除"}, nil
	default:
		return nil, mcpMutationOutput{}, fmt.Errorf("不支持的疫苗管理操作")
	}
}

type mcpManageHealthInput struct {
	BabyID        int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Action        string `json:"action" jsonschema:"操作：delete_record 或 set_plan_date"`
	Label         string `json:"label" jsonschema:"健康随访名称"`
	CustomDueDate string `json:"custom_due_date,omitempty" jsonschema:"计划日期，格式 YYYY-MM-DD"`
}

func (a *App) mcpManageHealth(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageHealthInput) (*mcp.CallToolResult, mcpMutationOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpMutationOutput{}, err
	}
	label := strings.TrimSpace(input.Label)
	if label == "" {
		return nil, mcpMutationOutput{}, fmt.Errorf("label 不能为空")
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpMutationOutput{}, err
	}
	switch strings.ToLower(strings.TrimSpace(input.Action)) {
	case "delete_record":
		result, err := a.db.ExecContext(ctx,
			"DELETE FROM health_followup_records WHERE baby_id = ? AND label = ?", babyID, label)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除健康随访失败: %w", err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除健康随访失败: %w", err)
		} else if affected == 0 {
			return nil, mcpMutationOutput{}, fmt.Errorf("健康随访记录不存在")
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除健康随访", "health", 0, label)
		return nil, mcpMutationOutput{Message: "健康随访记录已删除"}, nil
	case "set_plan_date":
		plan, err := normalizeHealthPlanInput(healthPlanInput{
			Label:         label,
			CustomDueDate: input.CustomDueDate,
		})
		if err != nil {
			return nil, mcpMutationOutput{}, err
		}
		if _, err := a.db.ExecContext(ctx,
			"INSERT OR REPLACE INTO health_followup_overrides (baby_id, label, custom_due_date) VALUES (?, ?, ?)",
			babyID, plan.Label, plan.CustomDueDate); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("修改健康随访计划失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP修改健康随访计划", "health", 0,
			plan.Label+" → "+plan.CustomDueDate)
		return nil, mcpMutationOutput{Message: "健康随访计划日期已更新"}, nil
	default:
		return nil, mcpMutationOutput{}, fmt.Errorf("action 必须是 delete_record 或 set_plan_date")
	}
}

type mcpManageCountdownsInput struct {
	BabyID      int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Action      string `json:"action" jsonschema:"操作：add、update 或 delete"`
	CountdownID int64  `json:"countdown_id,omitempty" jsonschema:"倒数日 ID；update/delete 需要"`
	Title       string `json:"title,omitempty" jsonschema:"标题"`
	TargetDate  string `json:"target_date,omitempty" jsonschema:"目标日期，格式 YYYY-MM-DD"`
	Note        string `json:"note,omitempty" jsonschema:"备注"`
}

func (a *App) mcpManageCountdowns(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageCountdownsInput) (*mcp.CallToolResult, mcpMutationOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpMutationOutput{}, err
	}
	babyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpMutationOutput{}, err
	}
	switch strings.ToLower(strings.TrimSpace(input.Action)) {
	case "add":
		values, err := normalizeCountdownInput(countdownCreateInput{
			Title:      input.Title,
			TargetDate: input.TargetDate,
			Note:       input.Note,
		})
		if err != nil {
			return nil, mcpMutationOutput{}, err
		}
		result, err := a.db.ExecContext(ctx,
			"INSERT INTO countdown_events (baby_id, title, target_date, note) VALUES (?, ?, ?, ?)",
			babyID, values.Title, values.TargetDate, values.Note)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("添加倒数日失败: %w", err)
		}
		id, _ := result.LastInsertId()
		a.addLog(ctx, mcpServiceActor(), "MCP添加倒数日", "countdown", id, values.Title+" → "+values.TargetDate)
		return nil, mcpMutationOutput{Message: "倒数日已添加", Record: map[string]any{
			"id": id, "baby_id": babyID, "title": values.Title, "target_date": values.TargetDate, "note": values.Note,
		}}, nil
	case "update":
		if input.CountdownID <= 0 {
			return nil, mcpMutationOutput{}, fmt.Errorf("countdown_id 必须是正整数")
		}
		values, err := normalizeCountdownInput(countdownCreateInput{
			Title:      input.Title,
			TargetDate: input.TargetDate,
			Note:       input.Note,
		})
		if err != nil {
			return nil, mcpMutationOutput{}, err
		}
		result, err := a.db.ExecContext(ctx,
			"UPDATE countdown_events SET title = ?, target_date = ?, note = ? WHERE id = ? AND baby_id = ?",
			values.Title, values.TargetDate, values.Note, input.CountdownID, babyID)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("更新倒数日失败: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("更新倒数日失败: %w", err)
		}
		if affected == 0 {
			return nil, mcpMutationOutput{}, fmt.Errorf("倒数日不存在")
		}
		a.addLog(ctx, mcpServiceActor(), "MCP修改倒数日", "countdown", input.CountdownID,
			values.Title+" → "+values.TargetDate)
		return nil, mcpMutationOutput{Message: "倒数日已更新"}, nil
	case "delete":
		if input.CountdownID <= 0 {
			return nil, mcpMutationOutput{}, fmt.Errorf("countdown_id 必须是正整数")
		}
		result, err := a.db.ExecContext(ctx,
			"DELETE FROM countdown_events WHERE id = ? AND baby_id = ?", input.CountdownID, babyID)
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除倒数日失败: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除倒数日失败: %w", err)
		}
		if affected == 0 {
			return nil, mcpMutationOutput{}, fmt.Errorf("倒数日不存在")
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除倒数日", "countdown", input.CountdownID, "")
		return nil, mcpMutationOutput{Message: "倒数日已删除"}, nil
	default:
		return nil, mcpMutationOutput{}, fmt.Errorf("action 必须是 add、update 或 delete")
	}
}

type mcpManageUsersInput struct {
	Action      string `json:"action" jsonschema:"操作：approve、reject、delete、rename 或 reset_password"`
	UserID      int64  `json:"user_id" jsonschema:"用户 ID"`
	Username    string `json:"username,omitempty" jsonschema:"rename 时的新用户名"`
	NewPassword string `json:"new_password,omitempty" jsonschema:"reset_password 时的新密码，长度 6-128"`
}

func (a *App) mcpManageUsers(ctx context.Context, _ *mcp.CallToolRequest, input mcpManageUsersInput) (*mcp.CallToolResult, mcpMutationOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpMutationOutput{}, err
	}
	if input.UserID <= 0 {
		return nil, mcpMutationOutput{}, fmt.Errorf("user_id 必须是正整数")
	}
	user, err := a.queryOne(ctx,
		"SELECT id, username, role, status, is_primary_admin FROM users WHERE id = ?", input.UserID)
	if isNoRows(err) {
		return nil, mcpMutationOutput{}, fmt.Errorf("用户不存在")
	}
	if err != nil {
		return nil, mcpMutationOutput{}, fmt.Errorf("加载用户失败: %w", err)
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	switch action {
	case "approve":
		if _, err := a.db.ExecContext(ctx,
			"UPDATE users SET status = 'approved' WHERE id = ?", input.UserID); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("批准用户失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP审批用户", "user", input.UserID,
			"批准 "+stringValue(user["username"]))
		return nil, mcpMutationOutput{Message: "用户已批准"}, nil
	case "reject":
		if stringValue(user["role"]) == "admin" {
			return nil, mcpMutationOutput{}, fmt.Errorf("管理员账号必须保持已批准状态")
		}
		if _, err := a.db.ExecContext(ctx,
			"UPDATE users SET status = 'rejected' WHERE id = ?", input.UserID); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("拒绝用户失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP审批用户", "user", input.UserID,
			"拒绝 "+stringValue(user["username"]))
		return nil, mcpMutationOutput{Message: "用户已拒绝"}, nil
	case "delete":
		if stringValue(user["role"]) == "admin" {
			return nil, mcpMutationOutput{}, fmt.Errorf("不能删除管理员")
		}
		if _, err := a.db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", input.UserID); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("删除用户失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP删除用户", "user", input.UserID,
			stringValue(user["username"]))
		return nil, mcpMutationOutput{Message: "用户已删除"}, nil
	case "rename":
		username := strings.TrimSpace(input.Username)
		usernameLength := len([]rune(username))
		if usernameLength < 2 {
			return nil, mcpMutationOutput{}, fmt.Errorf("用户名至少 2 个字符")
		}
		if usernameLength > maxUsernameLength {
			return nil, mcpMutationOutput{}, fmt.Errorf("用户名不能超过 %d 个字符", maxUsernameLength)
		}
		existing, err := a.queryOne(ctx,
			"SELECT id FROM users WHERE username = ? AND id != ?", username, input.UserID)
		if err != nil && !isNoRows(err) {
			return nil, mcpMutationOutput{}, fmt.Errorf("检查用户名失败: %w", err)
		}
		if existing != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("用户名已存在")
		}
		if _, err := a.db.ExecContext(ctx,
			"UPDATE users SET username = ? WHERE id = ?", username, input.UserID); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("修改用户名失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP修改用户名", "user", input.UserID,
			stringValue(user["username"])+" → "+username)
		return nil, mcpMutationOutput{Message: "用户名已更新"}, nil
	case "reset_password":
		password := input.NewPassword
		if !isPasswordLengthValid(password) {
			return nil, mcpMutationOutput{}, fmt.Errorf(passwordLengthError)
		}
		if _, err := a.db.ExecContext(ctx,
			"UPDATE users SET password_hash = ?, session_version = session_version + 1 WHERE id = ?",
			hashPassword(password), input.UserID); err != nil {
			return nil, mcpMutationOutput{}, fmt.Errorf("重置密码失败: %w", err)
		}
		a.addLog(ctx, mcpServiceActor(), "MCP重置密码", "user", input.UserID,
			"重置 "+stringValue(user["username"])+" 的密码")
		return nil, mcpMutationOutput{Message: "密码已重置"}, nil
	default:
		return nil, mcpMutationOutput{}, fmt.Errorf("action 必须是 approve、reject、delete、rename 或 reset_password")
	}
}

type mcpClearRecordsInput struct {
	Confirmation string `json:"confirmation" jsonschema:"必须填写 CLEAR_ALL_RECORDS"`
}

func (a *App) mcpClearRecords(ctx context.Context, _ *mcp.CallToolRequest, input mcpClearRecordsInput) (*mcp.CallToolResult, mcpMutationOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionFull); err != nil {
		return nil, mcpMutationOutput{}, err
	}
	if strings.TrimSpace(input.Confirmation) != "CLEAR_ALL_RECORDS" {
		return nil, mcpMutationOutput{}, fmt.Errorf("confirmation 必须为 CLEAR_ALL_RECORDS")
	}
	result, err := a.db.ExecContext(ctx, "DELETE FROM records")
	if err != nil {
		return nil, mcpMutationOutput{}, fmt.Errorf("清除记录失败: %w", err)
	}
	affected, _ := result.RowsAffected()
	a.addLog(ctx, mcpServiceActor(), "MCP清除数据", "data", 0, fmt.Sprintf("清除%d条日常记录", affected))
	return nil, mcpMutationOutput{Message: fmt.Sprintf("已清除 %d 条日常记录", affected)}, nil
}
