# 发布与打包

本文记录 FLANKER 的可重复常规发布流程、产物布局和门禁。版本号来自 `wails.json` 的 `info.productVersion`；当前首版版本为 `0.1.0`。

## 环境

- Go 1.27 或更高版本。
- Node.js 24 与 npm 11，按锁文件运行 `npm ci`。
- Wails CLI v2.17.4（桌面构建）。
- macOS 需要 Xcode 命令行工具；Windows 需要 WebView2 构建环境。

先执行：

```sh
make setup
```

## 打包命令

```sh
# 独立服务：交叉编译 macOS/Windows/Linux，并在当前主机产物上执行服务冒烟
make package-server

# macOS Wails 应用：仅在 macOS 上构建
make package-macos

# Windows Wails 应用：仅在 Windows 上原生构建
make package-windows

# 当前主机可以构建的所有产物
make package-all
```

脚本为 `scripts/package-release.sh`，不接受未知目标。macOS 使用 `wails build -clean -trimpath`；Windows 使用 `wails build -clean -trimpath -webview2 embed`，两个桌面目标都会校验 `frontend/wailsjs` 无生成漂移。Windows 桌面应用不在 macOS/Linux 上伪装成已打包产物：脚本会立即失败并提示使用原生 Windows CI 任务。

独立服务通过 `CGO_ENABLED=0` 构建 `darwin/arm64`、`darwin/amd64`、`windows/amd64` 和 `linux/amd64`，使用 `-trimpath -buildvcs=true -ldflags "-s -w -buildid="`。相同源码、提交、工具链和锁文件可按相同命令重复构建；构建后 `go version -m` 会验证模块路径。

## 产物布局

```text
dist/
  flanker-server-<version>/
    darwin-arm64/flanker-server
    darwin-amd64/flanker-server
    windows-amd64/flanker-server.exe
    linux-amd64/flanker-server
    <target>/RELEASE.json
    <target>/SHA256SUMS
  flanker-<version>-macos-<arch>/
    flanker.app/
    RELEASE.json
    SHA256SUMS
    flanker-<version>-macos-<arch>.zip   # 存在 ditto 时生成
  flanker-<version>-windows-<arch>/
    flanker.exe
    RELEASE.json
    SHA256SUMS
```

`RELEASE.json` 记录版本、组件、目标 OS/架构、产物文件名、SHA-256、提交短/长 SHA、提交时间和 Go/Node 版本。`SHA256SUMS` 可用于发布校验。`dist/` 不提交到版本控制。

## 发布门禁

```sh
make release-check
```

`scripts/check-release.sh` 在 macOS/Windows 上执行：

1. 仓库秘密扫描。
2. `make check`（格式、vet、Go 测试、技能脚本、前端 lint/typecheck/Vitest/build、OpenAPI lint 与生成漂移）。
3. `make race`（`go test -race -count=1 ./...`）。
4. 独立服务真实进程冒烟（`scripts/smoke-server.sh`）。
5. 独立服务多平台打包与当前主机产物冒烟。
6. 当前主机 Wails 桌面打包、绑定漂移检查。
7. 当前主机真实 WebView 烟测（`scripts/webview-smoke.sh`）。

Linux 上运行该门禁只验证独立服务和通用检查；桌面构建与真实 WebView 烟测需要在 macOS 或 Windows 主机/CI 上执行。`make check` 可独立运行；`make smoke-server` 与 `make webview-smoke` 也可单独运行。

## CI 布局

`.github/workflows/ci.yml` 包含：

- Ubuntu Go：格式、vet、测试、race、秘密扫描、脚本语法与独立服务冒烟。
- Windows 纯 Go：全部内部包、`cmd/flanker-server` 和 `cmd/flanker-backup` 测试，不依赖 CGO。
- Frontend：lint、typecheck、Vitest、生产构建。
- Desktop macOS：原生 Wails 构建、绑定漂移检查、WKWebView 真实烟测与产物上传。
- Desktop Windows：原生 Wails 构建、绑定漂移检查、WebView2 真实烟测与产物上传。
- OpenAPI：Redocly 校验与生成客户端漂移检查。

macOS/Windows 桌面烟测不静默跳过：如果宿主 runner 无法提供交互式 WebView，对应 job 会以可诊断日志和非零退出码失败。

## 秘密与日志边界

- `FLANKER_API_TOKEN` 只从环境读取，服务只保存 SHA-256 哈希，不写入日志、错误响应、数据库或备份。
- MCP 工具和 REST 错误响应使用稳定错误码，不返回 token、Authorization 头、堆栈、SQL 或内部路径。
- `scripts/check-secrets.sh` 扫描 tracked 文件中的高置信度凭据模式、未标记的长 Flanker Token、被误提交的 `.env`/密钥文件，以及被误跟踪的 `docs/drafts/`。
- `internal/releasecheck` 集成测试使用运行时 sentinel 验证日志、错误体、成功响应、认证存储 `%#v`、备份文件、OpenAPI 生成文件和稳定文档中不出现原始测试 Token 或幂等键。
- `scripts/smoke-server.sh` 启动真实服务进程，检查成功/错误响应、日志、数据库和备份均不包含原始 Token/幂等键。
- `scripts/smoke-server.sh` 与备份命令不启用 shell tracing，避免把认证参数打印到 CI 日志。

更多运行安全边界见 [security-operations.md](security-operations.md)。
