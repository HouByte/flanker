<!--
发布前替换所有 {{...}} 占位符；没有内容的小节直接删除。
发布附件应包含本版本实际生成的 DMG、MSI、Linux 服务包、update-stable.json 等文件。
-->

# Flanker {{VERSION}}

{{RELEASE_SUMMARY}}

## 本版重点

- {{HIGHLIGHT}}

## 修复与改进

- {{CHANGE}}

## 下载

请只从本仓库的官方 Releases 页面下载安装包。

| 平台 | 文件 | 说明 |
| --- | --- | --- |
| macOS | `flanker-{{VERSION}}-macos-universal.dmg` | Apple Silicon 与 Intel 通用安装包 |
| Windows | `flanker-{{VERSION}}-windows-amd64.msi` | 64 位 Windows 用户级安装包 |
| Linux | `flanker-server-{{VERSION}}-linux-amd64.tar.gz` | Linux x86_64 独立服务包 |

## 安装与系统提示

### macOS

如果 macOS 阻止打开应用，请先确认安装包来自官方渠道，再到“系统设置 → 隐私与安全性”中按提示允许打开。不要为来源不明的安装包关闭系统安全保护或执行终端命令。

### Windows

如果 Windows SmartScreen 提示“Windows 已保护你的电脑”，请先确认安装包来自官方渠道，并核对发布页提供的校验值（如有）。仅在确认来源可靠后，选择“更多信息 → 仍要运行”。不要为来源不明的安装包关闭 Windows 安全中心或 SmartScreen，也不要执行来源不明的命令。若系统提示签名无效、文件损坏或发布者异常，请停止安装并重新从官方渠道下载。

## 已知问题

- {{KNOWN_ISSUE}}

## 反馈

- 问题反馈：https://github.com/HouByte/flanker/issues
