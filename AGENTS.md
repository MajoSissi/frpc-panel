# frpc-panel — Agent Instructions

frpc 客户端管理面板：Go 后端 + 内嵌 WebUI，管理多分组、多实例 frpc 进程与日志。本文件是需求与架构基线，改选型或结构调整必须同步更新本文件。

## 不可妥协的约束
- 不造轮子：进程/日志/配置解析/编辑器/UI 组件优先用成熟库（见"依赖选型"）。
- frpc 只用官方二进制（`github.com/fatedier/frp` releases），不重新编译或魔改。
- 配置的唯一真源是 TOML；导入 YAML/JSON/INI 必须转换为 TOML，不并存多格式。

## 依赖选型（默认；替换须在此表登记理由）
| 领域 | 选用 |
|---|---|
| HTTP 路由 | `github.com/go-chi/chi/v5` + 标准库 `net/http` |
| TOML / YAML / INI | `github.com/pelletier/go-toml/v2`、`gopkg.in/yaml.v3`、`gopkg.in/ini.v1` |
| 持久化 | SQLite：`modernc.org/sqlite`（纯 Go 无 CGO，利于 Docker） |
| 日志轮转 | `gopkg.in/natefinch/lumberjack.v2` |
| 前端 | Vite + Vue 3 + TypeScript + Pinia，包管理 pnpm |
| 编辑器 | CodeMirror 6：`codemirror` 基础包 + `@codemirror/legacy-modes`（toml/yaml/json/ini 语法高亮）+ `@codemirror/theme-one-dark` + `@codemirror/search`、`@codemirror/commands`；不引入 Monaco |
| UI 风格 | Material Web（`@material/web`）+ Material 3 token；One Dark 暗色主题；图标字体 `material-symbols` 包内嵌（不依赖 CDN） |
| 静态资源 | `//go:embed` 打进单一 Go 二进制 |

## 功能基线
### WebUI
- material design 3 expressive 风格、暗色One Dark 主题配色；左导航菜单 + 右主内容区。
- 表单项只保留标签与控件，禁止在控件旁堆叠多余的参数说明文字。
- 同一动作只保留一个入口按钮，禁止重复功能按钮（如保存按钮同时出现在工具栏和表单里）。
- 分组管理：实例归属分组，分组可增删改与筛选。
- 多实例：并发运行，独立启停/重启，状态（running/stopped/error）实时展示。
- 列表支持搜索，按分组、状态筛选。
- 日志管理：按实例/级别筛选、关键字搜索、跟随滚动、导出；日志轮转，保留天数与单文件大小上限可在设置中调整。

### 配置编辑
- 实例配置直接以 TOML 文本编辑并保存。
- 兼容导入 YAML、JSON、INI，解析后统一转 TOML 输出；非法输入返回带行号的错误。
- 内嵌类 VS Code 轻量编辑器：语法高亮、行号、括号匹配、查找替换；不做 IDE 级功能。

### frpc 二进制管理
- 实例以后端监管进程运行：`frpc -c <config.toml>`，stdout/stderr 收集入日志。
- 按 GOOS/GOARCH 自动下载最新官方 release，校验 sha256 后原子替换到 `bin/`；不提供自动更新。
- 不提供 ADDR 环境变量，仅使用 `PORT`（默认 15656）。

### 数据目录（工作目录下 `data/`；frpc 二进制单独存放于 `bin/`）
- `bin/` 官方二进制（不随 `data/` 持久化）；`data/configs/<id>.toml` 实例配置；`data/logs/<id>/` 日志；`data/panel.db` SQLite。
- 职责分离：SQLite 存分组、实例元信息、设置，以及非 TOML 编辑视图缓存（仅编辑器展示，不参与运行）；TOML 只存 frpc 配置本身。

### 交付与 CI（`.github/workflows`）
- Dockerfile 多阶段：构建 WebUI → Go 二进制（内嵌前端）→ 精简运行镜像。
- 推送 GHCR，镜像名统一小写（`ghcr.io/<owner>/<repo>` 中 owner/repo 转小写），只保留 `latest` 一个 tag，不推版本 tag。
- `main` 分支 push 触发构建；推送 GHCR，只保留 `latest`。
- 认证用 `GITHUB_TOKEN`（`packages: write`），不硬编码凭据。

## 命令（随实现落地，与实际脚本保持一致）
| 任务 | 命令 |
|---|---|
| 后端测试 | `go test ./...` |
| 前端构建 | `pnpm --dir web build` |
| 本地构建镜像 | `docker build -t frpc-panel .` |

## 约定
- 新增依赖先在"依赖选型"表登记。
- 不提交构建产物、二进制、`node_modules`、数据目录；纳入 `.gitignore`。
- 后端 API 变更同步更新前端类型定义。
