# WebView 交互烟测

FLANKER 的正式桌面构建包含一个可选的 WebView 交互烟测。它只在显式设置环境变量时启用，使用临时数据目录，不向用户默认数据库写入任何内容。

## 启用方式

```sh
make webview-smoke
```

该命令在 macOS 或 Windows 上构建 Wails 应用，然后在真实 WKWebView/WebView2 中运行烟测。脚本会：

- 设置 `FLANKER_WEBVIEW_SMOKE=1`。
- 设置 `FLANKER_DATA_DIR` 为权限 `0700` 的临时目录。
- 运行结束后检查临时数据库已创建且权限为 `0600`。
- 根据应用进程退出码判断通过或失败；失败时退出非零。

可单独运行已构建应用：

```sh
export FLANKER_DATA_DIR="$(mktemp -d)"
chmod 700 "$FLANKER_DATA_DIR"
FLANKER_WEBVIEW_SMOKE=1 FLANKER_WEBVIEW_SMOKE_TIMEOUT=90 \
  ./build/bin/flanker.app/Contents/MacOS/flanker
```

Windows 使用 `build/bin/flanker.exe`。`FLANKER_WEBVIEW_SMOKE_TIMEOUT` 接受秒整数或 Go 时长（如 `90s`），默认 `90s`。可用 `FLANKER_WEBVIEW_APP_BIN` 指定已打包的应用可执行文件，并配合 `FLANKER_WEBVIEW_SMOKE_SKIP_BUILD=1` 直接验证发布产物。

## Go 与前端边界

- Go 侧在 Wails `OnDomReady` 时注册 `flanker:webview-smoke` 事件并注入内嵌脚本；脚本通过 `window.runtime.EventsEmit` 把 JSON 结果送回 Go。
- Go 侧验证报告包含全部检查且结果为真，然后结束进程；超时、解码失败或任一检查失败都会让 `desktop.Run` 返回错误，主程序以非零退出。
- 正常启动不注入脚本、不注册烟测监听、不创建烟测数据。
- 烟测数据是临时数据库中的真实 Todo；它不写在 React 组件里，也不进入生产数据目录。
- 组件仍不直接调用 `window.go` 或 `window.runtime`；运行时绑定只出现在 Wails 适配层和 Go 注入的烟测脚本中。

## 自动检查项

脚本在当前真实 WebView 中检查：

1. 本地核心连接就绪。
2. 中文输入组合期间按 Enter 不创建 Todo（IME composition guard）。
3. 组合结束后用 Quick Create 创建中文 Todo 和 `#标签`，并清空输入。
4. 收起全局导航、收起项目与会话栏，并在视图切换后保持持久化状态。
5. `⌘K` / `Ctrl+K` 打开命令面板，`Esc` 关闭；`⌘,` / `Ctrl+,` 打开设置。
6. 标签管理模态对话框打开、接收焦点，并由 `Esc` 关闭。
7. 创建足够条目后滚动 Todo 工作区，确认滚动位置改变。
8. 将窗口缩到 390px，确认窄屏模式和页面无水平溢出。

测试用临时数据目录可能包含新建 Todo，但不会写入生产 Workspace。

## CI 与诊断

CI 在 `macos-latest` 和 `windows-latest` 分别执行原生 Wails 构建与冒烟。两个任务都会打印操作系统信息；烟测日志输出 WebView 报告中的检查布尔值，不包含 Bearer Token 或其他 Secret。

如果托管 runner 没有可用的交互式 WebView/桌面会话，应用可能无法启动或无法收到脚本报告；该 job 会失败并保留应用标准错误日志，而不是静默跳过。检查要点：

- macOS：确认 runner 有图形会话，且 `build/bin/flanker.app/Contents/MacOS/flanker` 可执行。
- Windows：确认 WebView2 Runtime 可用，且 `build/bin/flanker.exe` 已生成。
- 超时：查看日志中的 `webview smoke failed before report`、`timed out` 或前端检查失败信息。

## 人工烟测清单

以下项目无法由脚本稳定模拟，发布前需在目标系统手动确认：

- 使用真实系统输入法输入中文，确认候选词选择、上屏、退格和组合期间 Enter 行为正常。
- 用鼠标/触控板拖动选择文本、拖拽选区、滚动惯性，以及高 DPI 缩放下的文字与控件命中。
- 在系统浅色/深色外观之间切换，确认界面实时跟随且无残留暗色/亮色表面。
- 开启系统“减少动态效果”，确认过渡和其他动效降级，界面无阻塞。
- 使用键盘 Tab/Shift+Tab 走完 Todo 创建、检查器、完成、撤销、标签弹窗和命令面板，确认焦点可见、焦点不丢失。
- 检查 macOS 菜单栏/关闭按钮与 Windows 窗口最小宽度 390px 下的实际布局。
