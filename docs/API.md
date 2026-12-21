# Baby Tracker API 规范

本文档是 Baby Tracker HTTP API 的完整契约，覆盖 `/api/*` REST 接口和 `/mcp` 传输端点。HTML 页面与 `/static/*` 资源不属于业务 API，不在本文档中定义。

## 基本约定

### 地址与编码

- API 路径均相对于应用根地址，例如 `http://127.0.0.1:8964/api/records/today`。
- 使用反向代理子路径时，所有地址增加配置的 `BASE_PATH` 前缀，例如 `/baby-tracker/api/records/today`。
- 带请求体的 `POST`、`PUT`、`PATCH`、`DELETE` 请求必须使用 `Content-Type: application/json`；允许附加参数，例如 `application/json; charset=utf-8`。其他媒体类型返回 `415 UNSUPPORTED_MEDIA_TYPE`。备份恢复是唯一例外，必须使用 `multipart/form-data`。
- 日期使用 `YYYY-MM-DD`，本地时间使用 `YYYY-MM-DD HH:MM:SS`，备份导出时间使用 RFC 3339。
- 普通 JSON 请求体上限为 2 MiB；备份恢复使用 `multipart/form-data`，上限为 64 MiB。超过上限返回 `413 PAYLOAD_TOO_LARGE`。
- API 响应默认设置 `Cache-Control: no-store`，客户端不应缓存业务数据。
- 所有响应都禁止 MIME 类型嗅探、页面嵌入和跨站来源泄露，并默认关闭摄像头、定位与麦克风权限。

### JSON 与分页

- 每个 JSON 请求体必须且只能包含一个 JSON 文档。未知字段、尾随 JSON、无效类型或格式错误的 JSON 返回 `400 INVALID_REQUEST`。
- 布尔字段始终使用 JSON `true` / `false`；旧客户端提交的 `0`、`1`、`"0"`、`"1"` 仍可作为输入兼容值。
- 列表接口使用从 1 开始的 `page` 和 `pageSize`。`page` 默认 `1`，`pageSize` 默认 `50`，最大 `200`。无法安全计算偏移量的超大 `page` 返回 `422 VALIDATION_ERROR`。
- 分页列表统一返回：

```json
{
  "data": [],
  "pagination": {
    "page": 1,
    "pageSize": 50,
    "totalItems": 0,
    "totalPages": 0
  }
}
```

### 幂等写入

创建记录、快速记录、宝宝、快速按钮、成长、疫苗、健康随访、倒数日和 HA 按钮写入支持可选的 `Idempotency-Key` 请求头。

- Key 长度上限为 200 个字符，保留 30 天。
- 相同身份、相同 Key、相同方法、路径和请求体重放原响应，并返回 `X-Idempotency-Replayed: true`。
- 相同 Key 搭配不同请求体返回 `422 IDEMPOTENCY_KEY_REUSED`。
- 第一个请求仍在处理中时，重复请求返回 `409 IDEMPOTENCY_REQUEST_IN_PROGRESS`。
- 未成功的处理会释放 Key，客户端修正请求后可以重试；超过 5 分钟仍停留在处理中状态的记录也允许重新接管。
- 服务端持久化的请求 URI 不会保留 `api_key`、`access_token`、`token`、`password` 或 `secret` 查询参数的原值。
- 客户端应为一次业务意图生成一个 Key，并在超时重试时重复使用同一个 Key。

### 认证总则

除完成登录、注册和登录态探测所需的最小入口外，所有业务读取和写入 API 都必须鉴权。新增 API 默认继承这项规则，不允许通过 GET 方法公开业务数据。

| 认证类型 | 凭据 | 适用接口 |
|---|---|---|
| 网页会话 | HttpOnly Cookie `baby_tracker_session` | 管理页、普通业务 API |
| HA API Key | `Authorization: Bearer <KEY>`、`X-API-Key: <KEY>` 或 `?api_key=<KEY>` | HA 传感器读取与按钮写入 |
| MCP API Key | `Authorization: Bearer <KEY>` | `/mcp` |
| 管理员网页会话 | 角色为 `admin` 且状态为 `approved` 的网页会话 | 用户、备份、密钥和系统配置 |

网页会话由 `POST /api/auth/login` 创建，并在后续同源请求中通过 Cookie 自动携带。状态必须为 `approved`；待审批或已拒绝用户不能访问业务 API。

以下入口不要求已登录：

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/auth/login` | 使用用户名和密码创建会话 |
| POST | `/api/auth/logout` | 清除会话；不要求已有会话 |
| POST | `/api/auth/register` | 注册待审批账户 |
| GET | `/api/auth/me` | 登录态探测；未登录时返回 `{"user": null}` |

`GET /api/auth/me` 是唯一允许匿名读取的 `/api` 端点，且只能返回当前会话身份，不能返回业务数据。`/mcp` 不走网页会话，而是由专用 MCP API Key 鉴权。

管理员尚未初始化管理密码时，除 `POST /api/auth/setup-password` 外的业务请求返回 `403`，响应包含 `password_setup_required: true`。

### 错误格式

所有 JSON 错误使用同一结构：

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "宝宝体重需在 0.5-10 kg 之间"
  }
}
```

| 字段 | 含义 |
|---|---|
| `error.code` | 稳定的机器可读错误码 |
| `error.message` | 可读错误信息 |
| `error.details` | 可选；字段级或上下文信息 |

| 状态码 | 含义 |
|---|---|
| `400` | JSON 格式错误、未知字段、尾随内容或请求结构无效 |
| `401` | 未登录、会话失效，或 HA/MCP 密钥无效 |
| `403` | 已登录但未审批、非管理员，或需先设置管理密码 |
| `404` | 资源或 API 路由不存在 |
| `405` | 路径存在，但请求方法不受支持 |
| `409` | 唯一约束、状态冲突、幂等请求处理中，或已接种项目不能改计划 |
| `413` | JSON 或备份恢复请求体超过大小限制 |
| `415` | 写请求的 `Content-Type` 不受支持 |
| `422` | 路径、查询参数或业务字段违反格式、范围、组合或状态规则，或幂等 Key 被不同请求复用 |
| `429` | 登录或 MCP 请求过于频繁；登录响应包含 `Retry-After` |
| `500` | 服务端或数据库错误 |

成功响应通常直接返回对象；分页列表返回 `data` 和 `pagination`。创建成功一般返回 `201`，更新和删除一般返回 `200`。`/api/*` 下的未知路由和方法错误也使用统一 JSON 错误结构；错误响应不会暴露数据库错误或内部实现细节。

### 兼容性规则

- 当前 API 没有 URL 版本号。后续变更优先增加可选字段，不删除或改变既有字段含义。
- 需要破坏性变更时，必须新增版本化路径，并在同一版本周期内保留旧接口。
- 修改方法、认证方式、状态码、字段类型或必填性时，必须同步更新本文档、`docs/ha-integration.md` 或 `docs/MCP_PERMISSIONS.md`，补充回归测试并记录到 `CHANGELOG.md`。
- 新增读取接口默认要求已审批网页会话或相应专用密钥，不允许隐式公开。

### 宝宝作用域

日常记录、成长、疫苗及计划、健康随访及计划、倒数日均按宝宝隔离。网页请求默认使用签名会话中的当前宝宝，可用查询参数 `baby_id` 显式读取或写入另一个已存在宝宝。按记录 ID 更新或删除时仍会同时校验当前宝宝，不能通过猜测 ID 跨宝宝访问。

- 登录和首次创建会话时，当前宝宝设为最早创建的宝宝。
- `POST /api/babies/{id}/activate` 切换当前网页会话的宝宝，不修改其他用户的会话。
- 会话中的宝宝已被删除或不存在时，下一次业务请求自动回退到最早创建的宝宝。
- HA 和 MCP 新增入口支持可选 `baby_id`；未提供时使用最早创建的宝宝，保持旧调用兼容。
- 快速按钮、奶量设置、农历显示和同时记录配置为全局设置，不按宝宝拆分。

## 认证 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| POST | `/api/auth/login` | 公开 | `username`、`password` | `200`，`message`、`user`、`active_baby_id` |
| POST | `/api/auth/logout` | 公开 | 无 | `200`，`message` |
| POST | `/api/auth/register` | 公开 | `username`、`password`、可选 `nickname` | `201`，`message` |
| GET | `/api/auth/me` | 可选会话 | 无 | `200`，`user` 或 `null` |
| PATCH | `/api/auth/nickname` | 已审批会话 | `nickname` | `200`，`message` |
| PATCH | `/api/auth/preferences` | 已审批会话 | `active_baby_id` | `200`，更新的 `active_baby_id` |
| POST | `/api/auth/setup-password` | 管理员会话 | `password`、`confirm_password` | `200`，`message` |

`PUT /api/auth/nickname` 保留为已弃用兼容别名。

认证用户对象：

```json
{
  "id": 1,
  "username": "admin",
  "nickname": "管理员",
  "role": "admin",
  "status": "approved",
  "is_primary_admin": true,
  "elder_mode": false,
  "elder_ui_scale": 100,
  "elder_text_scale": 100,
  "created_at": "2026-11-01 08:00:00"
}
```

密码长度为 6-128 位。注册用户名长度为 3-64 个字符，昵称最多 64 个字符；管理员修改用户名时保留至少 2 个字符的兼容下限。同一 IP 在 15 分钟内最多发起 5 次注册请求，超出后返回 `429 RATE_LIMITED` 和 `Retry-After`。登录失败按 IP 和“IP + 用户名”分别计数，达到 5 次后对应组合在 15 分钟内返回 `429 RATE_LIMITED`；其他 IP 使用正确密码仍可登录。注册账户默认状态为 `pending`，管理员审批后才能登录业务 API。

## 快速按钮 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/quick-buttons` | 已审批会话 | 可选 `page`、`pageSize` | `200`，分页快速按钮列表 |
| POST | `/api/quick-buttons` | 管理员 | 按钮字段 | `201`，`message`、`id` |
| POST | `/api/quick-buttons/reorder` | 管理员 | `ids: number[]` | `200`，`message` |
| PATCH | `/api/quick-buttons/{id}` | 管理员 | 按钮字段的部分集合 | `200`，`message` |
| DELETE | `/api/quick-buttons/{id}` | 管理员 | 无 | `200`，`message` |
| POST | `/api/quick-record/{id}` | 已审批会话 | 可选 `timestamp`、`date` | `201`，今日摘要、`record_id`，同步时含 `synced_baby_ids`、`synced_record_ids` |

快速按钮对象：

```json
{
  "id": 1,
  "type": "feed",
  "sub_type": "formula",
  "label": "配方奶 60ml",
  "amount": 60,
  "sort_order": 1,
  "is_active": true,
  "food_unit": "",
  "created_at": "2026-11-23 08:00:00"
}
```

新增按钮时 `type`、`sub_type`、`label` 必填；可选 `amount`、`sort_order`、`is_active`、`food_unit`。更新时只处理提交的 `type`、`sub_type`、`label`、`amount`、`sort_order`、`is_active`、`food_unit`。`PUT /api/quick-buttons/{id}` 保留为已弃用兼容别名。普通用户只能看到启用按钮，管理员可看到全部按钮。

记录类型 `type` 固定为 `feed`、`excrete`、`symptom` 或 `supplement`。`sub_type` 是具体业务分类，例如 `formula`、`breast_left`、`urine`、`stool`、`solid_food`。

记录新增联动由当前“一键同时记录”配置控制。源宝宝始终写入；配置的目标宝宝获得带同一 `sync_group_id` 的副本，后续编辑或删除是否联动取决于同步设置。

## 记录 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/records/dates` | 已审批会话 | 可选 `page`、`pageSize` | `200`，分页 `YYYY-MM-DD` 列表 |
| GET | `/api/records/today` | 已审批会话 | 可选 `date`、`baby_id` | `200`，指定日期的摘要 |
| GET | `/api/records/recent` | 已审批会话 | 可选 `baby_id`、`limit`、`offset` | `200`，最近记录分页；`limit` 默认 10、最大 50 |
| GET | `/api/records/{id}` | 已审批会话 | 无 | `200`，记录对象 |
| GET | `/api/records` | 已审批会话 | 可选 `date`、`type`、`page`、`pageSize` | `200`，分页记录列表 |
| POST | `/api/records` | 已审批会话 | 记录字段、可选 `baby_id` 查询参数 | `201`，今日摘要、`record_id`，同步时含 `synced_baby_ids`、`synced_record_ids` |
| PATCH | `/api/records/{id}` | 已审批会话 | 记录字段的部分集合、可选 `_date` | `200`，今日摘要及 `message` |
| DELETE | `/api/records/{id}` | 已审批会话 | 可选查询参数 `date` | `200`，今日摘要及 `message` |

记录对象：

```json
{
  "id": 18,
  "baby_id": 1,
  "user_id": 1,
  "type": "feed",
  "sub_type": "formula",
  "amount": 90,
  "duration": null,
  "color": "",
  "consistency": "",
  "temperature": null,
  "note": "",
  "timestamp": "2026-11-23 09:30:00",
  "food_unit": "",
  "created_at": "2026-11-23 09:30:01"
}
```

创建记录时 `type`、`sub_type` 必填；可选 `amount`、`duration`、`color`、`consistency`、`temperature`、`note`、`timestamp`、`food_unit`、`_date`。`amount` 必须在 0-100000 之间，`duration` 必须在 0-1440 分钟之间，`temperature` 必须在 30-45 摄氏度之间。`timestamp` 必须为 `YYYY-MM-DD HH:MM:SS`，为空时使用服务器当前时间；`_date` 只决定响应中刷新哪一天的摘要，不写入记录。`synced_baby_ids` 是本次获得副本的目标宝宝，`synced_record_ids` 与目标顺序一一对应；未同步时省略这两个字段。

更新记录只修改提交的 `type`、`sub_type`、`amount`、`duration`、`color`、`consistency`、`temperature`、`note`、`timestamp`、`food_unit`。`timestamp` 一旦提交就不能为空。`PUT /api/records/{id}` 保留为已弃用兼容别名，新客户端应使用 `PATCH`。

最近记录分页响应：

```json
{
  "data": [],
  "limit": 10,
  "offset": 0,
  "total": 50,
  "has_more": true
}
```

`GET /api/records/recent` 按 `timestamp DESC, id DESC` 返回当前宝宝的记录。`offset` 为非负整数；`total` 最多为 50，超过 50 条记录时只分页返回前 50 条。首页“最近记录”初始加载 10 条，滚动触底后追加下一批，最多展示 50 条。

今日摘要：

```json
{
  "date": "2026-11-23",
  "total_feed_ml": 420,
  "feed_count": 6,
  "target_ml": 500,
  "remaining_ml": 80,
  "estimated_feeds_per_day": 8,
  "estimated_feeds_left": 2,
  "feed_progress": 0.84,
  "per_feed_ml": 63,
  "urine_count": 5,
  "stool_count": 2,
  "last_feed_time": "2026-11-23 09:30:00",
  "estimate": {
    "daily_target_ml": 500,
    "per_feed_ml": 63,
    "estimated_feeds_per_day": 8,
    "method": "weight",
    "calculation_detail": "日龄7天: 3.5 × 150ml/kg = 525ml/天",
    "coefficients": {}
  },
  "recent_records": [],
  "quick_buttons": [],
  "logged_in": true,
  "is_admin": true
}
```

`recent_records` 仍返回最近 5 条记录，供摘要类客户端使用。`quick_buttons` 返回当前用户可用的启用按钮。

## 宝宝与设置 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/babies` | 已审批会话 | 可选 `page`、`pageSize` | `200`，分页宝宝列表、`active_baby_id` |
| POST | `/api/babies` | 管理员 | 宝宝字段 | `201`，`baby`、`message` |
| PATCH | `/api/babies/{id}` | 管理员 | 宝宝字段的部分集合 | `200`，`baby`、`message` |
| DELETE | `/api/babies/{id}` | 管理员 | 无 | `200`，`active_baby_id`、`message` |
| POST | `/api/babies/{id}/activate` | 已审批会话 | 无 | `200`，`baby`、`active_baby_id`、`message` |
| GET | `/api/baby` | 已审批会话 | 可选 `baby_id` | `200`，宝宝对象；兼容旧接口 |
| PATCH | `/api/baby` | 管理员 | `name`、`gender`、`birth_date`、`weight`、`is_premature`、`color` | `200`，`message`；兼容旧接口 |
| GET | `/api/sync-settings` | 已审批会话 | 无 | `200`，当前源宝宝视角的同时记录配置 |
| PATCH | `/api/sync-settings` | 管理员 | `enabled`、`sync_edits`、`sync_deletes`、`record_types`、`target_baby_ids` 的部分集合 | `200`，规范化后的配置 |
| GET | `/api/settings` | 已审批会话 | 无 | `200`，键值对象；敏感密钥已过滤 |
| PATCH | `/api/settings` | 管理员；已审批用户仅可改 `show_lunar` | 非敏感设置键值对象 | `200`，`message` |
| GET | `/api/milk-estimate` | 已审批会话 | 可选 `baby_id` | `200`，奶量估算对象 |

`PUT /api/babies/{id}`、`PUT /api/baby`、`PUT /api/sync-settings` 和 `PUT /api/settings` 保留为已弃用兼容别名。

宝宝对象：

```json
{
  "id": 1,
  "name": "宝宝",
  "gender": "male",
  "birth_date": "2026-11-01",
  "weight": 3.5,
  "is_premature": false,
  "color": "#00e5a0",
  "created_at": "2026-11-01 08:00:00"
}
```

新增或更新宝宝时缺省值分别为 `name=宝宝`、`gender=male`、`birth_date=当天`、`weight=3`、`is_premature=false`、`color=#00e5a0`。`birth_date` 必须是有效日期，`weight` 必须在 0.5-10 kg 范围内，`color` 必须是 `#RRGGBB` 格式。至少保留一个宝宝，删除最后一个返回 `409`。

当前宝宝的主题色由 `POST /api/babies/{id}/activate` 设置到网页会话。页面首屏和切换完成后会以该颜色覆盖全局 `--c-accent` 系列变量；前端会根据当前亮色或暗色主题自动校正对比度，但 API 保存和返回的是用户原始选择的十六进制颜色。

删除宝宝会在同一事务内清理其日常记录、成长、疫苗及计划、健康随访及计划、倒数日，并从同时记录目标中移除该宝宝。删除当前宝宝时会将会话切换到剩余宝宝；其他用户持有同一失效宝宝 ID 的会话会在下一次请求自动回退到最早创建的宝宝。

`GET /api/babies` 返回示例：

```json
{
  "data": [
    {"id": 1, "name": "宝宝", "gender": "male", "birth_date": "2026-11-01", "weight": 3.5, "is_premature": false, "color": "#00e5a0", "created_at": "2026-11-01 08:00:00"}
  ],
  "babies": [
    {"id": 1, "name": "宝宝", "gender": "male", "birth_date": "2026-11-01", "weight": 3.5, "is_premature": false, "color": "#00e5a0", "created_at": "2026-11-01 08:00:00"}
  ],
  "active_baby_id": 1,
  "pagination": {
    "page": 1,
    "pageSize": 50,
    "totalItems": 1,
    "totalPages": 1
  }
}
```

同时记录配置：

```json
{
  "enabled": true,
  "sync_edits": true,
  "sync_deletes": true,
  "record_types": ["feed", "excrete", "supplement", "symptom", "vaccine"],
  "target_baby_ids": [2, 3]
}
```

- `sync_edits` 控制修改任一同步副本时是否更新整组记录；`sync_deletes` 控制删除任一同步副本时是否删除整组记录。
- `record_types` 仅允许 `feed`、`excrete`、`supplement`、`symptom`、`vaccine`，保存时去重并按固定顺序返回。
- `target_baby_ids` 保存时去重、排序、自动排除当前源宝宝并校验每个目标存在。
- `PATCH /api/sync-settings` 只修改提交的字段；`PUT /api/sync-settings` 继续作为完整配置的兼容别名。
- `enabled=true` 时至少需要一个记录类型和一个有效目标，否则返回 `422 VALIDATION_ERROR`。
- `GET /api/sync-settings` 按当前源宝宝过滤目标；若切换后没有剩余目标，返回 `enabled=false` 和空目标列表，但不会改写已存储配置。
- 新增联动覆盖网页手动记录、快速按钮、网页疫苗记录、HA 和 MCP 的新增入口。`sync_edits` 和 `sync_deletes` 只对建立于同一同步分组内的网页、MCP 记录和疫苗生效；旧记录或独立记录不会按内容猜测关联。

`GET /api/settings` 不返回 `ha_api_key` 和 `mcp_api_key`。设置写入使用显式 allowlist，不接受敏感密钥；MCP 开关与权限必须使用 `/api/mcp/config`，HA 与 MCP 密钥必须使用各自的 `/api/*/api-key` 接口。管理员可更新全部非敏感设置；已审批普通用户只能更新 `show_lunar`，提交管理员专属设置返回 `403`，未知设置键返回 `422 VALIDATION_ERROR`。

`show_lunar` 为全局农历显示设置，值为 `"1"` 或 `"0"`。开启后成长月历、趋势日期选择器和通用表单日期选择器会在公历日期下显示农历日；前端使用浏览器 `Intl.DateTimeFormat('zh-CN-u-ca-chinese')`，不依赖外部服务。

奶量估算对象：

```json
{
  "daily_target_ml": 500,
  "per_feed_ml": 63,
  "estimated_feeds_per_day": 8,
  "method": "weight",
  "calculation_detail": "日龄7天: 3.5 × 150ml/kg = 525ml/天",
  "coefficients": {}
}
```

## 成长与趋势 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/growth-logs` | 已审批会话 | 可选 `baby_id`、`page`、`pageSize` | `200`，分页成长记录 |
| POST | `/api/growth-logs` | 已审批会话 | 成长字段、可选 `baby_id` 查询参数 | `201`，`data`、`message` |
| PATCH | `/api/growth-logs/{id}` | 已审批会话 | 成长字段的部分集合、可选 `baby_id` | `200`，`data`、`message` |
| DELETE | `/api/growth-logs/{id}` | 管理员 | 可选 `baby_id` 查询参数 | `200`，`message` |
| GET | `/api/weight-logs` | 已审批会话 | 同 `/api/growth-logs` | 兼容别名 |
| POST | `/api/weight-logs` | 已审批会话 | 同 `/api/growth-logs` | 兼容别名 |
| PATCH | `/api/weight-logs/{id}` | 已审批会话 | 同 `/api/growth-logs` | 兼容别名 |
| DELETE | `/api/weight-logs/{id}` | 管理员 | 同 `/api/growth-logs` | 兼容别名 |
| GET | `/api/stats/trends` | 已审批会话 | 趋势查询参数 | `200`，趋势对象 |

成长记录对象：

```json
{
  "id": 3,
  "baby_id": 1,
  "weight": 6.2,
  "height": 62.5,
  "recorded_date": "2026-11-23",
  "note": "",
  "created_at": "2026-11-23 10:00:00"
}
```

新增成长记录时，`weight` 与 `height` 至少填写一个，`recorded_date` 必填，`note` 可选。体重范围为 0.1-100 kg，身高范围为 10-250 cm。`PATCH` 只修改提交的字段，并可单独更新备注、日期、体重或身高；更新后仍须至少保留一项身体指标。`PUT /api/growth-logs/{id}` 和 `PUT /api/weight-logs/{id}` 保留为已弃用兼容别名。最新体重只同步回该记录所属宝宝的 `babies.weight`，不会修改其他宝宝。

趋势查询参数：

| 参数 | 默认值 | 范围/取值 | 说明 |
|---|---|---|---|
| `days` | `14` | 1-90 | 喂养、排泄和辅食统计范围 |
| `mode` | `day` | `day`、`month`、`hour` | 聚合粒度 |
| `growth_days` | `days` | 1-1825 | 成长曲线范围，支持 3 年和 5 年 |
| `weight_days` | `growth_days` | 1-1825 | 旧参数，作为 `growth_days` 的兼容回退 |
| `date` | 空 | `YYYY-MM-DD` | `mode=hour` 时指定统计日期；无效时使用当前范围 |

趋势响应包含 `daily`、`feed_hours`、`feed_hours_by_day`、`food_by_unit`、`growth`、`weights`、`growth_days`、`weight_days`、`target_ml`、`days` 和 `mode`。`growth` 与 `weights` 当前返回同一组成长记录，后者用于兼容旧前端。

## 疫苗、健康随访与倒数日 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/vaccines/schedule` | 已审批会话 | 可选 `baby_id` | `200`，计划与概览 |
| POST | `/api/vaccines/records` | 已审批会话 | `vaccine_name`、`dose_index`、`vaccinated_date`、可选 `note`、可选 `baby_id` | `201`，`message`、`record_id`、`data`，同步时含 `synced_baby_ids`、`synced_record_ids` |
| DELETE | `/api/vaccines/records` | 已审批会话 | 查询参数 `vaccine_name`、`dose_index`；无 JSON 体 | `200`，`message` |
| PATCH | `/api/vaccines/plans` | 已审批会话 | `vaccine_name`、`dose_index`、`custom_due_date` | `200`，`message` |
| DELETE | `/api/vaccines/plans` | 已审批会话 | 查询参数 `vaccine_name`、`dose_index`；无 JSON 体 | `200`，`message` |
| POST | `/api/vaccines/custom-plans` | 已审批会话 | `vaccine_name`、`doses[]` | `201`，`message` |
| DELETE | `/api/vaccines/custom-plans` | 已审批会话 | 查询参数 `vaccine_name`、`dose_index`；无 JSON 体 | `200`，`message` |
| GET | `/api/vaccines/dates` | 已审批会话 | 无 | `200`，`vaccinated`、`overdue`、`upcoming` 日期数组 |
| GET | `/api/vaccines/day-records` | 已审批会话 | 可选 `date` | `200`，`vaccinated`、`planned` 数组 |
| GET | `/api/health-followups/schedule` | 已审批会话 | 可选 `baby_id` | `200`，计划与概览 |
| POST | `/api/health-followups/records` | 已审批会话 | `label`、可选 `completed_date`、`note` | `201`，`message`、`data` |
| DELETE | `/api/health-followups/records` | 已审批会话 | 查询参数 `label`；无 JSON 体 | `200`，`message` |
| PATCH | `/api/health-followups/plans` | 已审批会话 | `label`、`custom_due_date` | `200`，`message` |
| GET | `/api/health-followups/dates` | 已审批会话 | 无 | `200`，`completed`、`upcoming`、`overdue` 日期数组 |
| GET | `/api/health-followups/day-records` | 已审批会话 | 可选 `date` | `200`，`completed`、`planned` 数组 |
| GET | `/api/countdowns` | 已审批会话 | 可选 `page`、`pageSize` | `200`，分页倒数日列表 |
| POST | `/api/countdowns` | 已审批会话 | `title`、`target_date`、可选 `note` | `201`，`message` |
| PATCH | `/api/countdowns/{id}` | 已审批会话 | `title`、`target_date`、可选 `note` | `200`，`message` |
| DELETE | `/api/countdowns/{id}` | 已审批会话 | 无 | `200`，`message` |

旧路径 `/api/vaccine/*` 和 `/api/health/*` 继续作为已弃用兼容别名。新客户端应使用资源型 `/api/vaccines/*` 和 `/api/health-followups/*` 路径。删除记录、计划和自定义计划时参数放在查询字符串中，不再要求 JSON 请求体。`PUT /api/countdowns/{id}` 保留为已弃用兼容别名。

自定义疫苗计划请求示例：

```json
{
  "vaccine_name": "自定义疫苗",
  "doses": [
    {
      "dose_index": 1,
      "due_date": "2026-12-01",
      "note": "第一剂"
    }
  ]
}
```

`doses[].dose_index` 必须在 1-100 之间且同一请求内不能重复；`due_date` 必须为有效日期。`due_date` 等于当天时写入已完成记录，否则写入自定义计划。

疫苗计划项包含 `name`、`short`、`age_months`、`dose_index`、`note`、`due_date`、`default_due_date`、`status`、`vaccinated_date`、`note_text`、`is_custom`。`status` 为 `done`、`overdue` 或 `upcoming`。健康随访项包含对应的 `label`、`age_months`、`premature_only`、`location`、日期、状态和备注字段。

所有疫苗、健康随访和倒数日读取、写入、更新与删除均受当前宝宝或显式 `baby_id` 约束。按疫苗名称/剂次或记录 ID 操作时，不能命中其他宝宝的数据。

倒数日对象：

```json
{
  "id": 1,
  "title": "满月",
  "target_date": "2026-12-01",
  "note": "",
  "created_at": "2026-11-23 10:00:00",
  "days_left": 8
}
```

## 用户与运维 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/users` | 管理员 | 可选 `page`、`pageSize` | `200`，分页用户摘要 |
| PATCH | `/api/users/{id}` | 管理员；`role` 仅主管理员 | `status`、`username`、`password`、`role`、`elder_mode`、`elder_ui_scale`、`elder_text_scale` 的任意组合 | `200`，`message`、`username`、角色和长辈模式字段 |
| DELETE | `/api/users/{id}` | 管理员 | 无 | `200`，`message`；不能删除管理员 |
| PATCH | `/api/users/{id}/password` | 管理员 | `password` | `200`，`message`、`username` |
| PATCH | `/api/users/{id}/username` | 管理员 | `username` | `200`，`message`、`username` |
| GET | `/api/audit-logs` | 管理员 | 可选 `page`、`pageSize` | `200`，分页审计日志 |
| GET | `/api/export/csv` | 管理员 | 无 | `200`，UTF-8 BOM CSV 附件 |
| GET | `/api/backup/export` | 管理员 | 无 | `200`，JSON 备份附件 |
| POST | `/api/backup/restore` | 管理员 | `multipart/form-data` 字段 `file` | `200`，`message`、`counts` |
| POST | `/api/data/clear` | 管理员 | 可选查询参数 `date`，或 JSON 字段 `date` / `_date` | `200`，指定日期摘要及 `message` |
| GET | `/api/stats` | 已审批会话 | 无 | `200`，统计对象 |

用户摘要包含 `id`、`username`、`nickname`、`role`、`status`、`is_primary_admin`、`elder_mode`、`elder_ui_scale`、`elder_text_scale`、`created_at`。`is_primary_admin` 仅用于标识首个管理员；只有主管理员可以提交 `role: "admin"` 或 `role: "user"`，主管理员不能被降级、停用或删除。普通管理员可以重置自己的密码和普通成员的密码，但不能重置其他管理员的密码；主管理员可以重置任一用户的密码。管理员账号必须保持 `approved`。`POST /api/users/{id}/approve`、`POST /api/users/{id}/reject`、`PUT /api/users/{id}/password` 和 `PUT /api/users/{id}/username` 保留为已弃用兼容别名。

所有管理员都可为任一成员配置长辈模式。`elder_ui_scale` 范围为 100-140，`elder_text_scale` 范围为 100-200，表示百分比；默认均为 100。设置按成员账号保存，在该成员后续加载页面时生效。网页提供 110/125、120/150 和 130/180 三组预设，也可独立调整两个比例。

用户密码重置会递增该用户的会话版本，使此前签发的所有网页会话失效。管理员重置自己的密码时会收到包含新会话版本的 Cookie，当前浏览器可继续使用；其他旧 Cookie 必须重新登录。操作不存在的用户返回 `404 NOT_FOUND`。

统计对象覆盖全部宝宝：

```json
{
  "total_records": 120,
  "total_feeds": 80,
  "total_ml": 6400,
  "tracked_days": 14,
  "pending_users": 1
}
```

CSV 导出的列包含 `ID`、`宝宝`、`类型`、`子类型`、量、时长、颜色、性状、体温、备注和时间，并覆盖全部宝宝的记录。以 `=`、`+`、`-`、`@` 或控制空白开头的文本单元格会前置单引号，避免被表格软件当作公式执行。

备份结构：

```json
{
  "version": 6,
  "exported_at": "2026-11-23T10:00:00.123456+08:00",
  "tables": {
    "records": {
      "columns": ["id", "baby_id", "sync_group_id", "user_id", "type", "sub_type"],
      "rows": []
    }
  }
}
```

备份版本 6 包含 `babies`、`records`、`settings`、`users`、`quick_buttons`、`weight_logs`、`vaccine_records`、`vaccine_plan_overrides`、`vaccine_plan_deleted`、`vaccine_custom_plans`、`health_followup_records`、`health_followup_overrides`、`countdown_events`，其中 `babies` 包含 `color`，`users` 包含 `session_version`、`is_primary_admin` 和长辈模式字段，记录和疫苗表包含 `sync_group_id`，全部宝宝业务表都带有 `baby_id`。恢复后的数据必须至少保留一个宝宝和一个已批准管理员，所有宝宝业务行的 `baby_id` 必须引用已存在的宝宝。未知表、未知列、重复列、无效主题色、引用不一致或任何插入错误都会使整次恢复失败并回滚。

恢复版本 1 或 2 备份时，缺少 `baby_id` 列或值的记录会映射到备份中最早创建的宝宝；缺少 `color` 列的宝宝使用默认主题色。恢复版本 3 或更早备份时，缺少 `session_version` 的用户会获得新的失效版本，恢复操作会刷新当前管理员 Cookie，其他旧网页会话必须重新登录。旧备份缺少主管理员或长辈模式列时会补上唯一主管理员和默认显示值。备份没有宝宝表时回退到当前数据库最早创建的宝宝。版本高于 6 的备份会被拒绝。

`POST /api/data/clear` 只清除记录表，但会覆盖全部宝宝；不清除用户、设置、成长、疫苗、健康随访和倒数日数据。

## MCP 控制面 API

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/mcp/config` | 管理员 | 无 | `200`，MCP 配置对象 |
| PATCH | `/api/mcp/config` | 管理员 | `enabled`、`permission_level`、`acknowledge_full_access` | `200`，配置对象及 `message` |
| GET | `/api/mcp/api-key` | 管理员 | 无 | `200`，`api_key` |
| POST | `/api/mcp/api-key` | 管理员 | 无 | `200`，新的 `api_key` |
| POST/GET/DELETE | `/mcp` | MCP API Key | MCP Streamable HTTP 请求 | MCP 协议响应 |

MCP 配置对象：

```json
{
  "enabled": true,
  "available": true,
  "endpoint": "/mcp",
  "permission_level": "basic",
  "permission_label": "基础",
  "permission_summary": "只读最近 30 天的记录、成长数据和宝宝资料",
  "recent_data_days": 30,
  "full_access_warning": "完全权限允许 MCP 读取全部历史数据并修改业务配置，启用前请先备份数据。",
  "message": "MCP 服务已开启"
}
```

`permission_level` 为 `basic`、`advanced` 或 `full`。从其他档位切换到 `full` 时必须同时提交 `acknowledge_full_access: true`。`POST /api/mcp/api-key` 会轮换密钥并立即使旧密钥失效。`PUT /api/mcp/config` 保留为已弃用兼容别名。

`/mcp` 只接受 `Authorization: Bearer <MCP_API_KEY>`，不使用网页 Cookie、HA API Key 或 URL 查询参数。工具、权限边界和请求示例见 [MCP 功能与权限说明](MCP_PERMISSIONS.md)。

## Home Assistant API

HA 读取接口同样必须鉴权，可使用有效 HA API Key 或已审批网页会话。HA 写入接口只接受有效 HA API Key；即使携带管理员网页会话，也不能替代按钮写入密钥。

| 方法 | 路径 | 认证 | 请求 | 成功响应 |
|---|---|---|---|---|
| GET | `/api/ha/api-key` | 管理员会话 | 无 | `200`，`api_key` |
| POST | `/api/ha/api-key` | 管理员会话 | 无 | `200`，新的 `api_key` |
| GET | `/api/ha/status` | HA Key 或已审批会话 | 可选 `date`、`baby_id` | `200`，传感器实体 |
| GET | `/api/ha/feed-today` | HA Key 或已审批会话 | 可选 `date`、`baby_id` | `200`，传感器实体 |
| GET | `/api/ha/last-feed` | HA Key 或已审批会话 | 可选 `baby_id` | `200`，传感器实体 |
| GET | `/api/ha/excrete-today` | HA Key 或已审批会话 | 可选 `date`、`baby_id` | `200`，传感器实体 |
| GET | `/api/ha/buttons` | HA Key 或已审批会话 | 无 | `200`，HA 按钮数组 |
| GET | `/api/ha/button/{id}` | HA Key 或已审批会话 | 无 | `200`，HA 实体；按钮不存在时为 `404` |
| POST | `/api/ha/button/{id}` | HA Key | 可选 `baby_id` 查询参数，无或任意 JSON | `200`，按钮实体、`record_id`，同步时含 `synced_baby_ids`、`synced_record_ids` |
| POST | `/api/ha/button/{id}/press` | HA Key | 可选 `baby_id` 查询参数，无或任意 JSON | 同按钮触发接口 |

HA 密钥可放在 `Authorization: Bearer <KEY>`、`X-API-Key: <KEY>` 或 `?api_key=<KEY>`。推荐使用请求头，避免 Key 出现在代理日志和浏览器历史中。

HA 新增入口未提供 `baby_id` 时使用最早创建的宝宝。显式传入不存在的 ID 返回 `400`；指定存在的 ID 后，状态读取和按钮写入都只操作该宝宝。传感器和按钮响应的 `attributes.baby_id` 指明实际作用域。`date` 参数必须是 `YYYY-MM-DD`，无效日期返回 `422 VALIDATION_ERROR`。

HA 错误响应与其他 REST API 一样使用统一 `error.code` / `error.message` 结构。按钮写入支持 `Idempotency-Key`；HA 在超时重试时应复用同一个 Key，避免同一开关事件写入多条记录。成功实体继续保留 `state` / `attributes` 结构，以兼容 Home Assistant REST 传感器和开关模板。

传感器实体统一格式：

```json
{
  "state": 420,
  "attributes": {
    "unit_of_measurement": "ml",
    "friendly_name": "今日奶量",
    "baby_id": 1,
    "date": "2026-11-23",
    "total_feed_ml": 420,
    "feed_count": 6,
    "target_ml": 500,
    "remaining_ml": 80,
    "feed_progress": 0.84,
    "progress_percent": 84,
    "urine_count": 5,
    "stool_count": 2,
    "last_feed_time": "2026-11-23 09:30:00"
  }
}
```

HA 按钮对象：

```json
{
  "id": 1,
  "label": "配方奶 60ml",
  "type": "feed",
  "sub_type": "formula",
  "amount": 60,
  "icon": "mdi:bottle-soda",
  "state": "off"
}
```

按钮触发成功后返回 `state: "on"`、`baby_id` 和 `record_id`，2 秒后状态恢复为 `off`。HA 创建的记录备注为 `[HA]`。发生同时记录时，响应额外返回 `synced_baby_ids` 和 `synced_record_ids`。完整配置示例见 [Home Assistant 集成指南](ha-integration.md)。
