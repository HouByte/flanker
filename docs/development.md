# Flanker 开发指南

当前工程具备 Wails 桌面壳、SQLite 本地事实层、Todo/标签领域与能力网关、事件同步与提醒调度、独立运行的 REST/SSE 与 MCP 传输层，以及备份恢复、WebView 烟测和发布打包命令。产品范围与整体架构边界以根目录 `README.md` 和 `AGENTS.md` 为准；本文记录本地环境、启动链路、模块边界与验证方式。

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

## 分支与提交

每个逻辑改动从最新 `main` 建立 `<type>/<slug>` 分支；`type` 使用 `feat`、`fix`、`docs`、`ci`、`chore` 或 `release`，`slug` 使用小写 kebab-case。一个分支或 PR 只处理一个逻辑改动。提交使用英文 Conventional Commits（祈使句、标题不超过 72 字符、无结尾句号），不写阶段编号或无关过程说明。

提交前运行本地门禁；涉及桌面打包、发布脚本或生成绑定时，再运行对应构建或发布校验：

```sh
make check
```

合入前先将分支 rebase 到最新 `main` 并清理过程性提交：

```sh
git switch <branch>
git rebase main
git switch main
git merge --ff-only <branch>
```

本地未推送阶段使用快进合入。远端启用分支保护后通过 pull request 合入，只使用 GitHub 的 Rebase and merge；禁用 merge commit 和 squash merge，合入后自动删除分支。`main` 分支保护要求 CI 全部通过，并禁止 force-push、删除和直接推送。除非用户明确要求，不推送远端。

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

# 启动独立 HTTP/MCP 服务（需要先设置 FLANKER_API_KEY）
make server

# 独立服务真实进程冒烟
make smoke-server

# 可选真实 WKWebView/WebView2 交互烟测
make webview-smoke

# 完整本机发布门禁
make release-check
```

根目录 `main.go` 是 Wails CLI 构建所需的最小入口，`cmd/flanker/main.go` 提供同等的独立可执行入口，两者复用 `internal/desktop`。

`frontend/wailsjs/` 是 Wails 自动生成的绑定目录。修改绑定到前端的 Go 方法或模型后，运行 `make build` 重新生成并提交生成结果。前端只通过 `frontend/src/workbench/wailsClient.ts` 对应的稳定客户端接口访问 Wails，不在组件中直接调用生成方法。Todo 网站链接通过 `WorkbenchClient.openExternalURL` 调用 Wails `BrowserOpenURL`，由系统默认浏览器打开，组件不直接访问运行时绑定。

本地数据库备份命令为 `cmd/flanker-backup`，支持 `create`、`verify` 和 `restore`。恢复前必须停止桌面端和独立服务，完整操作与回滚规则见 [backup-restore.md](backup-restore.md)。

## 独立服务、REST 与 MCP

`cmd/flanker-server` 提供可独立运行的 HTTP 进程，组合顺序为：配置加载 → SQLite 迁移与本地 Owner 引导 → 能力网关与 Todo 服务 → Reminder Scheduler / Outbox Dispatcher → HTTP 路由 → 优雅关闭。Wails 桌面端仍使用同一 `internal/core`，行为不变。

启动独立服务：

```sh
export FLANKER_API_KEY="$(openssl rand -hex 32)"
export FLANKER_SERVER_ADDR="127.0.0.1:8720"
export FLANKER_API_SCOPES="workspace.read,workspace.todo.read,workspace.todo.write,workspace.todo.complete,workspace.tag.read,workspace.tag.write"
export FLANKER_ALLOWED_ORIGINS="http://localhost:5173,http://127.0.0.1:5173"
make server
```

`FLANKER_API_KEY` 必填；服务只在进程内保存其 SHA-256 哈希，不写日志或错误响应。`FLANKER_API_SCOPES` 省略时授予全部已定义 Workspace Scope；每个路由仍按最小 Scope 检查。`FLANKER_ALLOWED_ORIGINS` 是精确来源白名单，不接受通配符；同源请求始终允许，未配置时仅允许同源访问。

独立服务接口根为 `/flanker/api/v1`，所有请求都要求严格 `X-API-Key: <key>`；`Authorization`、Bearer、Basic 和查询参数中的凭据都不会生效，缺失或无效返回 `401`，Scope 不足返回 `403`，跨 Workspace 或不存在资源统一返回 `404`。业务错误使用 RFC 9457 `application/problem+json`，包含稳定 `code`、`request_id`、字段错误和必要的 `current_revision`；内部错误不返回 SQL、路径或堆栈。

REST 覆盖：

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/session` | API Key 绑定的 Workspace、用户、角色和有效 Scope |
| `GET, POST` | `/workspaces/{workspace_id}/todos` | 游标分页筛选/搜索与 Todo 创建 |
| `GET` | `/workspaces/{workspace_id}/todos/events` | Todo 变更 SSE 流 |
| `GET, PATCH, DELETE` | `/workspaces/{workspace_id}/todos/{todo_id}` | Todo 读取、部分更新与软删除 |
| `POST` | `/workspaces/{workspace_id}/todos/{todo_id}/reopen` | 重新打开 Todo |
| `GET, PUT` | `/workspaces/{workspace_id}/todos/{todo_id}/tags` | 读取或替换 Todo 标签集合 |
| `DELETE` | `/workspaces/{workspace_id}/todos/{todo_id}/tags/{tag_id}` | 解除 Todo 与标签关联 |
| `GET` | `/workspaces/{workspace_id}/todos/{todo_id}/links` | 读取通用关联 |
| `GET, POST` | `/workspaces/{workspace_id}/todos/{todo_id}/activities` | 读取或追加用户活动 |
| `GET, POST` | `/workspaces/{workspace_id}/tags` | 标签搜索与幂等 Ensure |
| `PATCH, DELETE` | `/workspaces/{workspace_id}/tags/{tag_id}` | 标签重命名与删除 |
| `POST` | `/workspaces/{workspace_id}/tag-merges` | 合并标签并返回受影响 Todo |

所有 Workspace 资源（Todo、标签及其动作）都必须显式携带 `/flanker/api/v1/workspaces/{workspace_id}/...`；`/session` 是唯一平台路径。旧的 `/flanker/api/v1/todos/...`、`/tags/...` 与 `/tag-merges` 不再注册并返回 `404`。列表查询只接受 OpenAPI 声明的参数；重复查询参数使用 `status=open&status=doing`、`tags_all=a&tags_all=b` 形式。显式 `limit` 必须在 `1..200` 范围内，未知参数、未知 JSON 字段、重复标量参数、错误媒体类型和超过 1 MiB 的请求体均会被拒绝。Todo 创建严格区分字段缺失与 `null`：`note`、`next_action`、`acceptance_criteria`、`status_reason` 允许 `null`，其余非空的声明字段拒绝 `null`。写操作使用乐观锁：单项修改/删除与动作 POST 要求规范强 `If-Match: "rev-[1-9][0-9]*"`，缺失返回 `428`，非规范或格式错误返回 `400`，版本过期返回 `412` 与 `current_revision`。创建 Todo 与追加活动必须携带 `Idempotency-Key`，其他支持幂等的写入可携带；同键同请求重放原响应，同键不同请求返回 `409`。创建成功返回 `201` 与 Workspace 内 `Location`，单项响应返回 `ETag`。`todo.update` 在 `status` 为 `done` 或 `canceled` 时额外要求 `workspace.todo.complete`，该条件 Scope 同时出现在能力发现、MCP 描述和 OpenAPI `x-conditional-scopes` 中。

独立服务为慢速请求设置 `ReadTimeout`（5 秒）与 `ReadHeaderTimeout`（5 秒），`WriteTimeout` 保持未设置，以便 SSE 长响应不被截断；正常关闭仍受 10 秒 `Shutdown` 上限约束。

### SSE 事件流

`GET /flanker/api/v1/workspaces/{workspace_id}/todos/events` 从持久化 Outbox 读取事件，不查询领域表。每个事件包含：

```text
id: <per-Workspace committed outbox sequence>
event: todo.updated
data: {"id":"...","workspace_id":"...","sequence":42,"topic":"todo.updated","aggregate_type":"todo","aggregate_id":"...","payload":{...},"occurred_at_ms":...}
```

每个 Workspace 的 Outbox 事件在自己的 `(workspace_id, sequence)` 序列中从 1 单调递增，不共享全局 SQLite `rowid`。首次连接不带 `Last-Event-ID` 时从当前已提交序列开始，不重放历史事件。断线重连携带 `Last-Event-ID` 时，服务验证该序列属于当前 Workspace，并仅发送严格更大的序列，避免重放缺口。流使用 `text/event-stream`、周期注释保活、请求取消退出和有界批量读取，不建立无界内存队列。支持事件主题见 `api/openapi/flanker.yaml` 的 `x-sse-event-types`。

### MCP Server

完整启动、客户端连接、工具调用、资源读取与排障步骤见 [mcp.md](mcp.md)。

MCP 使用官方 Go SDK 的 Streamable HTTP 传输，入口固定为 `/flanker/mcp`。服务支持 SDK 当前协议版本（包括 `2026-07-28` 新协议与 `2025-11-25`、`2025-06-18`、`2025-03-26` 等初始化协商），并保持本地 Host 防护；CORS 由同一 HTTP 层按来源白名单处理。

MCP 会话同样要求 `X-API-Key` 认证，API Key 解析出的 Principal、Workspace 与 Scope 只存在服务端上下文。每个 API Key 绑定一个 Workspace，不同 Workspace 使用不同 Key；MCP 工具参数和资源 URI 不携带 `workspace_id`，Workspace 由认证 Grant 自动确定。桌面端设置中的「MCP 服务」开关默认关闭；开启后由 `internal/desktop` 启动本机服务，并跟随主窗口停止，独立服务使用 `FLANKER_API_KEY`。`getServer` 按服务端 Grant 指纹创建会话，SDK 会话劫持保护也绑定该指纹；客户端不能提交 Scope。CORS 响应显式暴露 `Mcp-Session-Id`，允许浏览器客户端读取并在后续请求复用会话。MCP 调用保留认证用户与 Workspace 权限，但领域 Actor 固定为 `mcp_client`。服务端从 MCP 初始化握手的 `clientInfo` 提取可读客户端名称，并与 Grant 的稳定非秘密 SHA-256 指纹组合成 Actor ID；`todo_create` 的来源字段由服务端强制写入 `source_type=mcp` 与同一身份，工具参数不接受 `source_type` 或 `source_id`。MCP 可创建、重命名、合并和删除标签，也可在创建 Todo 时自动建标签，并通过 `todo_replace_tags` 替换 Todo 的标签集合。界面仅展示 Codex、Claude Code 等可读名称，不展示指纹；客户端名称为握手自报，不是强身份认证。拥有 `workspace.todo.complete` 的 MCP 客户端可以完成或重新打开 Todo。工具只接受工具 Schema 声明的字段：

| MCP 工具 | 对应能力 | 必需 Scope | 幂等 |
|---|---|---|---|
| `todo_search` | `todo.list` | `workspace.todo.read` | 无 |
| `todo_read` | `todo.get` | `workspace.todo.read` | 无 |
| `todo_create` | `todo.create` | `workspace.todo.write` | 必需；`tag_names` 仅可引用已有标签，MCP 不新增标签 |
| `todo_update` | `todo.update` | `workspace.todo.write` | 可选 |
| `todo_complete` | `todo.complete` | `workspace.todo.complete` | 可选 |
| `todo_reopen` | `todo.reopen` | `workspace.todo.complete` | 可选 |
| `todo_list_tags` | `todo.search_tags` | `workspace.tag.read` | 无 |
| `todo_add_activity` | `todo.add_activity` | `workspace.todo.write` | 必需 |
| `todo_create_tag` | `todo.create_tag` | `workspace.tag.write` | 可选 |
| `todo_rename_tag` | `todo.rename_tag` | `workspace.tag.write` | 可选 |
| `todo_merge_tags` | `todo.merge_tags` | `workspace.tag.write` | 可选 |
| `todo_delete_tag` | `todo.delete_tag` | `workspace.tag.write` | 可选 |
| `todo_replace_tags` | `todo.replace_tags` | `workspace.todo.write` | 可选 |
| `todo_link` | `todo.link` | `workspace.todo.write` | 必需；网站链接使用 `target_type=url` 与 `http(s)` URL |
| `todo_unlink` | `todo.unlink` | `workspace.todo.write` | 可选 |

工具成功结果同时提供 JSON `content` 与 `structuredContent`；错误使用 `isError: true` 返回稳定 `code`、`message`、`field`、`current_revision`、`errors`，不暴露内部错误。工具发现结果在 `_meta["io.flanker/descriptor"]` 中附带对应能力描述、必需与条件 Scope、幂等要求、允许 Actor、事件和输出 Schema。

本机桌面端设置由 `internal/settings` 统一管理：功能定义以注册表形式维护，开关和当前 Workspace 的 API Key 保存到 `FLANKER_DATA_DIR/settings.json`（Unix `0600`）。`settings.get`、`settings.set_feature_enabled`、`settings.rotate_feature_key` 只允许本地用户 Actor 调用；开关变更由 `internal/desktop` 的运行时启动或停止对应功能，主窗口关闭时统一停止。后续本地功能复用同一运行接口和设置行，不新增专用控制路径。API Key 只通过 Wails 本地设置响应返回，不写入审计、幂等表或 MCP/REST 响应。

稳定资源模板为：

```text
flanker://todos
flanker://todos/{todo_id}
```

资源读取通过能力网关执行。MCP 资源订阅使用 SDK 支持的 `resources/subscribe` 与 `2026-07-28` `subscriptions/listen`；后台通知 worker 只读 Outbox 的新事件，并向对应 Workspace 内订阅了集合或 Todo 项的会话发送 `notifications/resources/updated`。通知游标按 Workspace 在内存中从会话建立时的最新提交序列开始，客户端不支持订阅时工具查询仍完整可用。

使用 MCP Inspector CLI 做发现与调用冒烟：

```sh
export FLANKER_MCP_URL="http://127.0.0.1:8720/flanker/mcp"
export FLANKER_API_KEY="<copied desktop API key>"
./scripts/mcp-inspect.sh list
./scripts/mcp-inspect.sh call todo_search \
  --tool-arg limit=10
```

脚本等价于：

```sh
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "X-API-Key: $FLANKER_API_KEY" \
  --method tools/list
```

## OpenAPI 契约与生成客户端

`api/openapi/flanker.yaml` 是公共 REST 的 OpenAPI 3.1 事实来源，包含请求/响应信封、RFC 9457、游标分页、重复过滤参数、ETag/If-Match、幂等、SSE、Scope 扩展和全部 DTO。示例请求/响应位于 `api/examples/`。

```sh
# 重新生成前端类型
make openapi-generate

# 校验契约并检查路由、Scope、幂等和生成类型是否漂移
make openapi-lint
make openapi-check
```

生成输出为 `frontend/src/generated/flanker.d.ts`，类型化 REST 客户端构造器位于 `frontend/src/generated/client.ts`，使用 `openapi-fetch` 消费生成路径类型，不手写重复 DTO。`scripts/check-openapi-contract.mjs` 校验 OpenAPI 路径/方法与实现契约清单一致、每个操作具有唯一 `operationId` 与 `x-required-scopes`，并确认创建 Todo 与追加活动强制要求幂等键。

## 启动与数据流程

桌面应用按以下顺序组合本地核心：

1. `internal/config` 解析 `FLANKER_DATA_DIR` 与 `FLANKER_LOG_LEVEL`；Unix 上将数据目录收紧为 `0700`，Windows 依赖用户配置目录继承的每用户 ACL 并输出边界提示。
2. `internal/storage/sqlite` 打开数据库（Unix 新建文件权限为 `0600`，Windows 依赖目录 ACL；启用 WAL、外键与 FTS5），并执行编译进二进制的版本化迁移。迁移按版本排序、校验 SHA-256 并在单个写事务中执行；CRLF 会规范化为 LF 后再计算校验和。
3. `internal/identity` 幂等创建或加载默认 Workspace、本地用户与 Owner 成员关系，返回桌面本地 `Principal`。
4. `internal/todo` 提供 Todo、标签与链接用例；`internal/capability` 和 `internal/gateway` 统一处理 Scope、Actor、幂等、版本冲突、审计与能力发现。
5. `internal/core` 启动 Outbox Dispatcher 与 Reminder Scheduler，将提醒和领域事件合并为事件批次并持久化消费游标。
6. `internal/desktop` 的 Wails `App` 提供 `Invoke`/`Cancel` 桥接并发出 `flanker:events`；前端 `WailsWorkbenchClient` 负责会话连接、请求取消、幂等键、代际隔离和事件同步/确认。没有事件订阅者时不会注册 Wails 事件订阅、执行事件同步或缓存事件，首个订阅者会触发从持久化消费游标开始的同步。

SQLite 连接、迁移和写入均通过 `internal/storage/sqlite` 的 `DB` 协调，领域模块不直接访问数据库。`workspace_id` 隔离与复合外键约束由存储层执行，跨 Workspace 资源统一表现为 `not_found`。

## 备份与恢复

`cmd/flanker-backup` 调用 `internal/backup` 的 Go API：

```sh
go run ./cmd/flanker-backup create --data-dir "$FLANKER_DATA_DIR"
go run ./cmd/flanker-backup verify /path/to/backup.flanker-backup
go run ./cmd/flanker-backup restore --data-dir "$FLANKER_DATA_DIR" /path/to/backup.flanker-backup
```

备份通过 passive WAL checkpoint 与 `VACUUM INTO` 生成一致性 SQLite 快照，并封装为带 SHA-256 和 schema 元数据的 `.flanker-backup` 文件，Unix 上权限为 `0600`（Windows 依赖私有目录 ACL）。`verify` 在临时副本上执行与恢复相同的迁移、schema/列/索引/外键检查、FTS 重建和提醒投影重建。恢复会在私有暂存目录中校验、保存回滚目录、写入 0600 恢复 journal 后再原子替换；失败或崩溃后 `Core.Open`/`Restore` 入口优先恢复旧数据。恢复必须离线执行，桌面端和独立服务不得运行。详细格式、失败处理和演练步骤见 [backup-restore.md](backup-restore.md)。

## WebView 烟测

WebView 烟测是显式 opt-in 的 Wails 应用内脚本：

```sh
make webview-smoke
```

脚本只在 `FLANKER_WEBVIEW_SMOKE=1` 时注入；它使用临时 `FLANKER_DATA_DIR` 与临时 WebView profile，通过真实 WKWebView/WebView2 执行平台壳与品牌显隐、分栏图标与 Windows 窗口控件存在性、中文输入组合保护、Quick Create、真实标签筛选、pointer/drag/selection 事件链、快捷键、全局导航与设置分类栏收起持久化、窄屏设置栏/模态框/命令面板 `Esc`、滚动和 390px 缩放无水平溢出的检查，并在结束或失败时恢复原 localStorage 偏好。Go 侧要求 22 项必需检查全部存在且为 true；watchdog 在 OnStartup 启动，脚本有外部超时和临时 profile/data 清理。测试细节、CI 诊断与人工烟测清单见 [webview-smoke.md](webview-smoke.md)。

## 发布与安全

```sh
make package-server   # 独立服务多平台产物 + 当前主机服务冒烟
make package-macos    # macOS Wails app（仅 macOS）
make package-windows  # Windows Wails app（仅原生 Windows）
make release-check    # 检查、race、服务冒烟、主机打包与真实 WebView 烟测
```

发布脚本位于 `scripts/package-release.sh`，默认拒绝任何不干净的 Git 工作区；产物写入 `dist/`（不提交），包括二进制/应用、`RELEASE.json`、逐目标及根 `SHA256SUMS`，macOS 在可用时生成 `.zip`。`scripts/verify-release-artifacts.mjs` 校验每个文件哈希与版本/commit；`scripts/check-secrets.sh` 与 `internal/releasecheck` 扫描仓库、未跟踪未忽略文件、生成文件、日志、错误响应和备份中的原始测试 API Key/幂等键；`scripts/smoke-server.sh` 扫描临时服务目录中的全部文件（含 `server.stdout`）并 fail-closed。完整发布流程与 CI 任务见 [release.md](release.md)；存储权限、认证、备份和日志边界见 [security-operations.md](security-operations.md)。

## 检查

```sh
make check
```

`make check` 依次执行：

1. `gofmt` 格式检查
2. `go vet ./...`
3. `go test ./...`（含备份恢复、迁移、并发竞争、三端一致性、releasecheck 和恢复测试）
4. 技能同步脚本自测
5. 仓库秘密扫描（`scripts/check-secrets.sh`，覆盖未跟踪未忽略文件并 fail-closed）
6. 发布脚本测试（工作区清洁门禁、未跟踪秘密扫描、`dist/SHA256SUMS` 与 `RELEASE.json` 校验器）
7. 前端 `oxlint`
8. 前端 TypeScript 类型检查
9. 前端 Vitest 测试（含 IME composition guard、键盘 Todo 流程、390px CSS 与架构边界）
10. 前端生产构建
11. OpenAPI 3.1 契约校验
12. OpenAPI 路径/Scope 一致性、幂等契约与生成客户端漂移检查

也可以单独运行：

```sh
make fmt
make fmt-check
make vet
make test
make race
make skills-test
make secret-scan
make release-scripts-test
make smoke-server
make webview-smoke
make release-check
make package-server
make package-macos
make package-windows
make frontend-lint
make frontend-typecheck
make frontend-test
make frontend-build
make openapi-lint
make openapi-generate
make openapi-check
```

Go 测试位于各包下的 `*_test.go`；SQLite 集成测试使用临时数据库或不共享的 `:memory:` 实例。`internal/backup` 覆盖在线快照、损坏/陌生/较新备份拒绝、旧 schema 迁移恢复、回滚和投影重建；`internal/httpapi` 覆盖 REST/MCP/Wails 并发竞争、三端生命周期一致性和跨 Workspace 隔离；`internal/releasecheck` 覆盖敏感值不写入日志、响应、备份和生成文档/配置。前端测试位于 `frontend/src/**/*.test.ts` 与 `frontend/src/**/*.test.tsx`，使用 Vitest 和 jsdom；除 Wails 客户端重试、取消、代际隔离与事件游标外，还覆盖 IME composition guard、键盘 Todo 流程、缩到 390px 的布局约束、focus-visible、reduced-motion 与组件不直接访问 `window.go`。OpenAPI 契约位于 `api/openapi/flanker.yaml`，由 Redocly CLI 按 `redocly.yaml` 校验。

`scripts/sync-skills.sh` 维护 `.skills/` 与 `.claude/skills`、`.agents/skills` 符号链接；`--fetch` 按白名单整体替换上游技能目录，同时保护项目自有的 `flanker-design`。`scripts/test-sync-skills.sh` 使用临时目录验证删除文件不会残留。

## 运行时配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `FLANKER_DATA_DIR` | 用户配置目录下的 `flanker` | 本地数据目录，覆盖值会规范化为绝对路径 |
| `FLANKER_LOG_LEVEL` | `info` | 结构化 JSON 日志级别：`debug`、`info`、`warn` 或 `error` |
| `FLANKER_API_KEY` | 独立服务必填 | 静态 API Key；通过 `X-API-Key` 发送，仅保存哈希 |
| `FLANKER_API_SCOPES` | 全部已定义 Scope | 逗号或空白分隔的 API Key Scope，未知 Scope 会使启动失败 |
| `FLANKER_SERVER_ADDR` | `127.0.0.1:8720` | 独立 HTTP/MCP 服务监听地址 |
| `FLANKER_ALLOWED_ORIGINS` | 空 | 逗号分隔的精确浏览器来源白名单，禁止通配符和路径 |
| `FLANKER_WEBVIEW_SMOKE` | 未设置 | 仅设为 `1` 时启用临时数据目录的 WebView 烟测 |
| `FLANKER_WEBVIEW_SMOKE_TIMEOUT` | `90` 秒 | WebView 烟测超时，支持秒整数或 Go 时间长度 |

默认数据目录由 `os.UserConfigDir()` 推导：macOS 为 `~/Library/Application Support/flanker`，Windows 为 `%AppData%\flanker`，Linux 为 `$XDG_CONFIG_HOME/flanker` 或 `~/.config/flanker`。Unix 启动时收紧目录为 `0700`、数据库/备份为 `0600`；Windows 依赖用户配置目录继承的每用户 ACL，自定义目录必须位于用户私有位置（Windows 会输出提示，不设置额外 NTFS DACL）。日志以 JSON 写入标准错误输出。

## 目录边界

```text
main.go / cmd/flanker/   Wails 入口与独立可执行入口
cmd/flanker-server/      独立 REST/SSE/MCP 服务入口
cmd/flanker-backup/      数据库备份、校验和离线恢复 CLI
internal/backup/         一致性快照容器、校验、迁移恢复与回滚
internal/config/         环境配置、数据目录解析与权限收紧
internal/auth/           API Key 哈希存储、Workspace 绑定、Grant 与 Scope 解析
internal/serverconfig/   独立服务地址、API Key、Scope 与 CORS 来源配置
internal/httpapi/        REST 路由、严格 JSON/查询解析、Problem Details、CORS 与 SSE
internal/mcpserver/      MCP SDK Streamable HTTP、工具、资源、订阅与资源通知 worker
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
internal/desktop/        Wails App、本地 MCP 运行时、Invoke/Cancel 桥接、事件转发与 WebView 烟测
internal/settings/       通用本地功能设置、API Key 持久化与设置能力定义
internal/releasecheck/   发布秘密扫描与敏感值边界集成测试
internal/webui/          嵌入二进制的生产前端资源
frontend/src/workbench/  稳定客户端接口、Wails 适配器、事件、错误与 ID 工具
frontend/                React + TypeScript 前端、测试与生成绑定
api/openapi/             REST OpenAPI 3.1 契约
api/examples/            REST、Problem、SSE 与 MCP 请求/响应示例
frontend/src/generated/  OpenAPI 生成的 TypeScript 类型与类型化 REST 客户端
docs/                    开发、备份恢复、发布、WebView 烟测与运行安全文档
scripts/                 技能同步、MCP Inspector、秘密扫描、服务烟测与发布打包脚本
```

## 持续集成

`.github/workflows/ci.yml` 只在 `pull_request` 上执行；同一分支的旧运行会被新提交取消。以下六个 job 是 `main` 的必需检查：

- `Go (Linux)`：格式、静态检查、单元/集成测试、race、秘密扫描、发布脚本/产物校验器测试、脚本语法与独立服务冒烟
- `Go (Windows)`：纯 Go 内部包、`cmd/flanker-server` 与 `cmd/flanker-backup` 测试（`CGO_ENABLED=0`）
- `Frontend`：lint、类型检查、Vitest（含 IME、键盘流程、390px、焦点、reduced-motion）与生产构建
- `Desktop macOS`：原生 Wails 桌面构建、清洁工作区门禁、绑定漂移检查、dist/SHA256SUMS 与 RELEASE.json 校验、从 dist app 运行 WKWebView 真实烟测与产物上传
- `Desktop Windows`：原生 Wails 桌面构建、清洁工作区门禁、绑定漂移检查、dist/SHA256SUMS 与 RELEASE.json 校验、从 dist exe 运行 WebView2 真实烟测与产物上传
- `OpenAPI`：3.1 契约校验与生成客户端漂移检查；macOS 技能同步脚本语法、目录替换测试与符号链接校验在 `Desktop macOS` 中执行

CI 不连接真实用户数据目录，也不提交任何 `docs/drafts/` 草稿文件。
