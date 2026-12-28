# 发布与打包

本文记录 Flanker 的可重复常规发布流程、产物布局和门禁。版本号来自 `wails.json` 的 `info.productVersion`；当前版本为 `0.0.5`。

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

脚本为 `scripts/package-release.sh`，不接受未知目标；每次调用会先清空 `dist/` 再构建，避免把旧提交产物混入校验。`make package-all` 在同一 `dist/` 中依次生成独立服务和当前主机的桌面产物，并最后统一生成根 `dist/SHA256SUMS`。所有发布目标在清除和重建 `dist/` 前运行 `scripts/require-clean-release.sh`：工作区只要存在已修改、未跟踪或未忽略文件就默认拒绝，避免把未提交源码编译进标记为 HEAD 的产物。需要开发态临时构建请使用 `make build`/`make dev` 等非发布命令，不要绕过发布门禁。macOS 使用 `wails build -clean -trimpath`；Windows 使用 `wails build -clean -trimpath -webview2 embed`，两个桌面目标都会校验 `frontend/wailsjs` 无生成漂移。Windows 桌面应用不在 macOS/Linux 上伪装成已打包产物：脚本会立即失败并提示使用原生 Windows CI 任务。

独立服务通过 `CGO_ENABLED=0` 构建 `darwin/arm64`、`darwin/amd64`、`windows/amd64` 和 `linux/amd64`，使用 `-trimpath -buildvcs=true -ldflags "-s -w -buildid="`。相同源码、提交、工具链和锁文件可按相同命令重复构建；构建后 `go version -m` 会验证模块路径。
macOS 发布任务在 `macos-15-intel` runner 上设置 `FLANKER_TARGET_ARCH=universal`，用 Wails 生成同时包含 arm64 与 amd64 的 universal `.app`。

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
  SHA256SUMS                          # 聚合全部目标 artifact/archive/RELEASE.json
  flanker-<version>-macos-<arch>/
    flanker.app/
    RELEASE.json
    SHA256SUMS
    flanker-<version>-macos-<arch>.zip   # 存在 ditto 时生成
  flanker-<version>-windows-<arch>/
    flanker.exe
    resources/updater/
      product.yaml
    RELEASE.json
    SHA256SUMS
```

当前桌面分发使用便携产物，不生成安装器：macOS 输出 `.app` 应用包及 ZIP，Windows 输出单个 `flanker.exe`；独立服务输出各目标平台的裸二进制。DMG/PKG、MSI/NSIS 等安装器尚未实现。

`RELEASE.json` 记录版本、组件、目标 OS/架构、产物文件名、SHA-256、提交短/长 SHA、提交时间和 Go/Node 版本。每个目标目录和 `dist/` 根都有 `SHA256SUMS`；`scripts/verify-release-artifacts.mjs` 会校验每一条哈希、`RELEASE.json` 中的 artifact/archive 哈希、版本和当前 HEAD commit。打包脚本成功后自动运行该校验，`check-release` 也会再次校验。`dist/` 不提交到版本控制。

## 发布门禁

```sh
make release-check
```

发布门禁要求 clean git worktree；请先提交本次源码，再运行该命令。`scripts/check-release.sh` 在 macOS/Windows 上执行：

1. 仓库秘密扫描。
2. `make check`（格式、vet、Go 测试、技能脚本、前端 lint/typecheck/Vitest/build、OpenAPI lint 与生成漂移）。
3. `make race`（`go test -race -count=1 ./...`）。
4. 独立服务真实进程冒烟（`scripts/smoke-server.sh`）。
5. 独立服务多平台打包与当前主机产物冒烟。
6. 当前主机 Wails 桌面打包、绑定漂移检查。
7. 用 `scripts/verify-release-artifacts.mjs` 校验 `dist/SHA256SUMS` 与每个 `RELEASE.json`。
8. 以 `FLANKER_WEBVIEW_APP_BIN` 指向 dist 中实际打包的 app 二进制运行真实 WebView 烟测（`scripts/webview-smoke.sh`），而不是只测 `build/bin` 的临时产物。

Linux 上运行该门禁只验证独立服务和通用检查；桌面构建与真实 WebView 烟测需要在 macOS 或 Windows 主机/CI 上执行。`make check` 可独立运行；`make smoke-server` 与 `make webview-smoke` 也可单独运行。

## CI 布局

`.github/workflows/ci.yml` 只在 pull request 上执行；同一分支的旧运行会被新提交取消。以下六个 job 是合入 `main` 前的必需检查：

- `Go (Linux)`：格式、vet、测试、race、秘密扫描、脚本语法与独立服务冒烟。
- `Go (Windows)`：全部内部包、`cmd/flanker-server` 和 `cmd/flanker-backup` 测试，不依赖 CGO。
- `Frontend`：lint、typecheck、Vitest、生产构建。
- `Desktop macOS`：原生 Wails 构建、技能同步校验、绑定漂移检查、dist 产物校验、从打包 app 运行 WKWebView 真实烟测与产物上传。
- `Desktop Windows`：原生 Wails 构建、绑定漂移检查、dist 产物校验、从打包 exe 运行 WebView2 真实烟测与产物上传。
- `OpenAPI`：Redocly 校验与生成客户端漂移检查。

macOS/Windows 桌面烟测不静默跳过：如果宿主 runner 无法提供交互式 WebView，对应 job 会以可诊断日志和非零退出码失败。

CI 先按改动区域裁剪：`ci/areas.yaml` 声明 backend、frontend、openapi、docs、desktop 五个区域与各自负责的路径，共享安装器的 `installer ci areas` 比较基线与当前提交后输出每个区域是否被改动。各 job 始终运行并上报成功，只有与区域无关的重步骤（编译、测试、打包、冒烟）按区域跳过；没有任何区域能归类的改动（例如 `.github/` 与 `release/` 目录）会命中兜底并让全部区域按全量执行。六个 job 的名称与必需检查保持不变。

## 发布管线

正式发布完全在 Flanker 仓库内完成：`.github/workflows/release.yml` 读取产品清单 `release/product.yaml`，在各自平台 runner 上构建产物，写入发布元数据，生成并**签名**更新 feed，最后创建 GitHub Release。

流水线分三个 job：

1. `plan`：解析版本（标签或手动输入，必须与 `wails.json` 的 `info.productVersion` 一致），按清单目标生成构建矩阵。
2. `build`：按矩阵在对应 runner 上执行清单声明的构建步骤，组装产物，写入 `RELEASE.json` 与 `SHA256SUMS`；有签名凭据时执行清单里的签名与公证步骤。
3. `publish`：合并各目标产物，校验发布树，生成并签名 `update-<channel>.json`；手动触发且 `publish=true` 时，用仓库自己的 `GITHUB_TOKEN`（`contents: write`）创建 GitHub Release 并上传附件。`publish=false` 时只做验证，不创建 Release。

发布脚本都在 `scripts/`：

- `release-plan.mjs`：解析版本、推导构建矩阵。
- `release-build.mjs`：构建单个目标，组装产物并写入发布元数据。
- `release-feed.mjs`：校验发布树，生成更新 feed 与根校验和，并签名 feed。
- `changed-areas.mjs`：按 `ci/areas.yaml` 判定改动区域，供 CI 裁剪任务。

发布目录布局：

```text
release-dist/
  macos-universal/
    flanker-<version>-macos-universal.dmg
    RELEASE.json
    SHA256SUMS
  windows-amd64/
    flanker-<version>-windows-amd64.msi
    RELEASE.json
    SHA256SUMS
  linux-amd64/
    flanker-server-<version>-linux-amd64.tar.gz
    RELEASE.json
    SHA256SUMS
  update-stable.json
  update-stable.json.sig
  SHA256SUMS
```

Release 附件固定包含：

- `flanker-<version>-macos-universal.dmg`、`flanker-<version>-windows-amd64.msi`、`flanker-server-<version>-linux-amd64.tar.gz`：各目标归档，文件名与清单的 `package.artifact` 一致，更新 feed 直接引用。
- `update-stable.json`：stable 渠道更新源，应用按它发现新版本并选择归档。
- `update-stable.json.sig`：更新源的 Ed25519 分离签名。
- `RELEASE-<target-id>.json`、`SHA256SUMS-<target-id>`：每个目标的发布元数据与校验和。GitHub Release 附件名唯一，因此按目标 id 加前缀。

发布约束：

- 只发布 stable 渠道：预发布版本在 `publish` job 被直接拒绝，`beta` 渠道等有真实预发布节奏后再开放。
- 附件名、目标、版本、SHA-256 与大小必须与 feed 一致，否则 `release-feed.mjs` 校验失败，Release 不会被创建。
- **更新 feed 必须签名**：feed 的 Ed25519 签名随 feed 一起发布，应用用内置公钥（`internal/updater/signing.go`）验签，验签失败一律拒绝更新。私钥放在仓库 secret `FLANKER_UPDATE_SIGNING_KEY`（base64 的 32 字节 Ed25519 seed），公钥随应用发布；轮换时先把新公钥加入应用，再切换签名密钥。
- 同一标签只发布一次；重跑前先删除已创建的 Release。
- `workflow_dispatch` 默认 `publish=true`；验证分支时传 `publish=false`，仍会执行构建、发布树校验和 feed 签名，但跳过 Release 创建。

职责边界：Flanker 自己负责版本解析、构建矩阵、打包、校验、更新 feed 签名与安装落地；安装器仓库不再参与发布，也不再随产品分发。

## 迁移期便携产物

`make package-*` 与 `scripts/package-release.sh` 仍产出便携 ZIP，供 CI 桌面冒烟和本地验证使用。便携产物默认使用正式版身份。显式指定测试版（`FLANKER_EDITION=beta`，或 `make package-macos-beta` / `make package-windows-beta`）时，产物改用独立身份：应用名 `Flanker(Beta)`、macOS bundle identifier `io.github.houbyte.flanker.beta`、数据目录 `flanker-beta`，因此不会与已安装的正式版本抢占同一个数据库或更新通道：

- `flanker-<version>-macos-<arch>.zip`：便携式 `.app`（测试版为 `Flanker(Beta).app`）、包内的 `Contents/Resources/updater/`（离线 `product.yaml`）及发布元数据。
- `flanker-<version>-windows-amd64.zip`：便携式 `flanker.exe`（测试版为 `Flanker(Beta).exe`）、`resources/updater/product.yaml`、离线 `product.yaml` 及发布元数据。
- `flanker-server-<version>.zip`：各目标平台的独立服务、`RELEASE.json` 和逐目标 `SHA256SUMS`；Linux 目标同时携带 `resources/updater/`。
- `SHA256SUMS`：上述 Release ZIP 的 SHA-256。

版本发布先将 `wails.json`、应用运行时、OpenAPI、npm 包与文档中的版本统一，再以 `release/*` PR 合入并创建 `v<version>` 标签。推送标签触发安装器发布管线；`workflow_dispatch` 执行相同的构建与校验，默认以输入版本创建标签与 Release，也可以设置 `publish=false` 只验证构建和发布树。

迁移期脚本的退役单列一轮评估：先让 CI 桌面冒烟切到安装器管线的 DMG/MSI 产物，再删除便携 ZIP 打包与相关校验。

## 秘密与日志边界

- `FLANKER_API_KEY` 只从环境读取，服务只保存 SHA-256 哈希，不写入日志、错误响应、数据库或备份。
- MCP 工具和 REST 错误响应使用稳定错误码，不返回 API Key、认证头、堆栈、SQL 或内部路径。
- `scripts/check-secrets.sh` 扫描 tracked + `--others --exclude-standard` 的未跟踪/未忽略源文件，区分 `grep` 退出 0（命中）、1（无命中）、其他（失败关闭）；覆盖高置信度凭据、未标记的长 Flanker API Key、被误纳入的 `.env`/密钥文件和被误跟踪的 `docs/drafts/`。
- `internal/releasecheck` 集成测试使用运行时 sentinel 验证日志、错误体、成功响应、认证存储 `%#v`、备份文件、OpenAPI 生成文件和稳定文档中不出现原始测试 API Key 或幂等键。
- `scripts/smoke-server.sh` 启动真实服务进程，扫描临时目录内全部文件（包括 `server.stdout`、日志、响应、数据库、备份和 rollback 目录），按 grep 0/1/其他退出码规则确认原始 API Key/幂等键不泄漏且扫描失败会关闭失败。
- `scripts/smoke-server.sh` 与备份命令不启用 shell tracing，避免把认证参数打印到 CI 日志。

更多运行安全边界见 [security-operations.md](security-operations.md)。
