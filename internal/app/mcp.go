package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpEndpoint               = "/mcp"
	mcpAPIKeySetting          = "mcp_api_key"
	mcpEnabledSetting         = "mcp_enabled"
	mcpPermissionSetting      = "mcp_permission_level"
	mcpMaxRequestBodyBytes    = 1 << 20
	mcpRateLimitPerMinute     = 60
	mcpRateLimitWindow        = time.Minute
	mcpDefaultListLimit       = 50
	mcpMaxListLimit           = 200
	mcpRecentDataDays         = 30
	mcpToolVersion            = "2.0.0"
	mcpListRecordsDescription = "列出指定日期或日期范围内的记录，按时间倒序分页返回"
)

type mcpPermission string

const (
	mcpPermissionUnknown  mcpPermission = ""
	mcpPermissionBasic    mcpPermission = "basic"
	mcpPermissionAdvanced mcpPermission = "advanced"
	mcpPermissionFull     mcpPermission = "full"
)

func parseMCPPermission(value string) (mcpPermission, bool) {
	switch permission := mcpPermission(strings.ToLower(strings.TrimSpace(value))); permission {
	case mcpPermissionBasic, mcpPermissionAdvanced, mcpPermissionFull:
		return permission, true
	default:
		return mcpPermissionUnknown, false
	}
}

func (p mcpPermission) rank() int {
	switch p {
	case mcpPermissionBasic:
		return 1
	case mcpPermissionAdvanced:
		return 2
	case mcpPermissionFull:
		return 3
	default:
		return 0
	}
}

func (p mcpPermission) allows(required mcpPermission) bool {
	return p.rank() > 0 && p.rank() >= required.rank()
}

func (p mcpPermission) label() string {
	switch p {
	case mcpPermissionBasic:
		return "基础"
	case mcpPermissionAdvanced:
		return "进阶"
	case mcpPermissionFull:
		return "完全"
	default:
		return "未设置"
	}
}

func (p mcpPermission) description() string {
	switch p {
	case mcpPermissionBasic:
		return "只读最近 30 天的记录、成长数据和宝宝资料"
	case mcpPermissionAdvanced:
		return "可读取最近 30 天数据，并新增日常、成长、疫苗和健康随访记录"
	case mcpPermissionFull:
		return "可访问全部历史数据，并修改宝宝资料、业务配置和管理数据"
	default:
		return "权限配置无效，已按基础权限运行"
	}
}

type mcpRateLimiter struct {
	mu      sync.Mutex
	entries map[string]mcpRateEntry
	limit   int
	window  time.Duration
}

type mcpRateEntry struct {
	start time.Time
	count int
}

func newMCPRateLimiter(limit int, window time.Duration) *mcpRateLimiter {
	return &mcpRateLimiter{
		entries: make(map[string]mcpRateEntry),
		limit:   limit,
		window:  window,
	}
}

func (l *mcpRateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry, ok := l.entries[key]
	if !ok || now.Sub(entry.start) >= l.window {
		l.entries[key] = mcpRateEntry{start: now, count: 1}
		return true
	}
	if entry.count >= l.limit {
		return false
	}
	entry.count++
	l.entries[key] = entry
	return true
}

func (a *App) newMCPHandler() http.Handler {
	streamable := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		permission, err := a.mcpPermissionLevel(r.Context())
		if err != nil {
			a.logger.Error("load MCP permission", "error", err)
			permission = mcpPermissionBasic
		}
		return a.newMCPServer(permission)
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		Logger:                     a.logger,
		MaxRequestBodyBytes:        mcpMaxRequestBodyBytes,
		SessionTimeout:             30 * time.Minute,
		DisableLocalhostProtection: false,
	})

	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "MCP 请求来源不受信任")
	}))
	protectedStreamable := protection.Handler(streamable)
	limiter := newMCPRateLimiter(mcpRateLimitPerMinute, mcpRateLimitWindow)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.mcpAvailable(r.Context()) {
			http.NotFound(w, r)
			return
		}
		if !a.checkMCPAPIKey(r) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="baby-tracker-mcp"`)
			writeError(w, http.StatusUnauthorized, "未授权，请提供有效的 MCP API 密钥")
			return
		}
		if !limiter.allow(mcpRemoteKey(r), time.Now()) {
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "MCP 请求过于频繁，请稍后重试")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		protectedStreamable.ServeHTTP(w, r)
	})
}

func (a *App) mcpAvailable(ctx context.Context) bool {
	return a.mcpEnabled(ctx)
}

func (a *App) mcpEnabled(ctx context.Context) bool {
	row, err := a.queryOne(ctx, "SELECT value FROM settings WHERE key = ?", mcpEnabledSetting)
	if err != nil || row == nil {
		return false
	}
	return boolValue(stringValue(row["value"]))
}

func (a *App) mcpPermissionLevel(ctx context.Context) (mcpPermission, error) {
	row, err := a.queryOne(ctx, "SELECT value FROM settings WHERE key = ?", mcpPermissionSetting)
	if isNoRows(err) || row == nil {
		return mcpPermissionBasic, nil
	}
	if err != nil {
		return mcpPermissionBasic, fmt.Errorf("load MCP permission: %w", err)
	}
	permission, ok := parseMCPPermission(stringValue(row["value"]))
	if !ok {
		return mcpPermissionBasic, nil
	}
	return permission, nil
}

func (a *App) setMCPPermissionLevel(ctx context.Context, permission mcpPermission) error {
	if !permission.allows(mcpPermissionBasic) {
		return fmt.Errorf("invalid MCP permission %q", permission)
	}
	_, err := a.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now','localtime')`,
		mcpPermissionSetting, string(permission))
	return err
}

func (a *App) requireMCPPermission(ctx context.Context, required mcpPermission) (mcpPermission, error) {
	permission, err := a.mcpPermissionLevel(ctx)
	if err != nil {
		return mcpPermissionBasic, err
	}
	if !permission.allows(required) {
		return permission, fmt.Errorf(
			"当前 MCP 权限为%s，此操作需要%s权限",
			permission.label(),
			required.label(),
		)
	}
	return permission, nil
}

func mcpRecentStartDate() string {
	return today().AddDate(0, 0, -(mcpRecentDataDays - 1)).Format("2006-01-02")
}

func (a *App) validateMCPDateAccess(ctx context.Context, date string) (mcpPermission, error) {
	permission, err := a.requireMCPPermission(ctx, mcpPermissionBasic)
	if err != nil {
		return permission, err
	}
	date, err = normalizeMCPDate(date)
	if err != nil {
		return permission, err
	}
	if permission == mcpPermissionFull {
		return permission, nil
	}
	startDate := mcpRecentStartDate()
	endDate := today().Format("2006-01-02")
	if date < startDate || date > endDate {
		return permission, fmt.Errorf(
			"当前 MCP 权限为%s，只能访问 %s 至 %s 的数据",
			permission.label(),
			startDate,
			endDate,
		)
	}
	return permission, nil
}

func (a *App) validateMCPTimestampAccess(ctx context.Context, timestamp string) (mcpPermission, error) {
	permission, err := a.requireMCPPermission(ctx, mcpPermissionAdvanced)
	if err != nil {
		return permission, err
	}
	if permission == mcpPermissionFull {
		return permission, nil
	}
	date := strings.TrimSpace(timestamp)
	if len(date) >= len("2006-01-02") {
		date = date[:len("2006-01-02")]
	}
	if _, err := parseDate(date); err != nil {
		return permission, fmt.Errorf("timestamp 格式无效，需要 YYYY-MM-DD HH:MM:SS 或 RFC3339")
	}
	startDate := mcpRecentStartDate()
	endDate := today().Format("2006-01-02")
	if date < startDate || date > endDate {
		return permission, fmt.Errorf(
			"进阶权限只能新增 %s 至 %s 的记录；完全权限可补录任意日期",
			startDate,
			endDate,
		)
	}
	return permission, nil
}

func (a *App) setMCPEnabled(ctx context.Context, enabled bool) error {
	value := "0"
	if enabled {
		value = "1"
	}
	_, err := a.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now','localtime')`,
		mcpEnabledSetting, value)
	return err
}

func (a *App) mcpConfigData(ctx context.Context) map[string]any {
	enabled := a.mcpEnabled(ctx)
	permission, err := a.mcpPermissionLevel(ctx)
	if err != nil {
		a.logger.Error("load MCP permission", "error", err)
		permission = mcpPermissionBasic
	}
	return map[string]any{
		"enabled":             enabled,
		"available":           enabled,
		"endpoint":            mcpEndpoint,
		"permission_level":    string(permission),
		"permission_label":    permission.label(),
		"permission_summary":  permission.description(),
		"recent_data_days":    mcpRecentDataDays,
		"full_access_warning": "完全权限允许 MCP 读取全部历史数据并修改业务配置，启用前请先备份数据。",
	}
}

func (a *App) getMCPConfig(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	writeJSON(w, http.StatusOK, a.mcpConfigData(r.Context()))
}

func (a *App) updateMCPConfig(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	var input struct {
		Enabled               *bool  `json:"enabled"`
		PermissionLevel       string `json:"permission_level"`
		AcknowledgeFullAccess bool   `json:"acknowledge_full_access"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	requestedPermission := strings.TrimSpace(input.PermissionLevel)
	if input.Enabled == nil && requestedPermission == "" {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}

	var (
		actions []string
		message string
	)
	if requestedPermission != "" {
		permission, ok := parseMCPPermission(requestedPermission)
		if !ok {
			writeError(w, http.StatusBadRequest, "MCP 权限档位无效")
			return
		}
		currentPermission, err := a.mcpPermissionLevel(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "加载 MCP 权限失败")
			return
		}
		if permission == mcpPermissionFull && currentPermission != mcpPermissionFull &&
			!input.AcknowledgeFullAccess {
			writeError(w, http.StatusBadRequest, "启用完全权限前需要确认风险并备份数据")
			return
		}
		if permission != currentPermission {
			if err := a.setMCPPermissionLevel(r.Context(), permission); err != nil {
				writeError(w, http.StatusInternalServerError, "保存 MCP 权限失败")
				return
			}
			actions = append(actions, "修改MCP权限")
			message = fmt.Sprintf("MCP 权限已设为%s", permission.label())
		}
	}
	if input.Enabled != nil {
		enabled := *input.Enabled
		if err := a.setMCPEnabled(r.Context(), enabled); err != nil {
			writeError(w, http.StatusInternalServerError, "保存 MCP 开关失败")
			return
		}
		if enabled {
			actions = append(actions, "开启MCP服务")
			message = "MCP 服务已开启"
		} else {
			actions = append(actions, "关闭MCP服务")
			message = "MCP 服务已关闭"
		}
	}
	if len(actions) == 0 {
		message = "MCP 配置未变更"
	}
	for _, action := range actions {
		a.addLog(r.Context(), user, action, "settings", 0, "")
	}
	payload := a.mcpConfigData(r.Context())
	payload["message"] = message
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) checkMCPAPIKey(r *http.Request) bool {
	provided := bearerToken(r)
	if provided == "" {
		return false
	}
	row, err := a.queryOne(r.Context(),
		"SELECT value FROM settings WHERE key = ?", mcpAPIKeySetting)
	if err != nil {
		return false
	}
	expected := stringValue(row["value"])
	return expected != "" && constantTimeStringEqual(provided, expected)
}

func mcpRemoteKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if value := strings.TrimSpace(r.RemoteAddr); value != "" {
		return value
	}
	return "unknown"
}

func (a *App) getMCPAPIKey(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(apiUser(r)) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	row, err := a.queryOne(r.Context(),
		"SELECT value FROM settings WHERE key = ?", mcpAPIKeySetting)
	if err != nil && !isNoRows(err) {
		writeError(w, http.StatusInternalServerError, "加载 MCP 密钥失败")
		return
	}
	apiKey := ""
	if row != nil {
		apiKey = stringValue(row["value"])
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_key": apiKey})
}

func (a *App) generateMCPAPIKey(w http.ResponseWriter, r *http.Request) {
	user := apiUser(r)
	if !isAdmin(user) {
		writeError(w, http.StatusForbidden, "无权限")
		return
	}
	apiKey := randomToken(32)
	if _, err := a.db.ExecContext(r.Context(),
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now','localtime')`,
		mcpAPIKeySetting, apiKey); err != nil {
		writeError(w, http.StatusInternalServerError, "生成 MCP 密钥失败")
		return
	}
	a.addLog(r.Context(), user, "生成MCP密钥", "settings", 0, "")
	writeJSON(w, http.StatusOK, map[string]any{"api_key": apiKey})
}

func (a *App) newMCPServer(permission mcpPermission) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:        "baby-tracker",
		Title:       "Baby Tracker",
		Description: "读取和记录 Baby Tracker 本地育儿数据",
		Version:     mcpToolVersion,
	}, &mcp.ServerOptions{
		Instructions: fmt.Sprintf(
			"此服务默认关闭，需由管理员显式启用并配置独立的 MCP API 密钥。当前权限档位：%s。%s",
			permission.label(),
			permission.description(),
		),
		Logger: a.logger,
	})
	a.registerMCPTools(server, permission)
	return server
}

func (a *App) registerMCPTools(server *mcp.Server, permission mcpPermission) {
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_get_summary",
		"读取每日概览",
		"读取指定日期的奶量目标、喂养次数、排泄次数、上次喂养和快捷按钮。基础与进阶档仅可读取最近 30 天。",
	), a.mcpGetSummary)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_records",
		"列出记录",
		mcpListRecordsDescription,
	), a.mcpListRecords)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_growth_logs",
		"列出成长记录",
		"列出体重和身高记录。基础与进阶档仅返回最近 30 天，完全档可查询全部历史。",
	), a.mcpListGrowthLogs)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_get_baby",
		"读取宝宝资料",
		"读取宝宝姓名、性别、出生日期、体重、早产标记和主题色。省略 baby_id 时使用第一个宝宝。",
	), a.mcpGetBaby)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_babies",
		"列出宝宝",
		"列出全部宝宝及其 ID。其他宝宝相关工具可通过可选 baby_id 指定宝宝。",
	), a.mcpListBabies)
	mcp.AddTool(server, mcpReadOnlyTool(
		"baby_tracker_list_quick_buttons",
		"列出快捷按钮",
		"列出快捷记录按钮及其类型、子类型、预设量和排序。基础与进阶档只返回已启用按钮。",
	), a.mcpListQuickButtons)
	if !permission.allows(mcpPermissionAdvanced) {
		return
	}
	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_create_record",
		"创建记录",
		"创建一条喂养、排泄、症状或补充记录。基础档不可用；进阶档只能记录最近 30 天。",
		false,
	), a.mcpCreateRecord)
	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_press_quick_button",
		"使用快捷按钮记录",
		"按快捷按钮 ID 创建一条记录。按钮必须存在且已启用；省略时间时使用当前本地时间。",
		false,
	), a.mcpPressQuickButton)
	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_add_growth_log",
		"新增成长记录",
		"新增一条体重或身高记录。进阶档只能记录最近 30 天；完全档可补录任意日期。",
		false,
	), a.mcpAddGrowthLog)
	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_record_vaccine",
		"记录疫苗接种",
		"记录某个疫苗剂次的接种日期和备注。",
		true,
	), a.mcpRecordVaccine)
	mcp.AddTool(server, mcpWriteTool(
		"baby_tracker_record_health_followup",
		"记录健康随访",
		"记录一次健康随访的完成日期和备注。",
		true,
	), a.mcpRecordHealthFollowup)
	if !permission.allows(mcpPermissionFull) {
		return
	}
	a.registerMCPFullTools(server)
}

func mcpReadOnlyTool(name, title, description string) *mcp.Tool {
	openWorld := false
	return &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: description,
		Annotations: &mcp.ToolAnnotations{
			Title:          title,
			ReadOnlyHint:   true,
			OpenWorldHint:  &openWorld,
			IdempotentHint: true,
		},
	}
}

func mcpWriteTool(name, title, description string, idempotent bool) *mcp.Tool {
	destructive := false
	openWorld := false
	return &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: description,
		Annotations: &mcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    false,
			DestructiveHint: &destructive,
			OpenWorldHint:   &openWorld,
			IdempotentHint:  idempotent,
		},
	}
}

func mcpDestructiveTool(name, title, description string) *mcp.Tool {
	destructive := true
	openWorld := false
	return &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: description,
		Annotations: &mcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    false,
			DestructiveHint: &destructive,
			OpenWorldHint:   &openWorld,
			IdempotentHint:  false,
		},
	}
}

type mcpSummaryInput struct {
	BabyID int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Date   string `json:"date,omitempty" jsonschema:"日期，格式 YYYY-MM-DD；省略时使用今天"`
}

type mcpSummaryOutput struct {
	Summary map[string]any `json:"summary" jsonschema:"指定日期的每日概览"`
}

func (a *App) mcpGetSummary(ctx context.Context, _ *mcp.CallToolRequest, input mcpSummaryInput) (*mcp.CallToolResult, mcpSummaryOutput, error) {
	ctx, err := a.scopedContext(ctx, input.BabyID)
	if err != nil {
		return nil, mcpSummaryOutput{}, err
	}
	targetDate, err := normalizeMCPDate(input.Date)
	if err != nil {
		return nil, mcpSummaryOutput{}, err
	}
	permission, err := a.validateMCPDateAccess(ctx, targetDate)
	if err != nil {
		return nil, mcpSummaryOutput{}, err
	}
	summary, err := a.todaySummaryData(ctx, targetDate, mcpServiceActor())
	if err != nil {
		return nil, mcpSummaryOutput{}, fmt.Errorf("加载每日概览失败: %w", err)
	}
	if permission != mcpPermissionFull {
		start := mcpRecentStartDate() + " 00:00:00"
		end := today().Format("2006-01-02") + " 23:59:59"
		babyID, err := a.effectiveBabyID(ctx)
		if err != nil {
			return nil, mcpSummaryOutput{}, err
		}
		recent, err := a.queryMaps(ctx,
			"SELECT * FROM records WHERE baby_id = ? AND timestamp >= ? AND timestamp <= ? ORDER BY timestamp DESC, id DESC LIMIT 5",
			babyID, start, end)
		if err != nil {
			return nil, mcpSummaryOutput{}, fmt.Errorf("加载最近记录失败: %w", err)
		}
		lastFeed, err := a.queryOne(ctx,
			"SELECT * FROM records WHERE baby_id = ? AND type = 'feed' AND timestamp >= ? AND timestamp <= ? ORDER BY timestamp DESC, id DESC LIMIT 1",
			babyID, start, end)
		if err != nil && !isNoRows(err) {
			return nil, mcpSummaryOutput{}, fmt.Errorf("加载最近喂养失败: %w", err)
		}
		summary["recent_records"] = recent
		summary["last_feed_time"] = nil
		if lastFeed != nil {
			summary["last_feed_time"] = lastFeed["timestamp"]
		}
		summary["data_scope_start"] = mcpRecentStartDate()
		summary["data_scope_end"] = today().Format("2006-01-02")
	} else {
		summary["data_scope_start"] = nil
		summary["data_scope_end"] = nil
	}
	return nil, mcpSummaryOutput{Summary: summary}, nil
}

type mcpListRecordsInput struct {
	BabyID    int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Date      string `json:"date,omitempty" jsonschema:"单日日期，格式 YYYY-MM-DD；省略时使用今天。与 start_date/end_date 二选一"`
	StartDate string `json:"start_date,omitempty" jsonschema:"范围起始日期，格式 YYYY-MM-DD"`
	EndDate   string `json:"end_date,omitempty" jsonschema:"范围结束日期，格式 YYYY-MM-DD"`
	Type      string `json:"type,omitempty" jsonschema:"记录类型：feed、excrete、symptom 或 supplement；省略时返回全部类型"`
	Limit     int    `json:"limit,omitempty" jsonschema:"每页条数，默认 50，最大 200"`
	Offset    int    `json:"offset,omitempty" jsonschema:"分页偏移量，默认 0"`
}

type mcpListRecordsOutput struct {
	Date      string           `json:"date,omitempty" jsonschema:"单日查询日期"`
	StartDate string           `json:"start_date" jsonschema:"查询起始日期"`
	EndDate   string           `json:"end_date" jsonschema:"查询结束日期"`
	Records   []map[string]any `json:"records" jsonschema:"记录列表"`
	Total     int64            `json:"total" jsonschema:"该日期范围与类型下的总记录数"`
	Limit     int              `json:"limit" jsonschema:"当前分页大小"`
	Offset    int              `json:"offset" jsonschema:"当前分页偏移量"`
	HasMore   bool             `json:"has_more" jsonschema:"是否还有下一页"`
}

func (a *App) mcpListRecords(ctx context.Context, _ *mcp.CallToolRequest, input mcpListRecordsInput) (*mcp.CallToolResult, mcpListRecordsOutput, error) {
	ctx, err := a.scopedContext(ctx, input.BabyID)
	if err != nil {
		return nil, mcpListRecordsOutput{}, err
	}
	babyID, err := a.effectiveBabyID(ctx)
	if err != nil {
		return nil, mcpListRecordsOutput{}, err
	}
	startDate := strings.TrimSpace(input.StartDate)
	endDate := strings.TrimSpace(input.EndDate)
	singleDate := strings.TrimSpace(input.Date)
	if startDate == "" && endDate == "" {
		singleDate, err = normalizeMCPDate(singleDate)
		if err != nil {
			return nil, mcpListRecordsOutput{}, err
		}
		startDate, endDate = singleDate, singleDate
	} else {
		if singleDate != "" {
			return nil, mcpListRecordsOutput{}, fmt.Errorf("date 不能与 start_date/end_date 同时使用")
		}
		startDate, err = normalizeMCPDate(startDate)
		if err != nil {
			return nil, mcpListRecordsOutput{}, err
		}
		endDate, err = normalizeMCPDate(endDate)
		if err != nil {
			return nil, mcpListRecordsOutput{}, err
		}
	}
	if startDate > endDate {
		return nil, mcpListRecordsOutput{}, fmt.Errorf("start_date 不能晚于 end_date")
	}
	if _, err := a.validateMCPDateAccess(ctx, startDate); err != nil {
		return nil, mcpListRecordsOutput{}, err
	}
	if _, err := a.validateMCPDateAccess(ctx, endDate); err != nil {
		return nil, mcpListRecordsOutput{}, err
	}
	recordType := strings.TrimSpace(input.Type)
	if recordType != "" && !validRecordType(recordType) {
		return nil, mcpListRecordsOutput{}, fmt.Errorf("无效的记录类型 %q，可用类型为 feed、excrete、symptom、supplement", recordType)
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
	start, _ := dayRange(startDate)
	_, end := dayRange(endDate)
	where := " WHERE baby_id = ? AND timestamp >= ? AND timestamp <= ?"
	args := []any{babyID, start, end}
	if recordType != "" {
		where += " AND type = ?"
		args = append(args, recordType)
	}
	countRow, err := a.queryOne(ctx, "SELECT COUNT(*) AS total FROM records"+where, args...)
	if err != nil {
		return nil, mcpListRecordsOutput{}, fmt.Errorf("统计记录失败: %w", err)
	}
	queryArgs := append(append([]any{}, args...), limit, offset)
	records, err := a.queryMaps(ctx,
		"SELECT * FROM records"+where+" ORDER BY timestamp DESC, id DESC LIMIT ? OFFSET ?",
		queryArgs...)
	if err != nil {
		return nil, mcpListRecordsOutput{}, fmt.Errorf("加载记录失败: %w", err)
	}
	total := intValue(countRow["total"])
	return nil, mcpListRecordsOutput{
		Date:      singleDate,
		StartDate: startDate,
		EndDate:   endDate,
		Records:   records,
		Total:     total,
		Limit:     limit,
		Offset:    offset,
		HasMore:   int64(offset+len(records)) < total,
	}, nil
}

type mcpEmptyInput struct{}

type mcpBabyInput struct {
	BabyID int64 `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
}

type mcpBabyOutput struct {
	Baby map[string]any `json:"baby" jsonschema:"宝宝资料"`
}

type mcpBabiesOutput struct {
	Babies        []map[string]any `json:"babies" jsonschema:"宝宝列表"`
	DefaultBabyID int64            `json:"default_baby_id" jsonschema:"未指定 baby_id 时使用的宝宝 ID"`
}

func (a *App) mcpListBabies(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyInput) (*mcp.CallToolResult, mcpBabiesOutput, error) {
	babies, err := a.queryMaps(ctx, "SELECT * FROM babies ORDER BY id")
	if err != nil {
		return nil, mcpBabiesOutput{}, fmt.Errorf("加载宝宝列表失败: %w", err)
	}
	defaultID, err := a.firstBabyID(ctx)
	if err != nil {
		return nil, mcpBabiesOutput{}, fmt.Errorf("加载默认宝宝失败: %w", err)
	}
	return nil, mcpBabiesOutput{Babies: babies, DefaultBabyID: defaultID}, nil
}

func (a *App) mcpGetBaby(ctx context.Context, _ *mcp.CallToolRequest, input mcpBabyInput) (*mcp.CallToolResult, mcpBabyOutput, error) {
	ctx, err := a.scopedContext(ctx, input.BabyID)
	if err != nil {
		return nil, mcpBabyOutput{}, err
	}
	babyID, err := a.effectiveBabyID(ctx)
	if err != nil {
		return nil, mcpBabyOutput{}, err
	}
	baby, err := a.queryOne(ctx, "SELECT * FROM babies WHERE id = ?", babyID)
	if isNoRows(err) {
		return nil, mcpBabyOutput{}, fmt.Errorf("尚未配置宝宝资料")
	}
	if err != nil {
		return nil, mcpBabyOutput{}, fmt.Errorf("加载宝宝资料失败: %w", err)
	}
	return nil, mcpBabyOutput{Baby: baby}, nil
}

type mcpQuickButtonsOutput struct {
	Buttons []map[string]any `json:"buttons" jsonschema:"已启用的快捷按钮"`
}

func (a *App) mcpListQuickButtons(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyInput) (*mcp.CallToolResult, mcpQuickButtonsOutput, error) {
	query := `SELECT id, type, sub_type, label, amount, sort_order, is_active, food_unit
		FROM quick_buttons WHERE is_active = 1 ORDER BY sort_order, id`
	permission, err := a.mcpPermissionLevel(ctx)
	if err != nil {
		return nil, mcpQuickButtonsOutput{}, fmt.Errorf("加载 MCP 权限失败: %w", err)
	}
	if permission == mcpPermissionFull {
		query = `SELECT id, type, sub_type, label, amount, sort_order, is_active, food_unit
			FROM quick_buttons ORDER BY sort_order, id`
	}
	buttons, err := a.queryMaps(ctx, query)
	if err != nil {
		return nil, mcpQuickButtonsOutput{}, fmt.Errorf("加载快捷按钮失败: %w", err)
	}
	return nil, mcpQuickButtonsOutput{Buttons: buttons}, nil
}

type mcpCreateRecordInput struct {
	BabyID      int64    `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	Type        string   `json:"type" jsonschema:"记录类型，必须是 feed、excrete、symptom 或 supplement"`
	SubType     string   `json:"sub_type" jsonschema:"记录子类型，例如 formula、urine、stool、vomit、vitamin_d"`
	Amount      *float64 `json:"amount,omitempty" jsonschema:"数量；奶量按 ml，辅食按 food_unit，其他记录按实际含义"`
	Duration    *int     `json:"duration,omitempty" jsonschema:"持续时间，单位分钟"`
	Color       string   `json:"color,omitempty" jsonschema:"颜色描述"`
	Consistency string   `json:"consistency,omitempty" jsonschema:"性状描述"`
	Temperature *float64 `json:"temperature,omitempty" jsonschema:"体温，单位摄氏度"`
	Note        string   `json:"note,omitempty" jsonschema:"备注"`
	Timestamp   string   `json:"timestamp,omitempty" jsonschema:"本地时间，格式 YYYY-MM-DD HH:MM:SS；省略时使用当前时间"`
	FoodUnit    string   `json:"food_unit,omitempty" jsonschema:"辅食单位，例如 g、勺、块"`
}

type mcpRecordOutput struct {
	Message         string         `json:"message" jsonschema:"操作结果"`
	Record          map[string]any `json:"record" jsonschema:"创建后的完整记录"`
	SyncedBabyIDs   []int64        `json:"synced_baby_ids,omitempty" jsonschema:"同时记录到其他宝宝的数据归属"`
	SyncedRecordIDs []int64        `json:"synced_record_ids,omitempty" jsonschema:"同时创建的其他宝宝记录 ID"`
}

func (a *App) mcpCreateRecord(ctx context.Context, _ *mcp.CallToolRequest, input mcpCreateRecordInput) (*mcp.CallToolResult, mcpRecordOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionAdvanced); err != nil {
		return nil, mcpRecordOutput{}, err
	}
	sourceBabyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpRecordOutput{}, err
	}
	recordType := strings.TrimSpace(input.Type)
	subType := strings.TrimSpace(input.SubType)
	if !validRecordType(recordType) {
		return nil, mcpRecordOutput{}, fmt.Errorf("无效的记录类型 %q，可用类型为 feed、excrete、symptom、supplement", recordType)
	}
	if subType == "" {
		return nil, mcpRecordOutput{}, fmt.Errorf("sub_type 不能为空")
	}
	timestamp, err := normalizeMCPTimestamp(input.Timestamp)
	if err != nil {
		return nil, mcpRecordOutput{}, err
	}
	if _, err := a.validateMCPTimestampAccess(ctx, timestamp); err != nil {
		return nil, mcpRecordOutput{}, err
	}
	recordID, syncedBabyIDs, syncedRecordIDs, err := a.createRecordSynced(ctx, sourceBabyID, recordCreateValues{
		Type:        recordType,
		SubType:     subType,
		Amount:      nullableFloatPointer(input.Amount),
		Duration:    nullableIntPointer(input.Duration),
		Color:       strings.TrimSpace(input.Color),
		Consistency: strings.TrimSpace(input.Consistency),
		Temperature: nullableFloatPointer(input.Temperature),
		Note:        strings.TrimSpace(input.Note),
		Timestamp:   timestamp,
		FoodUnit:    strings.TrimSpace(input.FoodUnit),
	})
	if err != nil {
		return nil, mcpRecordOutput{}, fmt.Errorf("创建记录失败: %w", err)
	}
	recordCtx := withBabyID(ctx, sourceBabyID)
	record, err := a.queryOne(recordCtx, "SELECT * FROM records WHERE id = ? AND baby_id = ?", recordID, sourceBabyID)
	if err != nil {
		return nil, mcpRecordOutput{}, fmt.Errorf("记录已创建但加载详情失败: %w", err)
	}
	a.addLog(ctx, mcpServiceActor(), "MCP创建记录", "record", recordID,
		fmt.Sprintf("%s/%s @ %s", recordType, subType, timestamp))
	return nil, mcpRecordOutput{
		Message:         "记录已创建",
		Record:          record,
		SyncedBabyIDs:   syncedBabyIDs,
		SyncedRecordIDs: syncedRecordIDs,
	}, nil
}

type mcpPressQuickButtonInput struct {
	BabyID    int64  `json:"baby_id,omitempty" jsonschema:"宝宝 ID；省略时使用第一个宝宝"`
	ButtonID  int64  `json:"button_id" jsonschema:"已启用的快捷按钮 ID"`
	Timestamp string `json:"timestamp,omitempty" jsonschema:"本地时间，格式 YYYY-MM-DD HH:MM:SS；省略时使用当前时间"`
}

type mcpQuickButtonRecordOutput struct {
	Message         string         `json:"message" jsonschema:"操作结果"`
	Button          map[string]any `json:"button" jsonschema:"使用的快捷按钮"`
	Record          map[string]any `json:"record" jsonschema:"创建后的完整记录"`
	SyncedBabyIDs   []int64        `json:"synced_baby_ids,omitempty" jsonschema:"同时记录到其他宝宝的数据归属"`
	SyncedRecordIDs []int64        `json:"synced_record_ids,omitempty" jsonschema:"同时创建的其他宝宝记录 ID"`
}

func (a *App) mcpPressQuickButton(ctx context.Context, _ *mcp.CallToolRequest, input mcpPressQuickButtonInput) (*mcp.CallToolResult, mcpQuickButtonRecordOutput, error) {
	if _, err := a.requireMCPPermission(ctx, mcpPermissionAdvanced); err != nil {
		return nil, mcpQuickButtonRecordOutput{}, err
	}
	if input.ButtonID <= 0 {
		return nil, mcpQuickButtonRecordOutput{}, fmt.Errorf("button_id 必须是正整数")
	}
	sourceBabyID, err := a.resolveExplicitBabyID(ctx, input.BabyID)
	if err != nil {
		return nil, mcpQuickButtonRecordOutput{}, err
	}
	button, err := a.queryOne(ctx,
		"SELECT * FROM quick_buttons WHERE id = ? AND is_active = 1", input.ButtonID)
	if isNoRows(err) {
		return nil, mcpQuickButtonRecordOutput{}, fmt.Errorf("快捷按钮 %d 不存在或未启用", input.ButtonID)
	}
	if err != nil {
		return nil, mcpQuickButtonRecordOutput{}, fmt.Errorf("加载快捷按钮失败: %w", err)
	}
	timestamp, err := normalizeMCPTimestamp(input.Timestamp)
	if err != nil {
		return nil, mcpQuickButtonRecordOutput{}, err
	}
	if _, err := a.validateMCPTimestampAccess(ctx, timestamp); err != nil {
		return nil, mcpQuickButtonRecordOutput{}, err
	}
	recordID, syncedBabyIDs, syncedRecordIDs, err := a.createRecordSynced(ctx, sourceBabyID, recordCreateValues{
		Type:      stringValue(button["type"]),
		SubType:   stringValue(button["sub_type"]),
		Amount:    nullableNumber(button["amount"]),
		Timestamp: timestamp,
		FoodUnit:  stringValue(button["food_unit"]),
	})
	if err != nil {
		return nil, mcpQuickButtonRecordOutput{}, fmt.Errorf("快捷记录失败: %w", err)
	}
	record, err := a.queryOne(ctx,
		"SELECT * FROM records WHERE id = ? AND baby_id = ?", recordID, sourceBabyID)
	if err != nil {
		return nil, mcpQuickButtonRecordOutput{}, fmt.Errorf("记录已创建但加载详情失败: %w", err)
	}
	label := stringValue(button["label"])
	a.addLog(ctx, mcpServiceActor(), "MCP快捷记录", "record", recordID,
		fmt.Sprintf("%s @ %s", label, timestamp))
	return nil, mcpQuickButtonRecordOutput{
		Message:         "快捷记录已创建",
		Button:          button,
		Record:          record,
		SyncedBabyIDs:   syncedBabyIDs,
		SyncedRecordIDs: syncedRecordIDs,
	}, nil
}

func normalizeMCPDate(value string) (string, error) {
	targetDate := strings.TrimSpace(value)
	if targetDate == "" {
		return today().Format("2006-01-02"), nil
	}
	if _, err := parseDate(targetDate); err != nil {
		return "", fmt.Errorf("日期格式无效，需要 YYYY-MM-DD")
	}
	return targetDate, nil
}

func normalizeMCPTimestamp(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nowTimestamp(), nil
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		time.RFC3339,
	} {
		parsed, err := time.ParseInLocation(layout, value, time.Local)
		if err == nil {
			return parsed.In(time.Local).Format("2006-01-02 15:04:05"), nil
		}
	}
	return "", fmt.Errorf("timestamp 格式无效，需要 YYYY-MM-DD HH:MM:SS 或 RFC3339")
}

func nullableFloatPointer(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableIntPointer(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func mcpServiceActor() map[string]any {
	return map[string]any{
		"username": "mcp",
		"nickname": "MCP",
		"role":     "service",
		"status":   "approved",
	}
}
