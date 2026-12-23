# MCP 接入与使用

FLANKER 首版通过 MCP Server 暴露 Todo 能力。外部 MCP Client 使用 Streamable HTTP 连接 `/flanker/mcp`，所有调用都经过能力网关，与桌面工作台共享 Workspace、Scope、版本冲突、幂等和审计规则。当前不提供 stdio 传输。

MCP 入口由独立服务 `cmd/flanker-server` 提供；Wails 桌面壳本身不监听 `/flanker/mcp`。

## 1. 启动独立服务

在仓库根目录设置令牌、监听地址和 Scope：

```sh
export FLANKER_API_TOKEN="<replace-with-a-strong-random-token>"
export FLANKER_SERVER_ADDR="127.0.0.1:8720"
export FLANKER_API_SCOPES="workspace.read,workspace.todo.read,workspace.todo.write,workspace.todo.complete,workspace.tag.read"
make server
```

同一个 Token 同时用于 REST 和 MCP，MCP Client 的 Bearer Token 必须与服务端一致。Token 只保存哈希，不会写入日志或错误响应；不要把真实 Token 提交到仓库。

`FLANKER_API_SCOPES` 省略时授予全部已定义 Scope；配置后由服务端解析，客户端不能在请求头、工具参数或资源 URI 中扩权。按本指南读取会话并调用全部 Todo MCP 工具需要：

| Scope | 用途 |
|---|---|
| `workspace.read` | 读取 `/session` 获取 Workspace ID |
| `workspace.todo.read` | 搜索、读取 Todo 及读取 Todo 资源 |
| `workspace.todo.write` | 创建、更新 Todo 与追加活动 |
| `workspace.todo.complete` | 完成、重新打开 Todo，或将状态更新为 `done` / `canceled` |
| `workspace.tag.read` | 查询 Workspace 标签 |

独立服务默认使用与桌面端相同的 `FLANKER_DATA_DIR`。如果桌面端自定义了该变量，独立服务也必须设置相同值才能操作同一批 Todo。

## 2. 获取 Workspace ID

每个 MCP 工具和资源 URI 都要求显式携带 Workspace ID。先从当前离线服务读取会话：

```sh
curl -fsS "http://127.0.0.1:8720/flanker/api/v1/session" \
  -H "Authorization: Bearer $FLANKER_API_TOKEN"
```

响应中 `data.workspace.id` 是当前 Token 绑定的 Workspace ID：

```json
{
  "request_id": "01MAG5AE...",
  "data": {
    "workspace": {
      "id": "01MAF80VE013ZTY8ERQ03ED5QR"
    }
  }
}
```

记录该值供后续调用使用：

```sh
export FLANKER_WORKSPACE_ID="01MAF80VE013ZTY8ERQ03ED5QR"
```

Workspace ID 必须是规范 ULID。跨 Workspace 或不存在的对象统一按 `not_found` / `workspace_not_found` 处理，不会泄漏对象是否存在。

## 3. 连接 MCP Client

在支持 HTTP MCP Server 的客户端中添加以下连接参数：

| 配置项 | 值 |
|---|---|
| Transport | Streamable HTTP |
| URL | `http://127.0.0.1:8720/flanker/mcp` |
| HTTP Header | `Authorization: Bearer <FLANKER_API_TOKEN>` |
| stdio | 不支持，不要配置启动命令 |
| Workspace | 不作为连接参数；每次工具调用显式传入 `workspace_id` |

不同客户端的配置文件字段不同，按客户端对 Streamable HTTP MCP Server 的字段填写上述地址和请求头即可。服务支持 MCP SDK 当前协议协商，包括 `2026-07-28`、`2025-11-25`、`2025-06-18` 和 `2025-03-26`。

浏览器内的 MCP Client 还需要把页面来源精确加入 `FLANKER_ALLOWED_ORIGINS`，例如 `http://localhost:5173`；响应会暴露 `Mcp-Session-Id` 供客户端复用会话。原生客户端不经过浏览器 CORS。

## 4. 发现并验证工具

项目脚本封装了 MCP Inspector CLI，适合在本地确认连接、发现工具和调用工具：

```sh
export FLANKER_MCP_URL="http://127.0.0.1:8720/flanker/mcp"
export FLANKER_API_TOKEN="<same-token-as-server>"
export FLANKER_WORKSPACE_ID="<workspace-id-from-session>"

./scripts/mcp-inspect.sh list
```

查询 Todo：

```sh
./scripts/mcp-inspect.sh call todo_search \
  --tool-arg workspace_id="$FLANKER_WORKSPACE_ID" \
  --tool-arg statuses='["open","doing"]' \
  --tool-arg limit=10
```

创建 Todo：

```sh
./scripts/mcp-inspect.sh call todo_create \
  --tool-arg workspace_id="$FLANKER_WORKSPACE_ID" \
  --tool-arg idempotency_key="mcp-create-001" \
  --tool-arg title="整理 MCP 接入文档"
```

如要附加 Workspace 中已存在的标签，可追加 `--tool-arg 'tag_names=["已有标签"]'`。MCP 当前不创建、重命名、合并或删除标签；缺少的标签需要先通过工作台或 REST 创建。

`--tool-arg` 按工具 Schema 解析类型：字符串保持原值，数组、布尔和数字使用 JSON 写法。响应同时提供 JSON 文本 `content` 和 `structuredContent`；领域错误返回 `isError: true`，并附带稳定错误码、字段错误和必要的 `current_revision`。Inspector CLI 遇到 `isError: true` 时会以非零状态退出，这不表示 MCP 连接失败。

不使用脚本时，等价的读取工具列表命令为：

```sh
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "Authorization: Bearer $FLANKER_API_TOKEN" \
  --method tools/list
```

## 5. 可用工具

首版共暴露 8 个 Todo 工具：

| 工具 | 用途 | 必需 Scope | 版本与幂等要求 |
|---|---|---|---|
| `todo_search` | 按状态、负责人、来源、到期、标签和全文搜索分页查询 | `workspace.todo.read` | 无 |
| `todo_read` | 读取单个 Todo，可选 `include_links` | `workspace.todo.read` | 无 |
| `todo_create` | 创建 Todo，可附加已有标签、到期与提醒 | `workspace.todo.write` | `idempotency_key` 必需 |
| `todo_update` | 部分更新 Todo；字段集合以工具 Schema 为准 | `workspace.todo.write`；设为 `done` / `canceled` 还需 `workspace.todo.complete` | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_complete` | 将 Todo 标记为完成 | `workspace.todo.complete` | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_reopen` | 重新打开已完成或已取消的 Todo | `workspace.todo.complete` | `expected_revision` 必需，`idempotency_key` 可选 |
| `todo_list_tags` | 列出或搜索 Workspace 标签 | `workspace.tag.read` | 无 |
| `todo_add_activity` | 向 Todo 追加用户可见评论活动 | `workspace.todo.write` | `expected_revision` 与 `idempotency_key` 必需 |

调用约束：

- 所有工具都必须显式传入 `workspace_id`，且只能访问 Token 绑定的 Workspace。
- 工具只接受 Schema 声明的字段；拼错字段或传入未知字段会返回 `invalid_request`。
- `todo_create` 未显式指定来源时，默认写入 `source_type=mcp`，并用认证 Grant 的稳定 SHA-256 指纹填充 `source_id`；创建者记录为 `mcp_client`。
- MCP 的 Actor 固定为 `mcp_client`，`todo_create.tag_names` 仅能附加已有标签；MCP 不提供标签创建、重命名、合并或删除能力。
- `todo_create` 与 `todo_add_activity` 必须提供 1 至 128 个不含空白的 ASCII 可见字符作为 `idempotency_key`。同键同请求重放原响应；同键不同请求返回 `idempotency_conflict`，重试不同操作时必须换新键。
- 修改、完成、重新打开和追加活动都必须传入当前 `expected_revision`。版本过期返回 `revision_conflict` 与 `current_revision`，重新读取最新版本后再以新 revision 重试。
- 时间字段使用 UTC Unix 毫秒整数 `*_at_ms`，全天日期使用 epoch day 整数 `due_day`。

完整的字段类型和枚举以 `tools/list` 返回的 `inputSchema` 为准；工具发现结果还在 `_meta["io.flanker/descriptor"]` 提供对应能力描述、Scope、幂等要求、Actor 边界与输出 Schema。

## 6. 资源与订阅

服务提供两个稳定资源模板：

```text
flanker://workspaces/{workspace_id}/todos
flanker://workspaces/{workspace_id}/todos/{todo_id}
```

读取集合资源执行 Todo 列表查询，最多返回 100 条；读取单项资源执行 Todo 详情查询并包含通用链接。资源读取需要 `workspace.todo.read`。

使用 Inspector 查看模板和读取集合：

```sh
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "Authorization: Bearer $FLANKER_API_TOKEN" \
  --method resources/templates/list

npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
  --transport http --server-url "$FLANKER_MCP_URL" \
  --header "Authorization: Bearer $FLANKER_API_TOKEN" \
  --method resources/read \
  --uri "flanker://workspaces/$FLANKER_WORKSPACE_ID/todos"
```

支持资源订阅的客户端可对集合 URI 或单项 URI 调用 `resources/subscribe`。Outbox worker 会在匹配事件发生后发送 `notifications/resources/updated`；`2026-07-28` 协议使用 `subscriptions/listen`。客户端不支持订阅时仍可通过工具查询完整数据。

## 7. 常见问题

| 现象 | 原因与处理 |
|---|---|
| 连接被拒绝 | 确认独立服务正在运行，地址为 `/flanker/mcp`，不是桌面端或 `/flanker/api/v1` 路径 |
| 初始化返回 `401` | 缺少 Bearer Token，或客户端使用的 Token 与服务端 `FLANKER_API_TOKEN` 不一致 |
| 工具返回 `permission_denied` | 当前 Token 缺少所需 Scope，或 `todo_create.tag_names` 引用了不存在的标签；MCP 只能附加已有标签 |
| `workspace_id is required` 或 `invalid_request` | 每次工具调用都必须显式传规范 ULID；不要传其他 Workspace 或未知字段 |
| `idempotency_key_required` | 创建 Todo 或追加活动时补上 `idempotency_key` |
| `idempotency_conflict` | 同一个键被用于不同请求；保留已成功请求，改变请求时生成新键 |
| `revision_conflict` | 对象已被其他操作修改；读取返回的 `current_revision`，重新读取后再提交 |
| 工作台看不到 MCP 创建的 Todo | 确认桌面端与独立服务使用同一个 `FLANKER_DATA_DIR` |
