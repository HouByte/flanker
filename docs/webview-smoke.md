# WebView 交互烟测

Flanker 的正式桌面构建包含一个可选的 WebView 交互烟测。它只在显式设置环境变量时启用，使用临时数据目录，不向用户默认数据库写入任何内容。

## 启用方式

```sh
make webview-smoke
```

该命令在 macOS 或 Windows 上构建 Wails 应用，然后在真实 WKWebView/WebView2 中运行烟测。脚本会：

- 设置 `FLANKER_WEBVIEW_SMOKE=1`。
- 设置 `FLANKER_DATA_DIR` 为临时目录（Unix 上检查/收紧为 `0700`；Windows 依赖临时用户目录 ACL）。
- 设置 `FLANKER_WEBVIEW_PROFILE_DIR` 为临时 WebView profile 目录；Windows 使用 `WebviewUserDataPath` 指向该目录，退出后清理。
- 运行结束后确认临时数据库已创建（Unix 上检查 `0600`），并明确清理临时 profile 和 data 目录。
- 根据应用进程退出码判断通过或失败；失败时退出非零。脚本另有外部超时和进程终止清理，CI job 设置 `timeout-minutes`。

可单独运行已构建应用：

```sh
export FLANKER_DATA_DIR="$(mktemp -d)"
chmod 700 "$FLANKER_DATA_DIR"
FLANKER_WEBVIEW_SMOKE=1 FLANKER_WEBVIEW_SMOKE_TIMEOUT=90 \
  ./build/bin/flanker.app/Contents/MacOS/flanker
```

Windows 使用 `build/bin/flanker.exe`。`FLANKER_WEBVIEW_SMOKE_TIMEOUT` 接受秒整数或 Go 时长（如 `90s`），默认 `90s`；脚本层 `FLANKER_WEBVIEW_SMOKE_EXTERNAL_TIMEOUT` 默认 `150` 秒，在应用无法自行退出时终止并清理进程。可用 `FLANKER_WEBVIEW_APP_BIN` 指定已打包的应用可执行文件，并配合 `FLANKER_WEBVIEW_SMOKE_SKIP_BUILD=1` 直接验证 dist 发布产物。

## Go 与前端边界

- Go 侧在 Wails `OnDomReady` 时注册 `flanker:webview-smoke` 事件并注入内嵌脚本；脚本通过 `window.runtime.EventsEmit` 把 JSON 结果送回 Go。
- Go 侧要求 `report.ok=true`、全部必需检查 key 存在且为 true；缺项、空报告、额外 false、报告失败或 `ok` 为 false 都会拒绝，超时、解码失败或任一检查失败都会让 `desktop.Run` 返回错误，主程序以非零退出。
- Watchdog 在 `OnStartup` 立即启动，即使页面 ready 事件没有到达也会超时退出；脚本在 WebView 外还有独立外部超时。
- 正常启动不注入脚本、不注册烟测监听、不创建烟测数据。
- 烟测数据是临时数据库中的真实 Todo；它不写在 React 组件里，也不进入生产数据目录。
- 组件仍不直接调用 `window.go` 或 `window.runtime`；运行时绑定只出现在 Wails 适配层和 Go 注入的烟测脚本中。

## 自动检查项

脚本在当前真实 WebView 中检查：

必需检查集合如下，共 22 项：

1. `connection_ready`：本地核心连接就绪。
2. `platform_shell`：`Environment()` 返回的平台与工作台 `data-platform` 壳一致，只接受 macOS 或 Windows 桌面宿主。
3. `platform_brand_visibility`：macOS 隐藏 F 与 Flanker 品牌，Windows 在展开态保留品牌。
4. `panel_left_icon`：全局导航收起/展开按钮与命令面板的分栏操作使用同一个无箭头 `panel-left` 图标且不旋转。
5. `window_controls_presence`：仅 Windows 渲染最小化、最大化/还原和关闭三枚 SVG 窗口按钮；macOS 不渲染。
6. `composition_guard`：中文输入组合期间按 Enter 不创建 Todo。
7. `quick_create_unicode`：组合结束后 Quick Create 创建中文 Todo 和 `#标签`，并清空输入。
8. `tag_filter`：用真实 `#冒烟` 标签筛选 Todo、验证结果并清除筛选。
9. `drag_pointer_selection`：验证 WebView 的 pointer、drag 和文本 Selection/Range 事件链路（产品暂时没有拖拽排序，但事件链不能静默跳过）。
10. `nav_collapse_persistence`：全局导航收起状态持久化。
11. `settings_pane_persistence`：设置分类栏收起/展开状态跨关闭与重开设置保持，并校验当前可用导航只包含「待办」、设置分类只包含「常规」，且设置页为单列并展示 MCP 开关与 API Key。
12. `shortcut_meta_k`：`⌘K` 打开命令面板。
13. `shortcut_ctrl_k`：`Ctrl+K` 打开命令面板。
14. `shortcut_meta_comma`：`⌘,` 打开设置。
15. `shortcut_ctrl_comma`：`Ctrl+,` 打开设置。
16. `command_palette_escape`：命令面板由 `Esc` 关闭。
17. `dialog_escape`：标签管理模态对话框接收焦点并由 `Esc` 关闭。
18. `scrolling`：创建足够条目后滚动 Todo 工作区，确认滚动位置改变。
19. `window_resize`：`WindowSetSize(390, 700)` 必须存在并生效，确认窗口缩到 390px、导航为窄屏状态、rail 宽度不超过 61px；缺失 API 直接失败。
20. `responsive_390_no_overflow`：390px 下页面无水平溢出且 rail 宽度受约束。
21. `settings_pane_escape`：390px 窄屏下设置分类栏以覆盖层打开，`Esc` 关闭面板并移除遮罩。
22. `preferences_restored`：脚本开始前保存 `flanker.workbench.preferences.v1` 原始值，结束或失败后恢复并校验。

测试用临时数据目录可能包含新建 Todo，但不会写入生产 Workspace。

## CI 与诊断

CI 在 `macos-15-intel` 和 `windows-latest` 分别执行原生 Wails 构建与冒烟。两个任务都会打印操作系统信息；烟测日志输出 WebView 报告中的检查布尔值，不包含 API Key 或其他 Secret。

如果托管 runner 没有可用的交互式 WebView/桌面会话，应用可能无法启动或无法收到脚本报告；该 job 会失败并保留应用标准错误日志，而不是静默跳过。检查要点：

- macOS：确认 runner 有图形会话，且 `build/bin/flanker.app/Contents/MacOS/flanker` 可执行。
- Windows：确认 WebView2 Runtime 可用，且 `build/bin/flanker.exe` 已生成。
- 超时：查看日志中的 `webview smoke failed before report`、`timed out` 或前端检查失败信息。

## 人工烟测清单

以下项目无法由脚本稳定模拟，发布前需在目标系统手动确认：

自动烟测用合成 DOM 事件验证事件链，不等同于人工系统手势；以下项目仍需在目标系统确认：

- 使用真实系统输入法（中文 IME）输入，确认候选词选择、上屏、退格和组合期间 Enter 行为正常。
- 用真实鼠标/触控板进行拖动、文本选择、拖拽选区和滚动惯性，以及高 DPI 缩放下的文字与控件命中；脚本的合成 pointer/drag/selection 事件不替代这些系统手势。
- 在系统浅色/深色外观之间切换，确认界面实时跟随且无残留暗色/亮色表面。
- 开启系统“减少动态效果”，确认过渡和其他动效降级，界面无阻塞。
- 使用键盘 Tab/Shift+Tab 走完 Todo 创建、检查器、完成、撤销、标签弹窗和命令面板，确认焦点可见、焦点不丢失。
- 在 macOS WKWebView 上确认原生红绿灯与分栏按钮在展开、60px 收起和 390px 窄屏下始终位于同一行且不重叠，并确认原有关闭后保留 Dock 图标的行为。
- 在 Windows WebView2 上确认无标题栏窗口仍保留 DWM 圆角、阴影和 1px 外轮廓，边缘可缩放，顶栏空白区可拖动和双击最大化/还原，右上角按钮可最小化、最大化/还原并关闭到托盘；Win+方向键、Win+Z 和拖边贴靠保持可用。
- 在浅色、深色和跟随系统三种主题下缩放或最大化窗口，确认 WebView 背景同步且不闪白边；在 100%/150%/200% DPI 下检查窗口按钮、标题和操作不重叠。
- 在真实 Windows WebView2 和 macOS WKWebView 窗口上确认 390px 最小宽度、标题栏/关闭按钮和临时 profile 清理；真实 Windows 实机行为不能仅由 macOS 本地烟测替代。
