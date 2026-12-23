---
name: flanker-design
description: FLANKER（本地个人 Agent 工作台）的设计规范与设计流程。当任务涉及界面设计、交互原型、视觉语言、响应式布局、动效、设计文档撰写或设计评审时使用：以 AGENTS.md 与当前 Flanker 草稿为权威，按苹果风格 systemBlue 语义令牌出稿，并遵守首版只实现交互骨架与 Todo 的边界。
---

# FLANKER 设计规范

## 0. 项目是什么

FLANKER 是**跑在用户自己机器上的个人 Agent 工作台**：把需要用户决策的事挑出来，其余工作按例程完成。

- Go 核心是所有业务事实与权限的唯一所有者；Wails、浏览器 Agent Portal、MCP 和连接器只调用能力。
- 桌面管理端使用 Wails + React + TypeScript；普通用户通过 Agent Portal 使用已发布 Agent。
- 第一版只实现**交互骨架 + Todo**。不实现 Eino、Agent Runtime、Agent Run、交给 Agent、Agent 结果验收、Agent 管理设置或 Agent Portal；这些方向不得作为第一版开发前置。
- 设计服务于高频、长时间操作：信息密度与可靠性高于装饰，所有界面默认使用中文，产品视觉遵守系统跟随的亮暗主题。
- 本文件是项目内最高设计权威。它与上游 skill 冲突时，以本文件和 `AGENTS.md` 为准；上游 skill 只补方法，不覆盖项目约束。

## 1. 权威文件（按顺序读）

| 顺序 | 文件 | 作用 |
|---|---|---|
| 1 | `AGENTS.md` | 项目定位、架构、数据/API、交互、注释与修改原则；唯一约定来源 |
| 2 | `docs/drafts/product-design.md` | 当前交互设计、视图结构、布局规则与精确语义令牌 |
| 3 | `docs/drafts/ui/index.html` | 可交互原型；新交互先在本地草稿验证 |
| 4 | `docs/drafts/development-plan.md` | 阶段边界与首版验收范围 |
| 5 | `docs/drafts/api-design.md`、`todo-schema.md` 等 | 涉及接口或数据时再读对应草稿 |

- `docs/drafts/` 是本地草稿目录，被 `.gitignore` 忽略，**不得提交或强制添加**。
- `README.md` 只介绍产品功能、整体架构和已确定的模块关系；菜单、布局、视觉、动效和实现细节只能留在 `docs/drafts/`。
- 草稿里的静态演示数据不是后端领域模型；任何代码与仓库事实都要先读文件或执行命令确认。

## 2. 视觉：苹果风格硬规则

完整 token 表在 `docs/drafts/product-design.md` 的「视觉与主题」章节，以下是必须遵守的结论：

- **中性为主、单一强调色**：界面保持 **90–95% 中性**（底、表面、描边、文字四级灰阶），唯一强调色使用 systemBlue（浅 `#007AFF` / 深 `#0A84FF`）。
- **亮色表面**：参考图中亮色模式的层次为冷中性浅灰侧栏（`#F3F3F4`）与纯白主画布（`#FFFFFF`），辅以极轻分隔线（`rgba(26,28,31,.08)`）、灰白表面（`#F6F6F7` / `#EBEBEE`）和深灰正文（`#1A1C1F`）；语义色只做低占比状态提示，systemBlue 仍是唯一强调色，暗色令牌保持现有深色体系。
- **语义色只表达含义**：红/橙/绿只用于危险、警告、成功等语义，只做文字、图标或细描边；不把语义色当装饰色，不用颜色单独表达信息。
- **禁止项**：渐变、发光、彩色阴影、大面积紫色 / 薰衣草色、径向光晕、网格背景、无意义的旋转/呼吸动画。AI 区块用实色表面 + hairline + 左侧 2px 强调线表达，不用紫色 AI 色块。
- **系统跟随亮暗**：声明 `color-scheme: light dark`，使用 `:root` 亮色 token 与 `@media (prefers-color-scheme: dark)` 暗色覆盖；`<meta name="theme-color">` 可提供双 `media` 值。第一版不做手动主题开关，后续再评估。
- **控件规格**：主按钮实心 systemBlue，高 32px、圆角 10px、13.5px/600；次按钮灰底无边框或 ghost 描边；文字按钮蓝色无底色。所有按钮和可点击标签 `white-space:nowrap`，禁止在按钮文字中折行。
- **布局规格**：卡片、面板、弹层使用 14px 圆角与 1px hairline 边框（可按 0.5px 视觉调整）；表格行高 44px、hairline 分隔；悬浮浮层才使用极轻阴影，卡片不靠彩色阴影分层。
- **开关**：使用 iOS 风格 51×31px 开关，开启为 systemGreen，滑块 27px。
- **排版**：系统 UI 字体栈，开启 `font-optical-sizing:auto`；标题用 `-0.022em` 附近的光学字距，小字 `+0.01em`；层级靠字号、字重、行高共同表达，不只靠颜色。
- **不要**：不用圆形按钮装文字，不用药丸装长文案，不把标题、标签和动作挤在同一行；一行只放一层信息。

## 3. 动效：先问「要不要动」

- **频次门控**：每天 100+ 次的快捷键、命令面板、主导航切换零动画；每天几十次的 hover/列表变化只保留几乎察觉不到的一点点反馈。
- **时长与曲线**：UI 动效 < 300ms；modal/drawer/toast 可例外。进入用 ease-out，屏上移动用 ease-in-out，**永远不用 ease-in**。曲线、按压和弹出时长只引用 token，不在组件里写散落毫秒数。
- **可中断**：可连续触发的 toast、列表增删和开关状态用 transition，不用每次从零重启的 keyframes。
- **入场与原点**：不用 `scale(0)`；从 `scale(.95–.97)` + opacity 起步。浮层从触发器方向展开，居中弹层保持 `transform-origin:center`。
- **降级**：必须提供 `prefers-reduced-motion: reduce`，把动画和过渡压缩到不可感知。
- 实现与评审方法分别参考 `.skills/animate/SKILL.md`、`.skills/review-animations/SKILL.md` 与 `.skills/apple-design/SKILL.md`，不要在本文件里复制整套方法。

## 4. 交互契约

- 动作名使用 `<域>.<对象>[.<动作>]`，原型中的可交互元素应带 `data-act="<动作名>"`。
- 每个动作必须有可见反馈（toast、状态变化、弹层或导航变化），不允许静默；异步动作显示「进行中 → 结果」，期间禁用并显示进度文字。
- 不可逆操作需要二次确认；失败必须显示原因和重试入口，不吞异常。
- 键盘约定：`⌘K / Ctrl+K` 命令面板，`Esc` 关闭当前浮层，输入框回车提交；焦点必须可见。
- 交互结构保持 FLANKER 自身边界：左侧全局导航可收成 60px 图标栏；对话为「全局导航 / 项目文件夹与会话 / 对话内容」三栏，项目与会话栏可单独收起；设置入口只在左下账户菜单，设置分类不回到主导航；收起状态不能丢失当前选择。
- 能力调用经过 Go 能力网关，Wails、REST、MCP 与连接器不直接访问模块存储；不要把某个传输协议的规则写进领域模型。
- 第一版只做交互骨架与 Todo；无关功能用清晰的占位或空状态，不创建看似可写、实际是假数据的入口。
- 设置页只展示已实现设置，内容采用单列开关，不并排铺卡片或重复展示账户/工作空间信息。本地功能开关统一注册、持久化并跟随主窗口启停；单值 API Key 可在设置页复制和重置，重置属于不可逆操作并要求二次确认。

## 5. 草稿与文档边界

- 修改交互原型前，先把旧版归档到 `docs/drafts/ui/_archive/YYYY-MM-DD-<topic>.html`；本次同步的基线为 `docs/drafts/ui/_archive/2026-12-22-before-alphadesk-style.html`。
- `docs/drafts/` 下内容不得提交；`README.md` 和 `AGENTS.md` 未被明确要求时不要修改。
- 稳定后的专项设计才移到 `docs/` 的非草稿目录，并用清晰文件名；正式文档不能依赖未提交草稿才能理解。
- 文档用中文；代码注释、TODO 和测试说明用英文。能通过命名、类型和小函数表达意图时不要写注释。
- 修改前先读现有文档与原型，保留与当前任务无关的内容；不要凭印象重写结构或领域规则。

## 6. 工程纪律与文档查询

- 写代码前按 YAGNI 阶梯判断是否真的需要新增实现；优先复用现有能力、标准库和平台原生能力，有逻辑的新增代码补最小测试。
- 改动范围只覆盖任务要求；修 bug 先搜索调用方，不在共享代码里逐个打补丁。
- 涉及边界、安全、数据一致性、状态机和幂等时不得以「简化」为由删减约束。
- 代码评审使用 `.skills/ponytail-review/SKILL.md`（单次改动）与 `.skills/ponytail-audit/SKILL.md`（整仓审计）。
- 涉及具体库、SDK、CLI 或框架 API 时先按 `.skills/find-docs/SKILL.md` / `.skills/context7-mcp/SKILL.md` 查当前文档，不凭训练记忆写 API。

## 7. 交付前自检清单

先运行仓库要求的检查，再人工确认：

```bash
make check
node --check <(sed -n '/<script>/,/<\/script>/p' docs/drafts/ui/index.html | sed '1d;$d')
./scripts/sync-skills.sh
```

- [ ] 没有渐变、发光、紫色残留（包括 `gradient`、`glow`、`#a86bff`、`#8f6bff`）和径向/网格背景
- [ ] 只有一个 systemBlue 强调色；语义红/橙/绿只用于含义并配文字或图标
- [ ] 亮色与暗色均通过 `prefers-color-scheme` 生效，没有本轮不允许的手动主题开关
- [ ] 控件 32px 且按钮不折行；卡片/弹层 14px 圆角、hairline 边框；iOS 开关为 51×31px
- [ ] 1340、960、720、390px 宽度下布局不溢出；移动端图标栏 60px，临时侧栏覆盖主区
- [ ] 键盘焦点、`Esc`、`⌘K / Ctrl+K`、`⌘, / Ctrl+,` 和 `prefers-reduced-motion` 均可用
- [ ] 每个交互元素有反馈；异步有进行中状态；不可逆操作有确认
- [ ] 设置页单列展示已实现开关，未支持项不展示；本地功能随主窗口启停，API Key 可复制/重置
- [ ] 交互草稿与原型先更新，旧版已归档；未修改 `README.md`、`AGENTS.md`，未提交 `docs/drafts/`

## 8. 相关 skill

`.skills/` 内另有第三方 skill（均 MIT）：`apple-design`、`animate`、`review-animations`（来自 [emilkowalski/skills](https://github.com/emilkowalski/skills)），`ponytail-review`、`ponytail-audit`（来自 [DietrichGebert/ponytail](https://github.com/DietrichGebert/ponytail)），`find-docs`、`context7-mcp`（来自 [upstash/context7](https://github.com/upstash/context7)）。清单与同步方式见 `.skills/README.md`。
