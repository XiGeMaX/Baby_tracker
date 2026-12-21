<div align="center">

# Baby Tracker

**宝宝喂养、排泄和成长数据记录系统**

自托管部署，数据保存在本机 SQLite 数据库中，支持手机浏览器、PWA、Home Assistant 和 MCP。

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Docker](https://img.shields.io/badge/GHCR-baby__tracker-2496ED?logo=docker&logoColor=white)](https://github.com/XiGeMaX/Baby_tracker/pkgs/container/baby_tracker)
[![License](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE)

</div>

## 项目简介

Baby Tracker 面向家庭自托管场景，覆盖喂养、排泄、体重、疫苗、健康随访和倒数日等记录，并支持同一家庭独立管理多个宝宝。服务端使用 Go 原生二进制，数据存储使用 SQLite，前端为服务端模板和原生 JavaScript，所有前端依赖均随仓库提供，不依赖公网 CDN。

全新数据库首次启动会创建管理员：

- 用户名：`admin`
- 初始密码：随机生成，并仅在首次初始化时写入启动日志

请在首次启动日志中查找 `initial administrator created`，使用其中的一次性密码登录并立即设置新密码。从仍使用公开 `admin123` 的旧数据库升级时，服务也会自动轮换该密码，并在日志中记录新的 `public default administrator password automatically rotated` 条目。自动化部署可通过 `BABY_TRACKER_ADMIN_PASSWORD` 提供确定的初始化密码；该变量只在全新数据库初始化或轮换旧公开默认密码时生效。正式部署前还应设置随机的 `SECRET_KEY`。

## 功能

- 总览：今日奶量目标、喂养次数、尿便次数、上次喂养和快捷记录。
- 多宝宝：所有页面可切换当前宝宝，日常记录、成长、疫苗、随访和倒数日按宝宝隔离。
- 宝宝主题色：新增或编辑宝宝时可选择预设色或自定义颜色，切换宝宝后全局强调色同步变化。
- 同时记录：管理员可选择喂养、排泄、补充、症状和疫苗，新增时同步到指定目标宝宝；可独立开启同步编辑和同步删除。
- 趋势：体重、每日喂养量、辅食、排尿排便和时段分布。
- 成长：2026 版疫苗规划、健康随访、自定义日程和倒数日。
- 日历偏好：日期选择器展开后可直接开关农历，月历和日期选择器显示双行日期。
- 家庭共享：用户注册、管理员审批、由主管理员进行多管理员提权/降级、密码管理，以及按成员开启的三档可调长辈模式。
- 数据管理：CSV 导出、JSON 备份恢复、操作日志和统计。
- Home Assistant：传感器、快速记录开关和独立 API Key。
- MCP：默认关闭，由管理员启用，使用独立 API Key 鉴权。
- PWA：可安装到手机主屏幕，支持亮色、暗色和减少动态效果偏好。

## 界面预览

| 总览 | 趋势 |
| --- | --- |
| ![总览](docs/screenshots/dashboard.jpg) | ![趋势](docs/screenshots/trends.jpg) |

| 成长 | 历史 |
| --- | --- |
| ![成长](docs/screenshots/growth.jpg) | ![历史](screenshots/history.png) |

## Docker 部署

仓库未内置 `docker-compose.yml`，请在部署目录中创建：

```yaml
services:
  baby-tracker:
    container_name: baby_tracker
    image: ghcr.io/xigemax/baby_tracker:latest
    ports:
      - "8964:5000"
    volumes:
      - ./data:/var/lib/baby-tracker
    environment:
      TZ: Asia/Shanghai
      SECRET_KEY: "please-change-this-secret-key"
    restart: unless-stopped
```

启动：

```bash
docker compose up -d
docker logs baby_tracker 2>&1 | grep "initial administrator created"
```

浏览器访问 `http://<服务器地址>:8964`。容器内仍监听 `0.0.0.0:5000` 以便端口映射；宿主机源码运行默认只监听回环地址。若直接使用源码构建镜像：

```bash
docker build -t baby-tracker .
docker run -d --name baby-tracker -p 8964:5000 \
  -e SECRET_KEY="please-change-this-secret-key" \
  -v "$PWD/data:/var/lib/baby-tracker" \
  baby-tracker
```

从旧版镜像升级且仍使用 `./data:/app/data` 挂载时无需修改 compose。镜像会优先识别旧目录中的 `baby.db`，修正挂载目录权限后再以非 root 用户启动。如果同时发现两个都已有业务数据的数据库，服务会停止并提示使用 `BABY_TRACKER_DATA_DIR` 明确选择，避免覆盖或误建管理员。

## Go 本地运行

要求 Go 1.26.11 或兼容的新版本。

```bash
make setup
make start
```

默认访问 `http://127.0.0.1:8964`，且 `make start` 默认只监听本机回环地址。需要让局域网设备访问时可显式使用 `make start LISTEN_ADDRESS=0.0.0.0:8964`。`make start` 会下载并校验 Go 模块，构建到 `.build/baby-tracker`，然后在后台启动服务。首次运行会自动创建 `data/baby.db`、管理员和会话密钥；管理员一次性密码记录在启动日志中，因此本机测试不需要预先设置 `SECRET_KEY`。

常用管理命令：

```bash
make status
make logs
make stop
```

需要在前台查看完整输出时使用 `make run`。修改监听地址时使用 `make start LISTEN_ADDRESS=127.0.0.1:5001`，修改数据目录时使用 `make start DATA_DIR=/path/to/data`。

构建二进制：

```bash
make build
.build/baby-tracker serve
```

## 配置

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `SECRET_KEY` | 自动生成并保存到数据目录 | 会话签名密钥，生产环境建议显式设置随机值 |
| `BABY_TRACKER_DATA_DIR` | `./data` | SQLite 和运行时数据目录 |
| `BABY_TRACKER_LEGACY_DATA_DIR` | 镜像内为 `/app/data` | 旧版 Docker 数据目录；仅在新目录没有可恢复数据时作为兼容路径 |
| `BABY_TRACKER_WEB_DIR` | `.` | 包含 `templates/` 和 `static/` 的目录 |
| `BABY_TRACKER_LISTEN_ADDRESS` | `127.0.0.1:5000` | HTTP 监听地址；Docker 镜像内覆盖为 `0.0.0.0:5000` |
| `BABY_TRACKER_ADMIN_PASSWORD` | 随机生成 | 全新数据库初始化或轮换旧 `admin123` 时使用的管理员密码 |
| `PORT` | 未设置 | `BABY_TRACKER_LISTEN_ADDRESS` 未设置时可用于平台部署 |
| `BABY_TRACKER_BASE_PATH` | 空 | 反向代理子路径，例如 `/baby-tracker` |
| `TZ` | 系统时区 | 记录时间和日期统计使用的时区 |

如果未提供 `SECRET_KEY`，服务会在数据目录写入权限为 `0600` 的 `secret_key` 文件，保证重启后会话仍然有效。

## 数据与备份

- 数据库文件：`data/baby.db`
- SQLite 运行时还可能生成 `baby.db-wal` 和 `baby.db-shm`
- 推荐使用管理页的 JSON 备份和恢复功能
- 直接复制数据库前应先停止服务，并一并复制 WAL 文件
- 备份文件包含用户密码哈希和业务数据，应妥善保管

备份版本 6 包含所有宝宝、主题色、用户会话版本、主管理员与长辈模式配置、同步分组及其带 `baby_id` 的业务数据。恢复旧版备份时，没有宝宝归属的数据会迁移到最早创建的宝宝，缺少主题色的宝宝使用默认绿色，缺少会话版本的用户会获得新的失效版本，缺失主管理员或长辈模式列时会补上唯一主管理员和默认长辈模式，旧备份中的记录默认不建立同步分组。管理页恢复时会先校验数据表、列名和行数据；任何插入错误都会回滚整次恢复，不会返回部分恢复成功。CSV 导出包含宝宝列并覆盖全部宝宝，并对以公式前缀开头的文本单元格做防误解析处理。

## API

完整 REST、Home Assistant 和 MCP 传输端点契约见 [API 规范](docs/API.md)。所有 `/api/*` 错误均返回统一 JSON；未知路由为 `404`，路径存在但方法不受支持为 `405`，超出请求体限制为 `413`，写请求 Content-Type 错误为 `415`。除登录态探测 `GET /api/auth/me` 外，所有业务读取接口都要求鉴权。当前宝宝保存在签名会话中；HA 和 MCP 新增入口支持可选 `baby_id`，省略时使用最早创建的宝宝。

## Home Assistant

管理界面可生成传感器、开关和 API Key 配置。完整说明见 [Home Assistant 集成指南](docs/ha-integration.md)。

```yaml
sensor:
  - platform: rest
    name: "宝宝今日奶量"
    resource: "http://<IP>:8964/api/ha/status?baby_id=1"
    value_template: "{{ value_json.state }}"
    unit_of_measurement: "ml"
    json_attributes_path: "$.attributes"
    json_attributes:
      - baby_id
      - total_feed_ml
      - target_ml
      - feed_count
      - last_feed_time
    headers:
      Authorization: "Bearer <API_KEY>"
```

HA 传感器读取和快速记录接口都需要鉴权，支持 `Authorization: Bearer <API_KEY>`、`X-API-Key: <API_KEY>`，并保留 `?api_key=` 兼容参数。多宝宝家庭可在任一 HA 资源中增加 `baby_id`。HA 只创建记录，因此会遵循同时记录的新增配置；编辑和删除联动需要在 Baby Tracker 网页或 MCP 中执行。完整接口契约见 [API 规范](docs/API.md)。

## MCP

MCP 默认关闭。管理员在“管理 > 管理配置”中启用并生成独立 API Key 后，端点位于：

```text
http://<服务器地址>:<端口>/mcp
```

请求使用 Streamable HTTP，并通过 Bearer 密钥鉴权：

```http
Authorization: Bearer <MCP_API_KEY>
```

管理页提供三档 MCP 权限：

- **基础**：只读最近 30 天的育儿数据。
- **进阶**：读取最近 30 天数据，并新增日常、成长、疫苗和健康随访记录。
- **完全**：读取全部历史数据，并执行全部业务数据和管理配置操作。

切换到“完全”时会显示风险提示和完整数据备份提示，并要求管理员确认后才会保存。完整的工具清单、数据边界和安全说明见 [MCP 功能与权限说明](docs/MCP_PERMISSIONS.md)。

`baby_tracker_list_babies` 可列出全部宝宝和默认宝宝 ID；其他宝宝相关工具支持可选 `baby_id`。MCP 新增记录同样支持同时记录，并通过 `synced_baby_ids`、`synced_record_ids` 返回目标副本；完全权限下的记录和疫苗编辑、删除会遵循同步编辑与同步删除开关。

## 测试

```bash
make test
```

脚本会执行格式检查、`go vet`、单元测试、竞态检测和 JavaScript 语法检查。也可以直接运行：

```bash
go mod verify
go test ./...
go test -race ./...
go vet ./...
```

运行完整检查还需要 Node.js 18 或兼容的新版本。`make smoke` 会额外构建并启动临时实例，验证登录页、静态资源和初始管理员流程。

## 项目结构

```text
.
├── cmd/baby-tracker/        Go 服务入口
├── internal/app/            HTTP、鉴权、数据库和业务逻辑
├── templates/               页面模板
├── static/                  样式、脚本、图标和本地 vendor 资源
├── docs/                    API、HA、MCP 和计划表文档
├── screenshots/             历史界面截图
├── scripts/test.sh          本地检查脚本
├── Makefile                 Go 本机部署、依赖、测试和进程管理命令
├── Dockerfile               多阶段 Go 镜像
├── go.mod / go.sum          Go 依赖
└── data/                    运行时数据，不提交到 Git
```

## 许可证

本项目使用 [GNU GPL v3](LICENSE)。
