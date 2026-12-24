# MCP 接入与使用

Flanker 在本机提供一个轻量 MCP Server，默认关闭。外部 MCP Client 使用 Streamable HTTP 连接 `/flanker/mcp`，通过单个 API Key 放在 `X-API-Key` 请求头认证。一个 Key 绑定一个 Workspace；不需要换取 Token，不需要 Basic Auth 或 Bearer，也不需要获取或传递 `workspace_id`。

## 1. 在设置中启用

1. 打开 Flanker 主窗口，点击左下角账户菜单中的「设置」。
2. 进入「常规」，打开「MCP 服务」开关。
3. 开启后服务跟随主窗口运行：主窗口启动时自动启动，关闭时自动停止；下次启动会恢复上次开关状态。
4. 设置页会显示服务地址和默认掩码的 API Key。服务地址输入框内只集成一个复制图标；API Key 输入框内集成显示/隐藏、复制和重置三个图标，悬停时显示功能提示。另有「复制接入提示词」主按钮，只携带连接信息，可直接交给 AI 客户端。重置后旧 Key 立即失效。

本地 MCP 服务固定监听 `127.0.0.1:8720`，不暴露到局域网。若端口被占用，开关不会假装启用，设置页会显示启动失败。首版只预置一个 Workspace，当前只管理该 Workspace 的 Key；内部存储已经按 Workspace 隔离，后续多 Workspace 使用不同 Key。

## 2. 连接 MCP Client

| 配置项 | 值 |
|---|---|
| Transport | Streamable HTTP |
| URL | `http://127.0.0.1:8720/flanker/mcp` |
| HTTP Header | `X-API-Key: <设置页中的 API Key>` |
| stdio | 不支持，不要配置启动命令 |
| Workspace | 由 API Key 自动绑定，不配置也不传 `workspace_id` |

不同客户端的配置文件字段不同，按客户端对 Streamable HTTP MCP Server 的字段填写上述地址和请求头即可。也可以直接复制设置页中的「接入提示词」交给 AI 客户端完成配置；需要手动填写客户端时，再单独复制服务地址或 API Key。连接后，客户端会收到服务端使用说明，并可通过工具描述、输入 Schema 和资源模板发现用法。服务支持 MCP SDK 当前协议协商，包括 `2026-07-28`、`2025-11-25`、`2025-06-18` 和 `2025-03-26`。

## 3. 发现并验证工具

可以从设置页复制 API Key，再用项目脚本做本地验证：

```sh
export FLANKER_MCP_URL="http://127.0.0.1:8720/flanker/mcp"
export FLANKER_API_KEY="<从设置页复制的 API Key>"

./scripts/mcp-inspect.sh list
```

查询 Todo：

```sh
./scripts/mcp-inspect.sh call todo_search \
  --tool-arg statuses='["open","doing"]' \
  --tool-arg limit=10
```

创建 Todo：

```sh
./scripts/mcp-inspect.sh call todo_create \
  --tool-arg idempotency_key="mcp-create-001" \
  --tool-arg title="整理 MCP 接入文档"
```

如要附加标签，可追加 `--tool-arg 'tag_names=["标签"]'`；不存在的标签会自动创建并附加（需要 `workspace.tag.write`）。MCP 也支持列出、创建、重命名、合并、删除标签，以及替换 Todo 的标签集合。

`--tool-arg` 按工具 Schema 解析类型：字符串保持原值，数组、布尔和数字使用 JSON 写法。响应同时提供 JSON 文本 `content` 和 `structuredContent`；领域错误返回 `isError: true`，并附带稳定错误码、字段错误和必要的 `current_revision`。Inspector CLI 遇到 `isError: true` 时会以非零状态退出，这不表示 MCP 连接失败。

不使用脚本时，等价的读取工具列表命令为：

```sh
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "X-API-Key: $FLANKER_API_KEY" \
  --method tools/list
```

## 4. 可用工具

首版共暴露 15 个 Todo 工具：

| 工具 | 用途 | 版本与幂等要求 |
|---|---|---|
| `todo_search` | 按状态、负责人、来源、到期、标签和全文搜索分页查询 | 无 |
| `todo_read` | 读取单个 Todo，可选 `include_links` | 无 |
| `todo_create` | 创建 Todo，可填写备注、下一步、验收条件，自动创建并附加标签、到期与提醒 | `idempotency_key` 必需 |
| `todo_update` | 部分更新 Todo；字段集合以工具 Schema 为准 | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_complete` | 将 Todo 标记为完成 | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_reopen` | 重新打开已完成或已取消的 Todo | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_list_tags` | 列出或搜索 Workspace 标签 | 无 |
| `todo_create_tag` | 创建或确保一个 Workspace 标签，返回标签 ID | `idempotency_key` 可选 |
| `todo_rename_tag` | 重命名标签并刷新相关搜索投影 | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_merge_tags` | 将一个或多个标签合并到已有或新建目标标签 | `source_revisions` 必需，`idempotency_key` 可选 |
| `todo_delete_tag` | 删除标签及全部 Todo 关联 | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_replace_tags` | 用一组标签 ID 替换 Todo 的全部标签关联 | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_add_activity` | 向 Todo 追加用户可见评论活动 | `expected_revision` 与 `idempotency_key` 必需 |
| `todo_link` | 为 Todo 添加网站链接或通用引用；网站链接使用 `target_type=url` | `expected_revision` 与 `idempotency_key` 必需 |
| `todo_unlink` | 从 Todo 移除指定链接 | `expected_revision` 必需，`idempotency_key` 可选 |

调用约束：

- 工具 Schema 不包含 `workspace_id`。API Key 已绑定 Workspace，额外传入 `workspace_id` 会作为未知字段返回 `invalid_request`。
- 工具只接受 Schema 声明的字段；拼错字段或传入未知字段会返回 `invalid_request`。
- `todo_create` 不接受 `source_type` 或 `source_id`，来源由服务端写入。服务端从 MCP 初始化握手的 `clientInfo` 识别常用客户端（如 Codex、Claude Code、Claude、Cursor），未知客户端使用其上报名称，并与 API Key Grant 指纹组合后写入 `source_id` 与 Actor ID。界面只显示客户端名称，不展示指纹。该名称由客户端在握手时自动上报，不需要在工具参数中填写，但不属于强身份认证。
- MCP 的 Actor 固定为 `mcp_client`。`todo_create.tag_names` 可自动创建并附加标签；完整的标签管理通过 `todo_create_tag`、`todo_rename_tag`、`todo_merge_tags`、`todo_delete_tag` 和 `todo_replace_tags` 提供，写操作需要 `workspace.tag.write` 或 `workspace.todo.write` Scope。
- 网站链接通过 `todo_link` 写入：`relation=related`、`target_type=url`，`target_id` 仅接受 `http` 或 `https` URL，最长 2048 个字符；`label_snapshot` 可提供可读文字，省略时界面显示简化网址。`todo_read` 传入 `include_links=true` 可一并读取链接。工作台列表也携带这些链接：单个链接直接作用于 Todo 标题，多个链接按 `label_snapshot` 并排显示在元信息行，未填写名称的链接在多项列表中过滤。
- `todo_create`、`todo_add_activity` 与 `todo_link` 必须提供 1 至 128 个不含空白的 ASCII 可见字符作为 `idempotency_key`。同键同请求重放原响应；同键不同请求返回 `idempotency_conflict`，重试不同操作时必须换新键。
- 修改、完成、重新打开和追加活动都必须传入当前 `expected_revision`。版本过期返回 `revision_conflict` 与 `current_revision`，重新读取最新版本后再以新 revision 重试。
- 时间字段使用 UTC Unix 毫秒整数 `*_at_ms`，全天日期使用 epoch day 整数 `due_day`。

完整的字段类型和枚举以 `tools/list` 返回的 `inputSchema` 为准；工具发现结果还在 `_meta["io.flanker/descriptor"]` 提供对应能力描述、幂等要求、Actor 边界与输出 Schema。

## 5. 资源与订阅

服务提供两个稳定资源模板，资源所属 Workspace 同样由 API Key 决定：

```text
flanker://todos
flanker://todos/{todo_id}
```

读取集合资源执行当前 Workspace 的 Todo 列表查询，最多返回 100 条；读取单项资源执行 Todo 详情查询并包含通用链接。

使用 Inspector 查看模板和读取集合：

```sh
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "X-API-Key: $FLANKER_API_KEY" \
  --method resources/templates/list

npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "X-API-Key: $FLANKER_API_KEY" \
  --method resources/read \
  --uri "flanker://todos"
```

支持资源订阅的客户端可对集合 URI 或单项 URI 调用 `resources/subscribe`。Outbox worker 会在匹配事件发生后向绑定同一 Workspace 的订阅会话发送 `notifications/resources/updated`；`2026-07-28` 协议使用 `subscriptions/listen`。客户端不支持订阅时仍可通过工具查询完整数据。

## 6. 独立服务

开发和自动化场景仍可运行独立进程 `cmd/flanker-server`。它使用相同的 `X-API-Key` 认证：

```sh
export FLANKER_API_KEY="<standalone API key>"
export FLANKER_SERVER_ADDR="127.0.0.1:8720"
export FLANKER_API_SCOPES="workspace.todo.read,workspace.todo.write,workspace.todo.complete,workspace.tag.read"
make server
```

独立服务通过 `FLANKER_API_KEY` 配置一个 API Key，通过 `FLANKER_API_SCOPES` 配置服务端 Scope；桌面端设置中的本地服务与独立服务不要同时监听同一个地址。

## 7. 常见问题

| 现象 | 原因与处理 |
|---|---|
| 设置页显示 MCP 启动失败 | `127.0.0.1:8720` 已被占用；关闭占用端口的进程后重新打开开关 |
| 初始化返回 `401` | 缺少或使用了错误的 `X-API-Key`；不要改用 `Authorization`、Bearer、Basic 或查询参数 |
| 重置 Key 后客户端失效 | 旧 Key 已立即作废；把设置页中的新 Key 更新到客户端配置 |
| 工具返回 `invalid_request` | 参数包含未知字段，例如曾尝试传入 `workspace_id`；删除该字段后重试 |
| `idempotency_key_required` | 创建 Todo 或追加活动时补上 `idempotency_key` |
| `idempotency_conflict` | 同一个键被用于不同请求；保留已成功请求，改变请求时生成新键 |
| `revision_conflict` | 对象已被其他操作修改；读取返回的 `current_revision`，重新读取后再提交 |
| 主窗口关闭后 MCP 不可用 | 符合当前设计：本地 MCP 服务跟随主窗口启停，不常驻后台 |
