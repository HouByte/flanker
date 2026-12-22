# FLANKER 开发指南

本文档记录 M0 工程骨架的本地配置、运行和检查方式。产品范围与架构边界以根目录 `README.md` 为准。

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

`frontend/wailsjs/` 是 Wails 自动生成的绑定目录。修改绑定到前端的 Go 方法或模型后，运行 `make build` 重新生成并提交生成结果。前端只通过 `frontend/src/workbench/wailsClient.ts` 对应的客户端接口访问 Wails，不在组件中直接调用生成方法。

## 检查

```sh
make check
```

`make check` 依次执行：

1. `gofmt` 格式检查
2. `go vet ./...`
3. `go test ./...`
4. 前端 `oxlint`
5. 前端 TypeScript 类型检查
6. 前端 Vitest 测试
7. 前端生产构建
8. OpenAPI 3.1 契约校验

也可以单独运行：

```sh
make fmt
make fmt-check
make vet
make test
make frontend-lint
make frontend-typecheck
make frontend-test
make frontend-build
make openapi-lint
```

前端测试位于 `frontend/src/**/*.test.tsx`，使用 Vitest 和 jsdom。OpenAPI 契约位于 `api/openapi/flanker.yaml`，由 Redocly CLI 按 `redocly.yaml` 校验。

## 运行时配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `FLANKER_DATA_DIR` | 用户配置目录下的 `flanker` | 本地数据目录，覆盖值会规范化为绝对路径 |
| `FLANKER_LOG_LEVEL` | `info` | 结构化 JSON 日志级别：`debug`、`info`、`warn` 或 `error` |

默认数据目录由 `os.UserConfigDir()` 推导：macOS 为 `~/Library/Application Support/flanker`，Windows 为 `%AppData%\flanker`，Linux 为 `$XDG_CONFIG_HOME/flanker` 或 `~/.config/flanker`。启动时以仅当前用户可访问的权限创建该目录。日志以 JSON 写入标准错误输出。

## 目录边界

```text
cmd/flanker/          可执行入口
internal/config/      环境配置与本地数据目录解析
internal/desktop/     Wails 桌面壳与绑定
internal/fault/       错误包装与原因链
internal/logging/     结构化日志
internal/webui/       编译后前端资源与嵌入声明
frontend/             React + TypeScript + Vite 前端
api/openapi/          OpenAPI 3.1 契约
```

## 持续集成

`.github/workflows/ci.yml` 在提交和合并请求上分别执行 Go 格式、静态检查与测试、前端 lint、类型检查、测试与构建，以及 OpenAPI 契约校验。CI 不执行生产数据库迁移。
