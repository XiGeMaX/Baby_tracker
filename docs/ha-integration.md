# Baby Tracker - Home Assistant 集成指南

通过管理面板的 HA 配置向导，4 步即可完成 Home Assistant 集成，在 HA 仪表盘中查看宝宝数据并远程记录。

---

## 快速配置（管理面板向导）

### 步骤 1：生成 API 密钥

1. 登录管理面板，滚动到「Home Assistant 集成」区域
2. 点击「生成」按钮生成 API 密钥
3. 点击「复制」保存密钥

> 密钥用于所有 HA 接口认证，包括传感器读取和快速记录。重新生成后旧密钥立即失效。

### 步骤 2：填写服务地址

填写 Baby Tracker 的局域网 IP 和映射端口，例如 `192.168.1.10:8964`。HA 必须能访问该地址；如果使用反向代理，请填写代理后的主机名和端口。

### 步骤 3：选择需要的实体

按需勾选传感器（只读）和开关（可远程记录）：

- **传感器**：今日奶量概览、今日喂养详情、上次喂养、今日排泄
- **开关**：每个启用的快速记录按钮对应一个 HA 开关

### 步骤 4：生成配置代码

点击「生成配置代码」按钮，根据勾选项自动生成完整 YAML 配置，点击「复制」粘贴到 HA 的 `configuration.yaml` 中，重启或 reload HA 即可生效。

> 建议将 API 密钥存入 HA 的 `secrets.yaml`，使用 `!secret baby_tracker_api_key` 引用，避免明文暴露。

---

## 手动配置

如果不使用向导，可按以下步骤手动配置。

### 认证方式

HA 传感器读取和快速记录接口都需要 API 密钥，通过以下任一方式传递：

| 方式 | 格式 |
|---|---|
| URL 参数 | `?api_key=<YOUR_API_KEY>` |
| HTTP 头 | `Authorization: Bearer <YOUR_API_KEY>` |
| HTTP 头 | `X-API-Key: <YOUR_API_KEY>` |

> 已审批的网页会话也可读取传感器接口，但 Home Assistant 推荐使用独立 API 密钥。按钮写入只接受 API 密钥。

### 多婴儿配置

HA 的所有传感器和按钮接口都支持可选的 `baby_id` 查询参数。省略时继续使用最早创建的婴儿，因此升级前的配置无需修改。

```yaml
resource: "http://<IP>:8964/api/ha/status?baby_id=2"
```

可在 MCP 的 `baby_tracker_list_babies` 工具或网页 `/api/babies` 接口查询婴儿 ID。传感器与按钮响应会在 `attributes.baby_id` 中返回实际作用的婴儿。显式指定不存在的 ID 会返回 `400`，不会静默写入其他婴儿。

### 传感器配置

```yaml
sensor:
  - platform: rest
    name: "宝宝今日奶量"
    resource: "http://<IP>:8964/api/ha/status"
    value_template: "{{ value_json.state }}"
    unit_of_measurement: "ml"
    json_attributes_path: "$.attributes"
    json_attributes:
      - baby_id
      - total_feed_ml
      - feed_count
      - target_ml
      - remaining_ml
      - feed_progress
      - urine_count
      - stool_count
      - last_feed_time
      - estimated_feeds_left
      - per_feed_ml
    headers:
      Authorization: "Bearer <YOUR_API_KEY>"
    scan_interval: 300

  - platform: rest
    name: "宝宝今日排泄"
    resource: "http://<IP>:8964/api/ha/excrete-today"
    value_template: "{{ value_json.state }}"
    json_attributes_path: "$.attributes"
    json_attributes:
      - urine_count
      - stool_count
      - total_count
    headers:
      Authorization: "Bearer <YOUR_API_KEY>"
    scan_interval: 300
```

### 开关配置

每个快速按钮对应一个 REST 开关，打开即记录一次，2 秒后自动回弹关闭：

```yaml
switch:
  - platform: rest
    name: "喂养-母乳30ml"
    resource: "http://<IP>:8964/api/ha/button/1?baby_id=2"
    body_on: '{"state":"on"}'
    body_off: '{"state":"off"}'
    is_on_template: "{{ value_json.state == 'on' }}"
    headers:
      Authorization: "Bearer <YOUR_API_KEY>"
      Content-Type: application/json
    scan_interval: 5
```

**关键说明：**
- `resource` 末尾数字是按钮 ID（从 `/api/ha/buttons` 获取）
- HA 打开开关时 POST 到 `resource` URL 触发记录
- 记录成功后状态保持 `on` 2 秒，自动回弹 `off`
- API 密钥通过 `Authorization: Bearer` 或 `X-API-Key` 请求头传递，也兼容旧的 URL 参数
- `baby_id` 省略时记录到最早创建的婴儿；多婴儿家庭建议在每个资源中显式指定
- 自动重试按钮事件时可使用 `Idempotency-Key`，同一事件的所有重试必须使用同一个 Key

---

## 仪表盘卡片示例

```yaml
type: entities
title: 宝宝喂养
entities:
  - sensor.bao_bao_jin_ri_nai_liang
  - switch.wei_yang_mu_ru30ml
  - switch.wei_yang_pei_fang_nai60ml
  - switch.pai_xie_pai_niao
```

Markdown 卡片：

```yaml
type: markdown
content: |
  ## 🍼 今日喂养
  **奶量**: {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'total_feed_ml') }} / {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'target_ml') }} ml
  **次数**: {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'feed_count') }} 次
  **剩余**: {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'remaining_ml') }} ml ({{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'estimated_feeds_left') }} 次)
  **排尿**: {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'urine_count') }} 次 | **排便**: {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'stool_count') }} 次
  **上次喂养**: {{ state_attr('sensor.bao_bao_jin_ri_nai_liang', 'last_feed_time') or '暂无' }}
```

---

## API 参考

HA 传感器接口统一返回实体结构：

```json
{
  "state": 420,
  "attributes": {
    "unit_of_measurement": "ml",
    "baby_id": 2,
    "feed_count": 6,
    "target_ml": 500,
    "urine_count": 5,
    "stool_count": 2
  }
}
```

HA 配置应使用 `value_json.state` 读取主状态，并通过 `json_attributes_path: "$.attributes"` 读取属性。`date=YYYY-MM-DD` 参数可指定需要查询的日期，`baby_id=<ID>` 可指定婴儿。

### 错误格式与幂等重试

HA 接口错误与其他 REST API 使用相同的错误结构：

```json
{
  "error": {
    "code": "UNAUTHORIZED",
    "message": "未授权，请提供有效的 API 密钥"
  }
}
```

按钮写入支持可选的 `Idempotency-Key` 请求头。自动化在超时或连接中断后重试同一次按钮事件时，应复用同一个 Key；服务端重放已保存的响应并返回 `X-Idempotency-Replayed: true`，不会重复写入记录。相同 Key 携带不同请求内容时返回 `422 IDEMPOTENCY_KEY_REUSED`，前一个请求仍在处理中时返回 `409 IDEMPOTENCY_REQUEST_IN_PROGRESS`。

HA REST 命令通常不需要显式设置该头。若使用 `rest_command`、脚本或自定义集成实现自动重试，应自行生成一次事件 Key 并在所有重试中复用。

### 传感器 API（需要认证）

| 端点 | 方法 | 认证 | 说明 |
|---|---|---|---|
| `/api/ha/status` | GET | **需要** | 指定婴儿的今日概览（奶量、排泄、进度） |
| `/api/ha/feed-today` | GET | **需要** | 指定婴儿的今日喂养详情 |
| `/api/ha/last-feed` | GET | **需要** | 指定婴儿的上次喂养信息 |
| `/api/ha/excrete-today` | GET | **需要** | 指定婴儿的今日排泄详情 |

### 开关 API

| 端点 | 方法 | 认证 | 说明 |
|---|---|---|---|
| `/api/ha/buttons` | GET | **需要** | 获取所有启用按钮列表 |
| `/api/ha/button/<id>` | GET | **需要** | 查询按钮状态（HA 轮询） |
| `/api/ha/button/<id>` | POST | **需要** | 触发记录（HA 开关打开时调用） |
| `/api/ha/button/<id>/press` | POST | **需要** | 触发记录（备用端点） |

### 密钥管理 API（仅管理员）

| 端点 | 方法 | 说明 |
|---|---|---|
| `/api/ha/api-key` | GET | 查看当前 API 密钥 |
| `/api/ha/api-key` | POST | 生成新密钥（旧密钥立即失效） |

### 开关工作流程

```
HA 打开开关 → POST /api/ha/button/<id>
              Authorization: Bearer <KEY>
                ↓
         验证 API 密钥
         ┌─ 无效 → 返回 401 未授权
         └─ 有效 ↓
         创建记录（备注标记 [HA]，源婴儿始终写入）
         若开启同时记录，目标婴儿获得独立副本
         日志记录：用户 HA/<admin>，操作 HA快速记录
         返回 state: "on"、baby_id、record_id
         同步时附带 synced_baby_ids、synced_record_ids
                ↓
         2 秒后状态自动变为 "off"
                ↓
HA 轮询 GET /api/ha/button/<id>
              Authorization: Bearer <KEY>
                ↓
         返回 state: "off"
                ↓
         开关自动回弹关闭
```

---

## 注意事项

1. **API 密钥安全**：密钥等同于操作权限，请勿公开分享。重新生成后旧密钥立即失效，需同步更新 HA 配置
2. **按钮 ID 对应**：管理面板中添加/删除按钮后，按钮 ID 可能变化，需同步更新 HA 配置
3. **扫描间隔**：建议 `scan_interval: 5`，太频繁会增加服务器负担，太慢则开关回弹不及时
4. **网络**：确保 HA 能访问 Baby Tracker 的地址。不要把未配置 HTTPS 和访问控制的服务直接暴露到公网。
5. **时区**：Baby Tracker 容器已设置 `TZ=Asia/Shanghai`，API 返回的时间为北京时间
6. **密钥存储**：建议将 API 密钥存入 HA 的 `secrets.yaml`，避免在配置文件中明文暴露
7. **记录标识**：通过 HA 创建的记录，备注栏自动标记 `[HA]`，操作日志显示 `HA/<管理员昵称>`
8. **婴儿隔离**：不传 `baby_id` 时使用最早创建的婴儿；多婴儿家庭应在资源 URL 中显式传入 `baby_id`
9. **同时记录**：HA 只负责新增记录；网页和 MCP 的后续编辑或删除可按管理页的“同步编辑”和“同步删除”开关联动其他副本
