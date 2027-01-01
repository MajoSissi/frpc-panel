# frpc-panel

frpc 客户端管理面板：Go 后端 + 内嵌 WebUI，管理多分组、多实例 frpc 进程与日志。

## 功能

- **实例管理**：多实例并发运行，独立启停/重启；状态（运行中/已停止/错误）与隧道状态实时展示。
- **分组管理**：分组增删改，实例筛选（分组 / 状态 / 关键字）。
- **配置编辑**：CodeMirror 6 编辑器直接编辑 TOML；支持导入 YAML / JSON / INI 并转换为 TOML，非法输入返回带行号的错误；保存时用 `frpc verify` 做语义校验。
- **日志管理**：按实例/级别筛选、关键字搜索、实时跟随（SSE）、导出、清空；lumberjack 轮转，保留天数与单文件大小可在设置中调整。
- **frpc 二进制管理**：按 GOOS/GOARCH 下载最新官方 release，sha256 校验后原子替换到 `bin/`，与 `data/` 分离。
- **WebUI**：Material Design 3 风格、One Dark 暗色主题，左导航 + 主内容区。

## 快速开始

```bash
# 开发：后端（默认 :15656）
go run .

# 前端开发（代理 /api 到 :15656）
pnpm --dir web install
pnpm --dir web dev
```

## 配置

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `PORT` | `15656` | 监听端口 |

工作目录下的目录结构：

- `data/`：持久化数据，包含 `configs/<id>.toml` 配置、`logs/<id>/` 日志、`panel.db` SQLite。
- `bin/`：frpc 官方二进制（自动下载；Docker 镜像已在构建时预置当前平台二进制，容器重建后无需联网即可启动自启动实例），与数据目录分离；容器中无需持久化映射。

## 构建

```bash
pnpm --dir web build      # 构建 WebUI 到 web/dist
go build -o frpc-panel .  # 内嵌前端编译单一二进制
docker build -t frpc-panel .
```

## Docker Compose

```yaml
services:
  frpc-panel:
    image: ghcr.io/majosissi/frpc-panel:latest
    container_name: frpc-panel
    restart: always
    network_mode: host
    environment:
      - TZ=Asia/Shanghai
      - PORT=15656
    volumes:
      - ./data:/app/data
```

> 也可以将 `image` 替换为本地构建的 `frpc-panel`，在项目根目录执行 `docker build -t frpc-panel .` 后使用。

## 测试

```bash
go test ./...
```

## CI

`.github/workflows/build.yml`：`main` 分支 push 触发构建并推送 `ghcr.io/<owner>/<repo>:latest`。
