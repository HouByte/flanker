# 安全与运行边界

本文描述首版本地 FLANKER 的存储、认证、备份和发布安全边界。产品范围与架构约束以根目录 `AGENTS.md` 和 `README.md` 为准；本文只记录已实现的运行约束。

## 本地数据

- 默认数据目录由 `os.UserConfigDir()` 推导，`FLANKER_DATA_DIR` 可覆盖并规范化为绝对路径。
- Unix 上启动时数据目录创建或收紧为 `0700`；SQLite 数据库文件以 `0600` 创建；桌面端 `settings.json` 与备份文件为 `0600`；回滚目录为 `0700`；恢复 journal 为 `0600` 并同步目录。
- 桌面端本地功能的开关和当前 Workspace 的 API Key 保存在 `FLANKER_DATA_DIR/settings.json`，用于设置页复制和重置；该文件不进入 SQLite、备份、日志或错误响应。独立服务不读取该文件。
- Windows 上 Go 的 POSIX mode bits 不等于 NTFS ACL。默认数据目录位于 `%AppData%`/用户配置目录并继承每用户 ACL；自定义 `FLANKER_DATA_DIR`、备份输出目录和回滚目录必须放在用户私有目录。启动日志和 `flanker-backup` 在 Windows 会明确打印该限制，不宣称已设置当前用户/SYSTEM DACL。
- 数据库启用 WAL、外键、busy timeout 和 FTS5 trigram；迁移 SQL 内嵌在二进制中并校验 SHA-256，跨平台换行符统一为 LF。
- Go 核心是业务事实和权限的唯一所有者。桌面 Wails、REST、SSE 和 MCP 均通过能力网关调用能力，不直接读写领域表。
- 当前首版只预置一个默认 Workspace 和本地 Owner；请求中的 Workspace 必须与认证主体绑定，跨 Workspace 资源统一表现为不存在。

## API Key 认证

- HTTP 与 MCP 只接受严格的 `X-API-Key: <key>` 请求头；不接受 `Authorization`、Bearer、Basic、查询参数、Cookie 或匿名访问。
- 桌面端本地服务使用设置页生成并保存的单一静态 API Key；独立服务使用 `FLANKER_API_KEY` 环境变量。运行时内存只保存 SHA-256 哈希，不把 Key 写入日志、错误响应、数据库或备份。
- API Key 的 Scope 由服务端配置解析，客户端不能在请求体、MCP 参数或 Header 中选择 Scope。缺少 Scope 返回 `403`，无效认证返回 `401`。
- CORS 只接受显式精确来源白名单，不接受通配符；`Mcp-Session-Id` 在允许来源下显式暴露给浏览器客户端。
- 一个 API Key 绑定唯一 Workspace；不同 Workspace 使用不同 Key，工具参数与资源 URI 不接受 `workspace_id`。MCP 领域 Actor 固定为服务端派生的 `mcp_client`，Actor ID 是稳定非秘密指纹；不能伪造 `user` Actor 绕过生命周期限制。
- 设置读取、开关和 Key 重置能力只允许本地 `user` Actor，不经 REST 或 MCP 暴露。API Key 重置立即替换运行时内存中的有效 Key。

## 日志与错误

- 日志是写入标准错误的结构化 JSON，日志级别由 `FLANKER_LOG_LEVEL` 控制。
- HTTP 错误使用 RFC 9457 Problem Details，包含稳定业务码、字段错误、请求 ID 与必要时的 `current_revision`；不返回 SQL、堆栈、文件路径、原始 API Key 或认证 Header。
- MCP 工具错误返回稳定结构体；内部错误统一泛化为 `internal_error`，不把底层错误文本发送给客户端。
- 发布门禁通过 Go sentinel 测试、真实服务进程烟测和仓库秘密扫描三层检查日志、响应、备份与生成文档/配置中的敏感值泄漏。
- 独立服务为请求头、请求体和空闲连接设置有限超时；SSE 长响应不设置写超时，但关闭路径受 10 秒上限约束。

## 备份与恢复

- 在线创建备份使用 SQLite `VACUUM INTO` 一致性快照，不依赖复制运行中的主文件。
- 恢复必须先停止桌面端和独立服务；CLI 会明确打印离线要求。恢复器不会假装支持热替换正在运行的数据库。
- 恢复前校验容器、SHA-256、SQLite 完整性、必需列/索引/外键和 schema；较新的 schema 被拒绝。
- 恢复在任何 rename 前写入持久化 journal；崩溃后 `Core.Open` / `Restore` 入口先回滚旧数据库，旧数据不可定位时拒绝继续，不会静默创建空库。
- 恢复保留回滚目录，失败时恢复原数据库；成功后才删除旧 WAL/SHM、安装新库并移除 journal。
- 备份包含完整 Todo 内容和 Outbox/审计元数据，不包含 API Key；备份仍应按用户数据保护。不要把备份放到共享目录或不受控云同步目录。
- 不支持把数据库放在 NFS、SMB 或其他网络文件系统上；SQLite WAL 和文件锁语义不保证。

## 发布与依赖

- `go.mod`、`go.sum`、`frontend/package-lock.json` 与根 `package-lock.json` 是依赖快照；构建使用锁文件安装。
- 发布命令固定 Wails CLI 版本、使用 `-trimpath` 和空 build ID；独立服务使用 `CGO_ENABLED=0` 以保持跨平台纯 Go 构建。
- 发布检查在 Linux/macOS/Windows 分别运行原生测试与构建；健康门禁见 [release.md](release.md)。
- 发布脚本和发布门禁要求 Git 工作区干净（包括未跟踪但未忽略文件），否则拒绝打包/发布。
- `docs/drafts/` 是本地草稿，不应提交；`.gitignore` 必须继续忽略该目录及本地数据库、WAL/SHM、备份、构建产物和密钥文件。秘密扫描扫描 tracked 与未跟踪未忽略文件，并对扫描工具错误失败关闭。

## 当前首版不包含

Eino、Agent Runtime、Agent Run、交给 Agent、结果验收、Agent Portal、知识库、连接器、例程和 Usage 仍是后续方向，不属于首版运行安全承诺。首版不得展示可操作的假控件或把静态演示数据写入真实领域状态。
