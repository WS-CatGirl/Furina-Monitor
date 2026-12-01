# Gitea 灾备：Homelab → 本机（WSL）

## 组成

| 组件 | 位置 | 作用 |
|---|---|---|
| `gitea-backup.sh` | WSL `/usr/local/bin/gitea-backup.sh` | dump 到 `/srv/docker/Furina-Gitea/backup/`，保留 7 份 |
| `gitea-backup.service/.timer` | WSL systemd | 开机 2 分钟后 + 每 6 小时 dump |
| `pull-latest.ps1` | Windows `C:\Users\White\.gitea-sync\` | 从 Homelab 拉最新 dump 到 `D:\Gitea-Backup\` |
| `restore-from-dump.ps1` | Windows `C:\Users\White\.gitea-sync\` | 用指定 dump 恢复本机 Gitea（停止→替换数据→导入 MySQL→启动） |
| 计划任务 `Gitea-Pull-Latest` | Windows 任务计划 | 每天 04:00 拉取（开机补跑） |

## 日常

```powershell
# 手动拉 Homelab 最新 dump
powershell -ExecutionPolicy Bypass -File C:\Users\White\.gitea-sync\pull-latest.ps1

# 灾备恢复（Homelab 挂了）
powershell -ExecutionPolicy Bypass -File C:\Users\White\.gitea-sync\restore-from-dump.ps1 -DumpFile D:\Gitea-Backup\gitea-dump-xxx.zip
```

## 实测（2026-12-02）

dump 2.3MB → 拉取 1 秒 → 恢复约 96 秒 → HTTP 200 → 仓库 HEAD `dd9eec8` 正确。

## 注意

- Homelab 侧定时 dump **尚未配置**（待做：systemd timer 每天 03:00 dump 到 `/home/samba/shared/Gitea-Backup/`）
- 本机恢复会 **清空本机 Gitea 当前数据**（MySQL 库 + 仓库），只保留 dump 里的内容
- dump 是 MySQL 版本（`gitea-db.sql`），恢复必须用 MySQL 容器
- `/data/git/.ssh` 需要 `chown -R 1000:1000`（历史坑，恢复脚本已含）
