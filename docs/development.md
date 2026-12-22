# FLANKER 开发指南

当前工程具备 M0–M2 基础能力：Wails 桌面壳、SQLite 本地事实层、Todo/标签领域与能力网关、事件同步与提醒调度。产品范围与整体架构边界以根目录 `README.md` 和 `AGENTS.md` 为准；本文记录本地环境、启动链路、模块边界与验证方式。

## 环境要求

- Go 1.27 或更高版本
- Wails CLI v2.17.4
- Node.js 24.15 或更高版本（LTS）与 npm 11 或更高版本
- 对应平台的 Wails 桌面构建依赖

安装或升级 Wails CLI：

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4
export PATH="$(go env GOPATH)/bin:$PATH"
wails version
```

Linux 构建环境使用 Ubuntu 22.04 时安装：

```sh
sudo apt-get update
sudo apt-get install --no-install-recommends -y libgtk-3-dev libwebkit2gtk-4.0-dev
```

## 初始化

在仓库根目录执行：

```sh
make setup
```

该命令下载 Go 模块，并按锁文件安装前端与 OpenAPI 校验工具依赖。

## 运行与构建

```sh
# 启动 Wails 开发模式，支持前端热更新
make dev

# 生成前端绑定并构建可打包桌面应用
make build

# 构建前端资源后直接运行 Go 入口
make frontend-build
go run ./cmd/flanker
```

根目录 `main.go` 是 Wails CLI 构建所需的最小入口，`cmd/flanker/main.go` 提供同等的独立可执行入口，两者复用 `internal/desktop`。

`frontend/wailsjs/` 是 Wails 自动生成的绑定目录。修改绑定到前端的 Go 方法或模型后，运行 `make build` 重新生成并提交生成结果。前端只通过 `frontend/src/workbench/wailsClient.ts` 对应的稳定客户端接口访问 Wails，不在组件中直接调用生成方法。

## 启动与数据流程

桌面应用按以下顺序组合本地核心：

1. `internal/config` 解析 `FLANKER_DATA_DIR` 与 `FLANKER_LOG_LEVEL`，并将数据目录收紧为仅当前用户可访问（`0700`）。
2. `internal/storage/sqlite` 打开数据库（新建文件权限为 `0600`，启用 WAL、外键与 FTS5），并执行编译进二进制的版本化迁移。迁移按版本排序、校验 SHA-256 并在单个写事务中执行；CRLF 会规范化为 LF 后再计算校验和。
3. `internal/identity` 幂等创建或加载默认 Workspace、本地用户与 Owner 成员关系，返回桌面本地 `Principal`。
4. `internal/todo` 提供 Todo、标签与链接用例；`internal/capability` 和 `internal/gateway` 统一处理 Scope、Actor、幂等、版本冲突、审计与能力发现。
5. `internal/core` 启动 Outbox Dispatcher 与 Reminder Scheduler，将提醒和领域事件合并为事件批次并持久化消费游标。
6. `internal/desktop` 的 Wails `App` 提供 `Invoke`/`Cancel` 桥接并发出 `flanker:events`；前端 `WailsWorkbenchClient` 负责会话连接、请求取消、幂等键、代际隔离和事件同步/确认。没有事件订阅者时不会注册 Wails 事件订阅、执行事件同步或缓存事件，首个订阅者会触发从持久化消费游标开始的同步。

SQLite 连接、迁移和写入均通过 `internal/storage/sqlite` 的 `DB` 协调，领域模块不直接访问数据库。`workspace_id` 隔离与复合外键约束由存储层执行，跨 Workspace 资源统一表现为 `not_found`。

## 检查

```sh
make check
```

`make check` 依次执行：

1. `gofmt` 格式检查
2. `go vet ./...`
3. `go test ./...`
4. 技能同步脚本自测
5. 前端 `oxlint`
6. 前端 TypeScript 类型检查
7. 前端 Vitest 测试
8. 前端生产构建
9. OpenAPI 3.1 契约校验

也可以单独运行：

```sh
make fmt
make fmt-check
make vet
make test
make skills-test
make frontend-lint
make frontend-typecheck
make frontend-test
make frontend-build
make openapi-lint
```

Go 测试位于各包下的 `*_test.go`；SQLite 集成测试使用临时数据库或隔离的 `:memory:` 实例。前端测试位于 `frontend/src/**/*.test.ts` 与 `frontend/src/**/*.test.tsx`，使用 Vitest 和 jsdom；Wails 客户端测试通过注入 `WailsBridge` 验证重试、取消、代际隔离与事件游标同步。OpenAPI 契约位于 `api/openapi/flanker.yaml`，由 Redocly CLI 按 `redocly.yaml` 校验。

`scripts/sync-skills.sh` 维护 `.skills/` 与 `.claude/skills`、`.agents/skills` 符号链接；`--fetch` 按白名单整体替换上游技能目录，同时保护项目自有的 `flanker-design`。`scripts/test-sync-skills.sh` 使用临时目录验证删除文件不会残留。

## 运行时配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `FLANKER_DATA_DIR` | 用户配置目录下的 `flanker` | 本地数据目录，覆盖值会规范化为绝对路径 |
| `FLANKER_LOG_LEVEL` | `info` | 结构化 JSON 日志级别：`debug`、`info`、`warn` 或 `error` |

默认数据目录由 `os.UserConfigDir()` 推导：macOS 为 `~/Library/Application Support/flanker`，Windows 为 `%AppData%\flanker`，Linux 为 `$XDG_CONFIG_HOME/flanker` 或 `~/.config/flanker`。启动时以仅当前用户可访问的权限创建或收紧该目录。日志以 JSON 写入标准错误输出。

## 目录边界

```text
main.go / cmd/flanker/   Wails 入口与独立可执行入口
internal/config/         环境配置、数据目录解析与权限收紧
internal/platform/       ULID、Revision、时间与稳定错误类型
internal/identity/       默认 Workspace、用户、成员与 Principal
internal/outbox/         Outbox 事件模型与稳定 topic
internal/todo/           Todo、标签、链接领域用例与能力描述
internal/storage/sqlite/ SQLite 连接、事务、迁移与各模块 Repository
internal/capability/     能力描述、Schema、Scope 与注册表
internal/gateway/        能力网关、幂等、审计、授权与事件同步
internal/eventstream/    事件合并、批次类型与 Outbox Dispatcher
internal/reminder/       提醒投影与定时扫描
internal/core/           核心组合、生命周期与事件/提醒 worker
internal/desktop/        Wails App、Invoke/Cancel 桥接与事件转发
internal/webui/          嵌入二进制的生产前端资源
frontend/src/workbench/  稳定客户端接口、Wails 适配器、事件、错误与 ID 工具
frontend/                React + TypeScript 前端、测试与生成绑定
api/openapi/             REST 契约
scripts/                 技能同步脚本及自测
```

## 持续集成

`.github/workflows/ci.yml` 在提交和合并请求上执行：

- Ubuntu Go 格式、静态检查与单元/集成测试
- Windows 纯 Go 内部包测试（`CGO_ENABLED=0 go test ./internal/...`）
- 前端 lint、类型检查、Vitest 与生产构建
- macOS Wails 桌面构建，并在构建后检查 `frontend/wailsjs/` 无生成漂移
- macOS 技能同步脚本语法、目录替换测试与符号链接校验
- OpenAPI 3.1 契约校验

CI 不连接真实用户数据目录，也不提交任何 `docs/drafts/` 草稿文件。
