# 备份与恢复

本文说明 FLANKER 本地数据库的在线备份、离线校验和离线恢复边界。恢复命令会替换完整数据库，桌面端和独立服务必须先停止。

## 适用范围

- 备份对象是 `FLANKER_DATA_DIR` 下的 `flanker.db`，包含 Workspace、Todo、标签、关联、活动、Outbox、提醒投影、能力幂等结果和审计元数据。
- Bearer Token 只存在于进程内哈希存储中，不写入数据库或备份；备份仍包含用户 Todo 内容，必须按敏感数据保护。
- 备份与恢复只由本机命令执行，不支持网络文件系统（NFS、SMB 等）。
- 当前版本只预置默认 Workspace；恢复不会改变 Workspace 解析规则。

## 备份文件格式

备份是一个单文件容器，扩展名为 `.flanker-backup`：

1. 8 字节魔数 `FLNBK001`。
2. 4 字节大端序 JSON 元数据长度。
3. JSON 元数据：格式版本、数据库 schema 版本、SQLite 快照字节数、快照 SHA-256、创建时间（UTC 毫秒）和 `producer`。
4. 与元数据长度和校验和一致的 SQLite 快照字节。

创建过程先在源数据库上执行非阻塞 passive WAL checkpoint，再通过 SQLite `VACUUM INTO` 生成一致性快照。快照包含查询时已提交的 WAL 内容，因此不需要先复制主文件或停止桌面端。最终容器以 `0600` 独占创建；显式目标已存在时拒绝覆盖。

## 命令行

构建或直接运行：

```sh
go build -o flanker-backup ./cmd/flanker-backup
```

创建备份：

```sh
./flanker-backup create --data-dir "$HOME/Library/Application Support/flanker"
```

省略 `--output` 时写入 `<data-dir>/backups/flanker-<UTC 时间戳>.flanker-backup`，目录权限为 `0700`。显式输出：

```sh
./flanker-backup create \
  --data-dir "$HOME/Library/Application Support/flanker" \
  --output "/path/to/flanker-backup-2026-12-23.flanker-backup"
```

校验备份（不修改备份和当前数据库）：

```sh
./flanker-backup verify /path/to/backup.flanker-backup
```

校验包括容器头、元数据、快照大小、SHA-256、SQLite `integrity_check`、外键检查、schema 版本和必需表/列。比当前二进制更新的 schema 会被拒绝。

恢复（先停止 `flanker` 和 `flanker-server`）：

```sh
./flanker-backup restore \
  --data-dir "$HOME/Library/Application Support/flanker" \
  /path/to/backup.flanker-backup
```

也可以用 `--db /path/to/flanker.db` 显式指定目标数据库。命令会向标准错误输出必须离线的提示；它不会尝试在运行中的桌面端或服务上热替换数据库。

## 恢复流程

恢复按以下顺序执行，任何校验失败都不会改动现有数据库：

1. 校验备份容器和 SHA-256。
2. 将快照解压到目标目录下的私有暂存目录（`0700`），验证 SQLite 完整性和必需 schema。
3. 如果备份 schema 更旧，在暂存副本上执行嵌入迁移，迁移失败只丢弃暂存副本。
4. 从权威表重建 Todo 全文检索投影（FTS5），并重建提醒投影；已经触发过的提醒历史会保留，未触发提醒恢复为待触发。
5. 如果目标数据库存在，在目标同目录建立 `*.rollback-<UTC 时间戳>` 目录（`0700`）：
   - 尝试生成 `current.flanker-backup` 作为当前数据库的可校验备份。
   - 将当前 `flanker.db`、`flanker.db-wal`、`flanker.db-shm` 原子移动到回滚目录，保留原始文件。
6. 删除目标位置遗留的 WAL/SHM，原子替换数据库文件，设置 `0600`。
7. 重新打开目标数据库，检查 schema 版本、必需表和 SQLite 完整性；任意步骤失败都会恢复回滚目录中的原文件。
8. 成功后保留回滚目录，供用户在确认结果后手动清理。

恢复后的数据库会被迁移到当前二进制支持的最新 schema；`restore` 输出会报告 `migrated`、`search_rebuilt`、`reminders_rebuilt` 和回滚路径。

## 失败与演练

- 损坏、截断、陌生 schema、缺失必需表或校验和错误的备份会在暂存阶段被拒绝，现有数据库保持字节级不变。
- 替换后的完整性校验失败时，原数据库会从回滚目录移回原路径，不会留下半替换状态。
- 迁移失败只影响暂存副本，原数据库和回滚副本仍可用。
- 如果当前数据库已经损坏到无法创建一致性备份，恢复仍会保留原始主文件和 sidecar 文件，至少可以从回滚目录人工取证或恢复。
- 恢复完成后先运行 `flanker-backup verify` 校验备份本身，再启动桌面端或独立服务，确认 Todo 搜索、标签、活动、关联和提醒状态。

## 自动化覆盖

`internal/backup` 的测试覆盖：

- 活动 WAL 写入后立即备份，包含最新 Todo、标签、活动、关联、提醒和 Outbox。
- 修改/软删除后恢复，事实回到备份时状态。
- FTS 检索重建与提醒投影可重复重建。
- 旧 schema 备份（v4）恢复到最新 schema 并回填 Workspace Outbox 序列。
- 损坏备份、陌生备份、较新 schema 备份被拒绝，目标数据库不变。
- 安装后注入失败时回滚到原数据库。
- 备份、数据库和回滚目录权限。

`cmd/flanker-backup` 另有 `create`、`verify`、`restore` 命令流测试。
