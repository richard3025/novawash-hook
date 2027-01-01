# novawash-hook

NovaEmby 洗版通知中继：接收 NovaEmby 的「媒体洗版」（`library.version_changed`）Webhook，渲染成一张 Telegram 卡片推送到指定会话（可复用 Symedia 的 bot，让消息落在同一个会话里）。

除了 `library.version_changed`，也支持订阅 **`library.scan_completed`（扫描完成）** 来补发「同名覆盖」洗版通知：
文件名/路径没变、只是文件内容被换掉时 NovaEmby 不会发 version_changed，只会把条目算成「更新」。
中继收到扫描完成后，会拉该库条目的 `MediaSources` 指纹（大小/码率/流信息）跟上次记录比对，
指纹变了且路径没变 → 发一张洗版卡（画质相同就对比大小/码率）。路径变了的仍交给 `version_changed`，不重复发。
指纹状态保存在 `STATE_FILE`（默认是 `LOG_FILE` 同目录下的 `novawash-hook-state.gob`）。

- 镜像：`rcv587/novawash-hook`（Docker Hub，`linux/amd64` + `linux/arm64`）
- 标签：`latest` 跟随 main 分支；打 `v*` tag 时由 GitHub Actions 构建并发布语义化版本（如 `v1.0.0` → `1.0.0`）
- 纯 Go 标准库，无第三方依赖；运行内存约 10MB

单集洗版：

```
🔄 剧集 云初令 S01E09 谢府的瓜疯狂繁殖 洗版成功
📊 旧画质：2160p SDR
📊 新画质：2160p HDR
⭐ 评分：7.0/10
📚 类型：剧集
🎬 TMDB ID：310818
🎞️  IMDB ID：tt41427617
🕒 时间：2026-12-11 22:08:34
```

批量洗版（>10 集汇总成一张）：

```
🔄 剧集 不为人知的故事 洗版成功（12 集）
📺 集数：S01E05-E13、S01E16-E18
📊 画质：
   • 2160p DV → 2160p HDR（S01E05-E11）
   • 2160p SDR → 2160p HDR（S01E12-E13、S01E16-E18）
⭐ 评分：9.2/10
📚 类型：剧集
🎬 TMDB ID：292044
🕒 时间：2026-12-12 00:39:47
```

## 配置项（环境变量）

| 变量 | 必填 | 说明 |
|---|---|---|
| `BOT_TOKEN` | ✅ | Telegram 机器人 token |
| `CHAT_ID` | ✅ | 接收消息的会话 ID |
| `PROXY` | 视网络 | 连 Telegram 用的 HTTP 代理 |
| `NOVA_URL` | 可选 | NovaEmby 地址，取海报 / 集名用；不填则只发文字 |
| `NOVA_KEY` | 可选 | NovaEmby API Key |
| `AUTH_TOKEN` | 可选 | 填了则 `/hook`、`/logs` 必须带 `?token=<值>` |
| `PORT` | 可选 | 监听端口，默认 `8890` |
| `DEDUPE_SECONDS` | 可选 | 去重窗口，默认 `60` |
| `DRY_RUN` | 可选 | `1` = 只打印不发送 |
| `DELAY_SECONDS` | 可选 | 收到事件后延迟几秒再发，默认 0 |
| `BATCH_MODE` | 可选 | `auto`（默认）：≤`BATCH_SPLIT_MAX` 集每集一条，超过则汇总一张；也可 `split` / `summary` |
| `BATCH_SPLIT_MAX` | 可选 | `auto` 模式的阈值，默认 `10` |
| `SKIP_NO_COMPARE` | 可选 | `1` = 没有「旧→新」画质对照的事件不通知；默认 `0` 照发 |
| `STATE_FILE` | 可选 | 同名覆盖检测的指纹状态文件；默认取 `LOG_FILE` 所在目录的 `novawash-hook-state.gob` |
| `PUID` / `PGID` | 可选 | 运行身份，默认 `0`（root） |

## 在 NovaEmby 里加 Webhook

通知 → Webhook → 新建：

| 字段 | 值 |
|---|---|
| URL | `http://<NAS的IP>:8890/hook?token=<AUTH_TOKEN>` |
| 事件 | 勾 **媒体洗版**（`library.version_changed`）和 **扫描完成**（`library.scan_completed`） |
| 内容类型 | `json` |

## 接口

- `POST /hook` — 接收 NovaEmby webhook
- `GET /healthz` — 健康检查（含版本）
- `GET /logs?token=...&format=html` — 可视化日志页面（见下）
- `GET /logs?token=...&format=json` — 日志行 JSON（页面自动刷新用）
- `GET /logs?token=...` — 纯文本日志

### 日志页面（`format=html`）

- 仪表盘：KPI 卡片（已发送 / 今日 / 警告错误 / 运行内存）、运行状态与 uptime
- 默认显示 **洗版记录** 卡片：解析出剧集/电影、旧/新画质、评分、TMDB/IMDB、同名覆盖标记
- 筛选：剧集 / 电影 / 同名覆盖；搜索（剧名 / S01E05 / 时间）
- 「原始日志」视图：按级别上色（sent 绿 / warn 橙 / error 红 / skip 灰 / scan 暗），
  可按级别筛选；连续的 `[scan]` 扫描日志自动折叠成一组（可展开）
- 每 5 秒自动拉取（`format=json`），可暂停 / 立即刷新；健康状态每 30 秒刷新
- 内存环形缓冲 2000 行；更早的看日志文件
- `[sent]` 日志现在记录完整 caption（旧/新画质等），不再只有标题行

## 本地运行

```bash
BOT_TOKEN=xxx CHAT_ID=123 go run .        # 或 go build -o novawash-hook . && ./novawash-hook
```

本地部署用的 `docker-compose.yml` 不在仓库里（放在 NAS 上）。
