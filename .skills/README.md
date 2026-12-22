# Skills

本目录是 skill 的**唯一实体目录**。修改 skill 只改这里；`.claude/skills` 与 `.agents/skills` 都是指向它的符号链接，不再维护副本。

## 已安装的 skill

| skill | 来源 | 干什么 |
|---|---|---|
| `flanker-design` | 本项目 | FLANKER 设计规范、首版边界与交付流程（项目内最高设计权威） |
| `apple-design` | [emilkowalski/skills](https://github.com/emilkowalski/skills) | 苹果风格界面与物理动效的设计语言 |
| `animate` | 同上 | 造动效：该不该动、用什么工具、曲线与时长、怎么中断 |
| `review-animations` | 同上 | 评审已有动效（与 `animate` 互补：一个写、一个审） |
| `ponytail-review` | [DietrichGebert/ponytail](https://github.com/DietrichGebert/ponytail) | 评审一次改动 |
| `ponytail-audit` | 同上 | 审计整个仓库 |
| `find-docs` | [upstash/context7](https://github.com/upstash/context7) | 用 ctx7 CLI 查当前库文档（不依赖 MCP 配置） |
| `context7-mcp` | 同上 | 通过 Context7 MCP 查文档 |

## 为什么只留这些

- **界面类只留 `apple-design`**：其他 emil 界面 skill 与 `flanker-design` 重叠（都是「怎么做界面」），而 FLANKER 已有自己的 token、控件规格与首版边界，冲突时以 `flanker-design` 和 `AGENTS.md` 为准。
- **动效类留 `animate` + `review-animations`**：一个负责实现，一个负责评审；具体频次门槛与 token 仍由 `flanker-design` 规定。
- **ponytail 只留两个检查清单**：`ponytail-review`（看一次改动）与 `ponytail-audit`（看整个仓库）。YAGNI 阶梯、范围纪律和不可裁剪项写在 `flanker-design` 中，避免两份纪律打架。
- **context7 留 CLI + MCP 两条路径**：CLI 零配置即用，MCP 已注册时更快。

需要更多上游 skill 时，改 `scripts/sync-skills.sh` 里的白名单（`EMIL_SKILLS` / `PONY_SKILLS` / `CTX7_SKILLS`）后跑 `--fetch`。`flanker-design` 属于项目自有 skill，任何上游同步都不会覆盖它。

## Context7 怎么用

- MCP（若当前 agent 已注册）：使用 `resolve-library-id` + `query-docs`。
- CLI（零配置）：`npx ctx7@latest library <name> "<query>"` → `npx ctx7@latest docs <libraryId> "<query>"`，即 `find-docs` skill 走的那条路。
- 两者都**不需要登录**；`npx ctx7@latest login` 只是为了更高配额。

## 目录约定

**skill 内容只有一份**：`./.skills/`。两个 agent 目录是指向它的符号链接，不复制文件：

| 目录 | 指向 | 面向 |
|---|---|---|
| `.skills/` | — | 实体目录（上游拉取直接写这里） |
| `.claude/skills/` | `../.skills` | Claude Code（只读 `.claude/skills`） |
| `.agents/skills/` | `../.skills` | Codex 及其他 agents.md 生态（Codex 扫仓库级 `.agents/skills`） |

没有 `.codex/skills/`：Codex 已经扫 `.agents/skills`，再放一份只会让 skill 列表出现重名。

## 同步

```bash
./scripts/sync-skills.sh          # 校验/修复符号链接
./scripts/sync-skills.sh --fetch  # 拉上游写进 .skills/，再校验链接
./scripts/sync-skills.sh --list   # 列出已安装的 skill
```

上游 commit 记录在 `.upstream-commit`（emil）、`.upstream-commit-ponytail`、`.upstream-commit-context7`。

## 许可证

上游均为 MIT：`LICENSE.emil`（emilkowalski）、`LICENSE.ponytail`（DietrichGebert）、`LICENSE.context7`（upstash）。
