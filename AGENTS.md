# Flanker 项目协作说明

## 项目定位

Flanker 是一个个人 Agent 工作台。当前处于产品与交互设计阶段，尚未形成正式工程实现。

当前确定的核心方向：

- Go 负责业务状态、Agent、知识库、Todo、连接器、权限与 MCP。
- Agent Runtime 使用 CloudWeGo Eino。
- 桌面管理端使用 Wails + React + TypeScript。
- 普通用户通过浏览器 Agent Portal 使用已发布的 Agent。
- Connector 同时处理入站消息、Webhook/渠道通知和外部工具访问。
- MCP 是全工作台共享的能力边界，不是单个功能模块的私有接口。
- 其他工作台模块暂不预设领域职责。

当前第一版只实现交互骨架和 Todo，不实现 Eino、Agent Runtime、Agent Run、交给 Agent、Agent 结果验收、Agent 管理设置或 Agent Portal。上述方向属于后续架构，不得作为第一版开发前置。

## 文档边界

项目文档必须遵守以下分工：

1. `README.md` 只介绍产品功能、整体架构、主要技术边界和已经确定的模块关系。
2. 菜单、页面布局、按钮行为、侧边栏状态、视觉令牌、交互稿和实现细节放在 `docs/drafts/` 下的设计草稿中。
3. `docs/drafts/` 是本地草稿目录，不应提交到版本控制。不得把草稿内容重新复制回根目录 README，除非需求已经稳定并要求形成正式文档。
4. 稳定后的专项设计再进入 `docs/` 的非草稿目录，并采用清晰的文件名。正式文档不得依赖未提交的草稿文件才能理解。
5. 不得把交互原型中的静态演示数据当成后端领域模型。

当前阶段 README 进一步收敛为两部分：Todo 功能说明和整体架构。主控台、知识库、Agent、连接器、Agent Portal、MCP 和管理能力等介绍先在 `docs/drafts/feature-overview.md` 保存，尚未稳定前不要重新加入 README。

当前草稿位置：

- 设计笔记：`docs/drafts/product-design.md`
- 功能介绍草稿：`docs/drafts/feature-overview.md`
- 数据与数据库调研：`docs/drafts/database-design.md`
- Todo 表结构基准：`docs/drafts/todo-schema.md`
- Workspace 与身份表结构：`docs/drafts/workspace-schema.md`
- REST API 规范：`docs/drafts/api-design.md`
- 交互骨架与 Todo 开发计划：`docs/drafts/development-plan.md`
- 可交互原型：`docs/drafts/ui/index.html`
- 原型截图：`docs/drafts/ui/preview/`

## 架构约束

- Go 核心是业务事实和权限的唯一所有者。Wails、浏览器和 MCP 只调用能力，不直接访问模块存储。
- 所有调用经过能力网关，统一处理身份、Scope、审批、审计、幂等和版本冲突。
- Agent 与 Todo 分开建模。Todo 表示用户意图，一次 Todo 可以关联多次 Agent Run；Agent 的结果默认进入待验收。
- 知识库拥有导入后的文档版本、索引、检索和引用；连接器只负责外部来源的访问和协议转换。
- 连接器不把平台私有消息类型泄漏进领域模型。飞书、钉钉、私有化通讯软件和 Webhook 通过 Adapter 转换。
- 需要部署在客户内网的连接器作为独立进程运行，由本地主动连接核心；不采用 Go `.so` 动态插件。
- Eino 类型、流对象和 Graph 内部状态不进入领域 API、前端协议或 MCP 参数定义。
- 多用户访问同时受 Workspace、Agent 发布范围和用户权限约束，不能因为 Agent 有权限就绕过用户权限。

## 数据设计约定

- Go 核心独占数据存储；当前默认 SQLite，后续服务化部署适配 MySQL/PostgreSQL，客户端不直接连接数据库。
- 每个领域模块拥有自己的表和 Repository。业务模块之间只保存引用，不直接查询或建立外键；`workspace_id -> workspaces.id` 和同 Workspace 成员归属属于平台租户边界，是唯一明确例外。
- 关联表必须同时带 `workspace_id` 与复合外键，防止不同 Workspace 的对象被错误关联；查询也必须显式携带 Workspace 隔离条件。
- `workspaces` 是部署时预置的系统表，不是普通用户创建、删除或切换的业务对象。当前只预置默认 Workspace；多 Workspace 的外部机器访问按“一个 API Key 绑定一个 Workspace”设计，不同 Workspace 使用不同 Key，不提前增加切换交互。
- 没有 Workspace 交互不代表没有数据关联：所有领域数据都必须保留 `workspace_id`，同一 Workspace 的 Todo、标签、会话、Agent Run、知识文档、连接器、产物和活动都应有稳定的 ID 关系设计；跨对象引用可以现在就定义，只是不暴露管理界面。
- ID 在应用层生成，优先使用 ULID/UUIDv7；所有时刻统一使用 UTC Unix 毫秒时间戳并以 `BIGINT` 存储，字段名使用 `_at_ms` 后缀；全天日期使用 epoch day 整数，不伪装为时刻。业务状态使用短字符串，不使用数据库 `ENUM` 或自增 ID。
- 可修改业务记录保留 `workspace_id`、`revision`、`created_at_ms`、`updated_at_ms` 和必要的删除墓碑；更新使用乐观锁。
- 可筛选字段使用普通列，JSON 只放不参与核心查询的扩展内容；敏感数据不直接写普通表。
- 全文和向量检索、对象存储、Secret Store 从事务主库中抽象；本地和云端可以使用不同实现。
- 数据库迁移按 SQLite、MySQL、PostgreSQL 方言分别维护，不使用 ORM 自动迁移；跨数据库迁移通过领域导出、导入和校验完成。
- 新增模块表结构前先参考 `docs/drafts/todo-schema.md` 的字段、索引、活动和关系约定；稳定前继续记录在草稿中。

## API 设计约定

- 所有 Flanker 产品 HTTP 接口使用业务命名空间 `/flanker/`，普通 REST API 固定在 `/flanker/api/v1/...`，外部平台回调使用 `/flanker/integrations/v1/...`，不得占用站点根路径。
- 资源路径使用小写复数名词和 kebab-case，不使用动词、RPC 风格路径、数据库表名或供应商名称。
- REST Workspace 资源必须在路径中显式携带 `workspaces/{workspace_id}`，并同时校验令牌或登录会话的 Workspace Scope；跨 Workspace 资源返回 `404`。MCP 使用 `X-API-Key` 请求头和绑定单一 Workspace 的静态 API Key，不使用 Basic/Bearer；工具参数和资源 URI 不再重复携带 `workspace_id`。
- REST DTO 与数据库行、领域实体和 MCP 参数分开；JSON 使用 `snake_case`，所有时刻使用 UTC Unix 毫秒整数 `*_at_ms`，全天日期使用 epoch day。
- 列表使用不透明游标分页；错误使用 RFC 9457 Problem Details；资源修改使用 `revision` 对应的 ETag 与 `If-Match`；非幂等 `POST` 支持 `Idempotency-Key`。
- 公共 REST 契约使用 OpenAPI 3.1；Handler 只做协议适配，必须经过能力网关，不能直接调用 Repository 或数据库。
- Wails 本地桥和 MCP 可以使用各自的协议，但必须复用同一领域能力和权限；不能把仅 REST 可见的规则写进领域模型。

## 交互与界面约定

详细交互以 `docs/drafts/product-design.md` 和原型为准，当前稳定原则如下：

- 工作台界面默认使用中文，产品视觉当前为深色。
- 主导航只放用户日常直接操作的对象，例如主控台、待办、对话、知识库和例程。
- 模型、Agent 发布、技能、MCP 与连接器、用量预算、访问安全和备份属于设置管理。
- 运行态信息保留在对话工具卡、Agent Run 和 Todo 中；配置、授权和汇总进入设置。
- 设置入口使用左下角账户菜单，不重新在主导航增加独立的“设置”项。
- 对话采用三栏：全局导航、项目文件夹与会话、对话内容。
- 全局导航可以收成最左侧固定图标栏；项目与会话栏可以单独收起。
- 收起按钮使用左侧图标而不是文字，收起状态必须保留当前选择。
- 增加或修改界面时，先更新交互草稿和原型，再讨论正式实现。
- 可启停的本地功能统一通过设置注册与持久化：开启后跟随主窗口启动和关闭，不默认常驻后台；未支持的设置项不展示，设置内容保持单列。
- 交互能通过结构、状态、控件和动作直接表达清楚的，不再用小字解释；禁止满屏补丁式提示、重复说明、实现细节和面向开发的术语。
- 只保留无法从交互本身推断的约束、后果或错误原因，并尽量压缩为一行。

## 代码与注释约定

- 代码优先通过清晰命名、类型和小函数表达意图，尽可能少写注释。
- 只在约束不明显的原因、关键不变量、安全边界、外部协议兼容或无法从代码直接看出的 workaround 处写注释。
- 所有代码注释、TODO 和测试说明统一使用英文，不使用中文注释。
- 不保留被注释掉的旧代码，不使用注释重复描述显而易见的语句。
- 导出 Go API 需要满足工具的文档注释要求；文档注释仍应简洁，只说明用途、约束和返回语义。
- 测试代码仅解释不明显的场景和边界，不给每一行断言添加说明。

## 修改原则

- 修改前先读现有文档和原型，不覆盖与当前任务无关的内容。
- 所有代码或仓库事实必须先检查文件或执行命令，不能根据印象推断。
- 不把交互设计细节、页面说明或设计令牌写回根目录 README。
- 不提交 `docs/drafts/` 下的文件；`.gitignore` 必须保持对草稿目录的忽略规则。
- 不自行扩大 Git 操作范围；未经要求不提交或推送。需要执行 Git 操作时，先检查工作区和远端的实际状态。

## Git 协作约定

- 每个逻辑改动从最新 `main` 建立 `<type>/<slug>` 分支；`type` 使用 `feat`、`fix`、`docs`、`ci`、`chore` 或 `release`，`slug` 使用小写 kebab-case。不要直接修改 `main`。
- 每个提交只承载一个逻辑改动，使用英文 Conventional Commits：祈使句、标题不超过 72 字符、不加结尾句号；只说明实际改动，不写 `M0`、`M1` 等里程碑或阶段编号。
- 每个提交都应保持工作树绿色：提交前运行 `make check`；涉及桌面打包、发布脚本或生成绑定时，再运行对应构建或发布校验。
- 合入前将分支 rebase 到最新 `main` 并清理 fixup/过程性提交。本地未推送阶段使用 `git merge --ff-only` 快进合入；远端启用分支保护后通过 pull request 合入。`main` 始终是单线线性历史，不创建 merge commit。
- 远端启用后只使用 GitHub 的 Rebase and merge；禁用 merge commit 和 squash merge，合入后自动删除分支。`main` 分支保护要求当前 CI 全部通过，并禁止 force-push、删除和直接推送。
- 除非用户明确要求，不推送远端。推送前核对工作区、提交序列和远端状态；未完成或未确认的计划不得直接推送到 `main`。
