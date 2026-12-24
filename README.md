<div align="center">

<img src="web/public/logo.svg" width="88" height="88" alt="lynol" />

# lynol — 智能安全治理平台

lynol — Intelligent Security Governance Platform

AI 驱动的安全评估与漏洞全生命周期治理平台。

</div>

---

已有部署升级时，请先保留原数据库名、数据库用户、数据卷及配置文件。新版本固定登录名为 `lynol`，沿用原密码，升级后需要重新登录。浏览器中的列表偏好会恢复默认值。使用 Compose 时请沿用原项目名，并在 .env 中显式设置原 POSTGRES_USER 和 POSTGRES_DB，新应用服务名为 `lynol`。旧版二进制首次升级需同时替换启动脚本及程序。

## 截图预览

| 仪表盘（总览 / Token 消耗 / 活动流） | 任务列表 |
| :---: | :---: |
| ![仪表盘](screenshots/dashboard.png) | ![任务](screenshots/tasks.png) |

| 任务 · 执行过程（会话 / 工具调用） | 探索链路 |
| :---: | :---: |
| ![执行过程](screenshots/sessions.png) | ![探索链路](screenshots/graph.png) |

| 发现 | 资产 |
| :---: | :---: |
| ![发现](screenshots/findings.png) | ![资产](screenshots/assets.png) |

| 资产覆盖图（力导向布局 · 已测高亮 · 节点折叠展开） |
| :---: |
| ![资产覆盖图](screenshots/assets_test.png) |

| 流量录制 | 人在环路对话 |
| :---: | :---: |
| ![流量](screenshots/traffic.png) | ![对话](screenshots/chat.png) |

| Agent 管理 | LLM 配置 |
| :---: | :---: |
| ![Agent](screenshots/agents.png) | ![LLM](screenshots/llm.png) |

| 拦截审批 | 后端日志 |
| :---: | :---: |
| ![拦截](screenshots/intercept.png) | ![日志](screenshots/logs.png) |


---

## 审批记录详情

全局「审批记录」、任务内「拦截审批」及对话中的审批卡片均支持展开查看详情。展示结构参考
[AegisHook 的审批详情组件](https://github.com/RuoJi6/AegisHook/blob/main/web/src/components/CallDetail.vue)，沿用 lynol 的组件和主题：


## 资产同步（ScopeSentry）

支持从 [ScopeSentry](https://github.com/Autumn-27/ScopeSentry) 直接同步资产数据，免去重复收集：

- 在「**资产同步**」页填 ScopeSentry 的地址与 API Key，接入数据源；
- 按**项目**或**任务**维度选择要同步的目标与资产类型（域名 / 子域 / IP / 端口 / 站点 / 端点…）；
- 一键导入并按公司资产范围归并，直接进入 lynol 的资产图供 agent 探索使用。

---

## 任务报告导出

在「任务详情 → 报告」选择 **网页 HTML** 或 **Word 文档**，点击「导出报告」即可下载。HTML 包含封面、风险统计、可跳转目录和漏洞卡片；Word 包含封面、测试范围、摘要、漏洞索引及分页详情，可继续编辑。

「报告信息」可填写标题、编制单位、编制人和报告日期；留空时使用任务名称和导出当天日期。填写的信息仅用于当前页面的导出，不修改任务。

- 默认导出该任务自身的有效漏洞：排除误报、重复和已忽略项，保留已修复项并显示当前状态；可勾选包含排除项。
- 导出读取完整任务记录，不受列表分页影响；复测任务展示的来源任务只读漏洞不并入本任务报告。
- 描述、影响、复现及 PoC、整改建议取自已有漏洞记录。缺失内容标为「未记录」，未识别的章节保留在详细记录中。导出不会调用模型补写结论、记录下发时间或发送通知。
- Markdown 中的图片保留说明和地址，不自动抓取或嵌入外部图片。两套模板均不携带示例报告的客户数据。

## 安装

> 依赖数据库 **PostgreSQL**；探索需配置 **LLM**（`ANTHROPIC_API_KEY` 或 `OPENAI_API_KEY`，也可在 UI 里配）。
>
> 本仓库源码地址：<https://github.com/lynolz163/lynol>。

### 方式一：一键安装脚本（推荐）

```bash
git clone https://github.com/lynolz163/lynol.git
cd lynol
./install.sh
```

脚本会：检测 / 自动安装 Docker → 让你选 **① 全部 Docker** 或 **② 本地编译运行**：

- **① 全部 Docker**：填一个 Postgres 密码（可回车随机）→ 自动写 `.env` → `docker compose up -d`。
- **② 本地运行**：选数据库（连已有 / 用 Docker 起一个）→ 生成 `config.json` → `go` 编译内嵌单二进制 → 启动。

装好后打开 **http://localhost:8787**（首次进入 `/setup` 设置管理员密码）。

### 方式二：Docker Compose（手动）

```bash
git clone https://github.com/lynolz163/lynol.git
cd lynol
cp .env.example .env          # 填 POSTGRES_PASSWORD、可选 ANTHROPIC_API_KEY
docker compose up -d          # 拉取 ghcr.io/lynolz163/lynol 镜像 + postgres
# → http://localhost:8787
```

> 上面的 Git 地址负责获取源码与 Compose 文件；Compose 默认从 GitHub Container Registry 拉取 `ghcr.io/lynolz163/lynol` 镜像。首次发布后，请确认该 GHCR 包设为公开，否则使用者需要先登录 GHCR。

镜像已含常用工具（ripgrep/curl/vim/npm/nmap…）；`./skills` 与 `./data` 以绑定挂载持久化。

远程 MCP 可在系统设置中选择 `http`（Streamable HTTP）或 `sse`（旧版 SSE）。
旧版 SSE 服务通常使用 `GET /sse` 建立事件流，再通过服务返回的
`/message?sessionId=...` 接收 JSON-RPC 请求；配置时将 URL 填为 `/sse`，请求头按
`Authorization=Bearer <token>` 填写。

### 方式三：下载预编译二进制（Releases）

到 [Releases](https://github.com/lynolz163/lynol/releases) 下载对应平台的 zip，解压后得到 `lynol` + `start.sh`（Windows 为 `start.bat`）+ `skills/` + `config.example.json`：

```bash
cp config.example.json config.json   # 填好 database 连接
./start.sh                           # → http://localhost:8787
```

> 请用 `start.sh` / `start.bat` 启动，而不是直接跑 `./lynol`。它是个守护脚本：程序退出后按退出码决定是否重新拉起，**页面上的[一键更新](#方式一页面一键更新推荐)靠它完成换装**。直接运行 `./lynol` 时更新完就不会被拉起了。
> 后台常驻：`nohup ./start.sh >lynol.log 2>&1 &`。

### 方式四：从源码编译单二进制

```bash
./build.sh --local
./start.sh
```

本地构建会写入当前 Git 版本。检出干净的正式标签时，设置页可比较新版本；有未提交修改或处于标签之间时，设置页会显示开发构建。安装了 npm 时会嵌入前端。

### 方式五：构建跨平台 Release 压缩包

`build.sh` 会先构建并嵌入前端，再使用 Go linker 去除调试信息，并将发布文件压缩为 zip。Release 模式默认生成 Linux amd64/arm64、macOS amd64/arm64 和 Windows amd64 的 zip 包：

```bash
./build.sh --release
# 产物：dist/lynol-0.3.3-*.zip
```

UPX 自解压二进制可能与部分 Linux 内核、虚拟化环境或安全策略不兼容，因此默认不启用。可用 `LYNOL_TARGETS` 自定义目标；确认目标运行环境兼容时，可显式传入 `--upx` 进一步缩小二进制：

```bash
LYNOL_TARGETS=linux/amd64,windows/amd64 ./build.sh --release
./build.sh --target linux/amd64 --upx
```

---

## 更新升级

> 升级只换程序、不动数据：Postgres 数据卷 `pgdata`、`./data`（jwt.key / SQLite 等）、`./skills` 都会保留。**数据库迁移无需手动执行**——`lynol` 每次启动会幂等重跑 `schema.sql`（含 `ADD COLUMN` / `CREATE INDEX IF NOT EXISTS`），即“重启即迁移”。升级前仍建议先备份 `./data` 与数据库。

### 本分支的发布与更新源

设置页从 [lynolz163/lynol Releases](https://github.com/lynolz163/lynol/releases) 检查版本并下载当前平台的安装包和校验文件。正式分支版本使用 `v0.3.15-lynol.10` 这样的标签，同一基础版本按末尾修订号的数值比较。

公开 Release 可以匿名下载。需要提高 GitHub API 配额时，可为后端设置可选的 `LYNOL_UPDATE_GITHUB_TOKEN`，仅授予本仓库读取权限。Compose 从本地 `.env` 传入变量，直接运行 `start.sh` 时从进程环境读取。

旧二进制自带旧更新器。首次切换时，需从本仓库安装含新更新器的 [Release 安装包](https://github.com/lynolz163/lynol/releases) 或 `ghcr.io/lynolz163/lynol` 对应版本镜像。随后即可在设置页检查本分支的新版本。

### 方式一：页面一键更新（推荐）

在 **系统配置** 页（侧边栏「系统配置」→ `/system/settings`）的**版本与更新**卡片里，可以直接检查并安装新版本，无需登录服务器。

点「更新」后：下载当前平台的发布包 → 比对 Release 的 `SHA256SUMS` → 用 `-h` 冒烟测试新二进制 → 暂存为 `lynol.new` → 程序退出，由 `start.sh` / `start.bat` 重新拉起并完成换装。页面会自动等到新版本上线后刷新。

- **失败不会留下坏程序**：校验或冒烟不通过就丢弃暂存件、继续跑当前版本；换装后的新版若连续 3 次启动失败，会自动回滚到 `lynol.old`（失败的那个留作 `lynol.failed` 供排查）。
- **随时可回退**：上一版本保留为 `lynol.old`，卡片上有「回滚到上一版本」。注意数据库结构不会回退。
- **更新会中断正在运行的任务**——更新即重启，请在空闲时进行。
- **开发构建不给更新**：版本号是 `dev` 或 `git describe` 带后缀时禁用，避免正式版覆盖掉本地调试的二进制。
- **Docker 下只换程序、不换镜像**：镜像里的 playwright / nmap 等工具链不会跟着升级，且 `docker compose up -d` 重建容器后会退回镜像自带的版本。要连镜像一起升级仍请用 `docker compose pull lynol && docker compose up -d lynol`。
- 访问 GitHub 需要代理时，在同一页面配置**全局代理**即可，更新链路会走它。更新只从 GitHub 域名下载并强制 HTTPS。

### 方式二：一键更新脚本

```bash
cd lynol
./update.sh
```

脚本先可选 `git pull` 拉取最新代码，再让你选 **① Docker 更新** 或 **② 本地编译更新**（与 `install.sh` 对应）：

- **① Docker**：可指定目标镜像 tag（回车沿用 `.env` 的 `LYNOL_TAG`，缺省 `latest`）→ `docker compose pull` → `docker compose up -d`（换新镜像重启即自动迁移）。
- **② 本地**：重建前端静态产物 → 重新编译 `./lynol`（完成后重启进程生效）。

### 方式三：Docker Compose（手动）

```bash
cd lynol
git pull --ff-only https://github.com/lynolz163/lynol.git main  # 更新 compose / 脚本（可选）
# 指定版本：在 .env 设 LYNOL_TAG=v0.2.0；不设则用 latest
docker compose pull lynol
docker compose up -d lynol     # 换新镜像重启 → 自动迁移 schema
docker image prune -f          # 清理旧镜像（可选）
```

### 方式四：预编译二进制（Releases）

到 [Releases](https://github.com/lynolz163/lynol/releases) 下载新版本 zip，停掉旧进程后覆盖 `lynol` 与 `skills/`（保留你的 `config.json` 与 `data/`），重启即可：

```bash
cp -r <解压目录>/skills ./ && cp <解压目录>/lynol ./
./start.sh
```

### 方式五：从源码编译

```bash
git pull --ff-only https://github.com/lynolz163/lynol.git main
./build.sh --local
# 重启 ./start.sh
```

---

## 配置

**数据库**（`config.json`，或用环境变量 `LYNOL_PG_DSN` 覆盖）：

```json
{
  "database": {
    "host": "127.0.0.1", "port": 5432,
    "user": "lynol", "password": "yourpass",
    "dbname": "lynol", "sslmode": "disable"
  }
}
```

**LLM**：`export ANTHROPIC_API_KEY=sk-...`（或 `OPENAI_API_KEY`），也可在 UI 的「LLM 配置」页填写。
可选：`LYNOL_LLM_PROVIDER` / `LYNOL_LLM_MODEL` / `LYNOL_LLM_BASE_URL` / `LYNOL_LLM_PROXY`。

**并发**：每个任务的 work agent 数在「系统设置」里配置（默认 3）。

**常用参数**：`./start.sh -addr :8787 -proxy :8788`（`-addr` 前端+API，`-proxy` 流量录制代理）。启动脚本会把参数原样透传给 `lynol`。

### 反向代理部署（HTTPS / 只开放 443）

前端和 API/SSE 都由同一个后端端口（默认 `:8787`）提供，实时活动流默认走**同源**地址，因此**无需配置 `NEXT_PUBLIC_SSE_BASE`**，公网只开放 443、把 8787 留在内网即可。

SSE 是长连接 + 持续推送，反代**必须关闭缓冲**，否则浏览器能连上却收不到事件（表现为活动流一直转圈）。Nginx 示例：

```nginx
server {
    listen 443 ssl;
    server_name your.domain.com;
    # ssl_certificate / ssl_certificate_key ...

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;

        # SSE 关键项：关缓冲、长超时、HTTP/1.1
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
    }
}
```

> 仅当 SSE 需要走与页面不同的来源（如独立子域）时，才在**构建期**设置 `NEXT_PUBLIC_SSE_BASE`（该变量在 `next build` 时固化进静态包，容器运行时再设无效）。

---



## 开发

### 手动漏洞复测

任务详情的「复测」页签可分页选择本任务的漏洞、查看历次结论和证据，并手动发起复测。启动后保留当前页签，显示转圈图标和「复测中」；确认修复后同步更新漏洞状态。

在漏洞列表每行操作区点击「复测」，或在漏洞详情的「漏洞复测」区域点击「发起复测」，填写可选的修复版本、测试条件或限制，系统会创建独立的复测 Agent 会话，启动后保留当前页面。列表的平铺、按任务分组和资产视图均支持该入口；复测运行时显示转圈图标和「复测中」，需要查看时点击进入对应会话，结束后恢复「复测」。复测无需重新启动原扫描任务，结论分为「仍可复现」「已修复」「无法确认」，每次的结论、证据和会话链接保存在漏洞详情中。

新版后端首次启动会预置可编辑的「漏洞复测」（`retester`）Agent，可在 Agent 管理中配置提示词、LLM、运行预算和工具。默认使用其绑定的 LLM，未绑定则使用全局激活配置。复测会话成功完成且结论为「已修复」时，系统自动将漏洞处置状态改为「已修复」；已关闭的漏洞再次复测并确认「仍可复现」时，重新进入「已确认」状态。执行中、失败、停止或无法确认时保留原状态。原始证据和报告始终保留。也可在状态下拉菜单中手动选择「已修复」。同一漏洞正在复测时复用已有会话，停止、失败或服务重启后可重新发起。

任务归档包 v4 会保存每轮已结束复测的备注、证据快照、结论、起止时间及原会话关联。还原后可在漏洞详情查看，原会话仍存在时可打开。请先结束进行中的复测再归档。v1 至 v3 旧包还原后，漏洞详情按原复测编号读取同库保留的流转记录，并核对原会话创建记录及结构化工具回执，显示可证实的时间、结论、备注和证据。已还原的旧任务也适用。未留存的信息标为未知；只有明确完成并确认修复的轮次才计入确认修复时间。漏洞报告导出和流量关联仍独立处理。演示模式只生成明确标注的模拟记录，不请求真实目标。

### 旧版本治理数据核对与补录

使用新版二进制的 `history-repair` 子命令可直接连接现有数据库。它沿用 lynol 的数据库配置，也可通过 `LYNOL_PG_DSN` 明确选择目标库。命令独立运行，默认以只读连接输出 JSON 预览。

```bash
./lynol history-repair retests
./lynol history-repair mail
./lynol history-repair reports -kind weekly -from 2026-11-30 -to 2026-12-06 -scope all
```

- **复测**：仅盘点缺少原始明细的轮次及其留存证据。旧任务还原后，详情页自动显示可追溯字段和缺失项。
- **邮件**：核对已成功投递的回执和当时的漏洞清单。`mail -apply` 可补写缺失的发送历史；相同回执重复运行只记一次。缺证和相互矛盾的记录会列原因供核对。
- **历史周报/月报**：指定完整且已结束的自然周或自然月，以北京时间为准。可选 `-scope all`（全局）、`-scope unassigned`（未归属部门）或 `-department ID`。预览逐期列出已有报告和快照缺口。确认预览后，同一条命令附加 `-apply -actor "经办人姓名"`，可把符合条件的期间保存到报告历史，供查看和导出。记录保留补报来源，未知存量保留为未知。历史补报独立于定时投递，无邮件重发。

### 漏洞治理

侧栏「漏洞治理」支持按日期、严重等级、业务线和负责人筛选，查看新增、关闭、待处置存量、逾期数量、SLA 达标率、阶段耗时的平均值与 P90、复测不通过率及账龄；趋势可以按日、周、月展示。SLA 从首次发现起按自然日计时，默认严重 3 天、高危 7 天、中危 30 天、低危 90 天，可在页面修改。

漏洞详情中的「流转历史」持续追加发现、下发、开发反馈修复、复测和状态变更记录。重复点击同一轮节点不会改写时间；复测仍可复现或关闭后重开，可以记录新一轮下发和修复反馈，之前的记录会保留。单条与批量操作使用相同规则。当前系统使用共享管理员身份，操作来源显示为管理员、发现漏洞的 worker 或复测 Agent。

记录「漏洞下发」或「开发反馈修复」时，可在弹窗手动填写实际发生时间，也可点击「使用当前时间」，均按北京时间精确到秒。批量操作对所选漏洞使用同一时间，并跳过本轮已有记录；若任一待记录漏洞的时间早于发现 / 本轮重开，或下发晚于开发反馈修复，则整批不保存。未来时间不接受。补录历史节点后，点击「更新统计」或等待定时汇总即可重新计算阶段时效；历史日仍使用当日 SLA 规则，已生成的周报 / 月报快照保持原样。 补录已封存日期时，会为受影响日期及后续时效样本生成新的日快照版本，旧版本保留；已生成的报告继续引用原版本，新生成报告使用更新后的统计。

升级启动时自动创建 `finding_history` 与 `daily_vuln_stats`，按已有时间字段和复测记录回填一次历史。旧数据没有原始状态变更时间的，只记录当前状态基线，不补造关闭时间；历史采集开始前的存量、逾期、账龄显示为未知。回填不会恢复旧版本已经覆盖或丢失的记录。

统计在启动时、每天北京时间 00:05 和点击「更新统计」时生成，页面读取日汇总表。当天数据是截至汇总时刻的快照，已完成的历史日快照保留当时规则。关闭次数按进入「已修复 / 已处理」计算，重开后再次关闭会再次计数；复测不通过率为「仍可复现 /（仍可复现 + 已修复）」，中止、失败及无法确认另列。P90 使用所选期间的全部有效阶段样本计算。任务归档保留同一数据库中的轻量流转记录，跨库恢复仍需数据库备份。

漏洞详情可填写业务线、负责人或团队，漏洞列表支持勾选后批量分配；清空字段表示未分配。归属变化会追加历史记录。治理页可切换业务线与负责人对比，展示存量、逾期、期间关闭、SLA 达标率及闭环平均值 / P90。期间事件计入事件发生时的归属，期末存量计入期末归属，转交漏洞不会重写旧日快照。

「周报 / 月报」可以手动生成上一个完整自然周或自然月的报告，并与前一期比较。报告内容保存为快照，同一类型、期间和筛选范围重复生成会返回同一份报告。报告历史保留生成时间、投递状态与失败原因，失败的投递可手动重试。

定时推送默认关闭。先在「系统 → 通知推送」添加并启用邮件或企业微信渠道，再在治理页选择接收渠道、发送时间和筛选范围，启用并保存计划。周报默认周一 09:00、月报默认每月 1 日 09:00，均按北京时间；月报支持每月 1 至 28 日。后台每分钟检查一次，服务在当前周 / 月内重启后会补发该期尚未入队的报告。报告只发送到计划选中的渠道，沿用现有通知重试及速率限制，不受该渠道实时 / 摘要模式影响。邮件和企业微信中的报告链接使用通知设置里的站点访问地址。

「导出 Excel」生成包含指标总览、趋势、阶段时效、业务线与负责人、逾期 TOP20、统计口径六个工作表的 `.xlsx` 文件。点击「PDF / 打印」打开独立报告页，再选择「打印 / 保存 PDF」并在浏览器打印窗口保存为 PDF；报告页也可导出 Excel。导出沿用当前日期及筛选条件，保存的周报 / 月报导出其原始快照。预览模式只展示示例数据与模拟渠道，不会实际发送消息。

### 业务线与负责人

系统菜单的「业务线与负责人」集中维护业务线、人员和团队。业务线可设置主负责人、备份负责人、开发团队、邮件 / 企业微信通知渠道，以及继承全局或自定义的 SLA。通知渠道复用「通知推送」中的配置，仍遵循渠道的事件和等级筛选；未指定渠道时沿用全局推送。

新漏洞根据关联资产的域名（支持 `*.example.com` 子域名）或 IPv4 / IPv6 CIDR 规则自动归属，并选择可用的主负责人、备份负责人或兜底人员。匹配多条业务线时保留未归属，页面显示冲突数量；「按规则归属」可处理已有未归属的待处置漏洞。手动分配支持单条和批量，选中业务线后自动带入默认负责人，仍可自行调整。

人员停用时，系统将其待处置漏洞转交给可用的业务线负责人或兜底人员；已关闭记录保留原归属。业务线停用后停止自动匹配新漏洞。配置中的人员是责任档案，不新增登录账户或访问权限。CSV 导入支持 `name,code` 两列、每次最多 100 条；若导入中途失败，页面保留剩余记录供继续处理。

升级时自动把已有自由填写名称迁入目录，并补上稳定关联。改名保留历史名称和流转记录，治理统计按同一业务线或人员合并展示；已生成的报告快照保持原样。自定义 SLA 从保存时起影响当前和后续计时，历史已关闭结果保留。配置变更会刷新治理统计，日常漏洞归属调整后可点击「更新统计」刷新。

### 本地运行与测试

```bash
./dev.sh    # 后端(:8787) + 流量代理(:8788) + 前端 next dev(:5173) → http://localhost:5173
```

- 后端：`go run ./cmd/lynol`（不带 `-tags embedui` 则不内嵌前端）
- 前端：`cd web && npm run dev`（`/api` 反代到后端，带热更新）
- 测试：`go test ./...`
- Mock 预览（无后端）：`cd web && NEXT_PUBLIC_MOCK=1 npm run dev`

---

## 系统技术架构

lynol 集资产管理、安全评估、漏洞治理、修复跟踪与风险分析于一体。平台使用 Go 后端、内嵌的 Next.js 前端和 PostgreSQL。多智能体能力由 [`norma`](https://github.com/Autumn-27/norma) SDK 提供（`agentcore` / `tool` / `permission` / `harness` / `memory` / `transcript`）。核心是**双图架构**，以及围绕它的两条自主性机制：**worker 间过程级信息交换**与 **planner 多轮共享 todolist 稳定攻击链路**。

### 总体分层

```mermaid
flowchart TB
  subgraph FE["前端 Next.js（go:embed 内嵌单二进制）"]
    UI["仪表盘 · 任务 · 资产 · 覆盖图 · 流量 · 工作空间 · 系统配置"]
  end
  subgraph SRV["server（Go net/http）"]
    API["REST /api/*　JWT 鉴权　SSE"]
    ENG["engine 调度循环"]
    MGR["Manager　任务/引擎/store 生命周期"]
  end
  subgraph AG["agent（norma SDK）"]
    GO["goals　目标分解 + 提取范围"]
    PL["planner　规划者（唯一意图生成者）"]
    WK["worker　执行者 ×N"]
    MA["mainagent　人在环路"]
  end
  subgraph DB["PostgreSQL"]
    AGRAPH["资产图　assets / companies / task_scope"]
    EGRAPH["探索图　exploration_nodes / anchors / activity"]
  end
  subgraph SUB["支撑子系统"]
    PROXY["流量记录代理　MITM + CA 留痕"]
    GUARD["guard / intercept　工具审批门"]
    ENR["enrich　DNS / HTTP 异步补全"]
    EXT["MCP · skills · memory · report"]
  end

  UI -->|HTTP| API
  API --> MGR --> ENG
  ENG --> PL
  ENG --> WK
  API --> MA
  API --> GO
  PL --> DB
  WK --> DB
  MA --> DB
  GO --> DB
  WK -->|"Bash / HTTP 全程留痕"| PROXY
  WK --> GUARD
  WK --> ENR
  PL -.-> EXT
  WK -.-> EXT
  MA -.-> EXT
```

| 层 | 职责 |
| --- | --- |
| **前端** | Next.js 静态导出，`go:embed` 内嵌进单二进制；可视化任务/资产/探索链路/覆盖图，人在环路对话 |
| **server** | `net/http` 路由 + JWT 鉴权 + SSE；`Manager` 托管任务、引擎、DB store 的生命周期 |
| **engine** | 每任务一个 `plannerLoop` + N 个 worker goroutine；意图领取、超时/暂停/drain |
| **agent** | goals / planner / worker / mainagent，`ToolSet` 把双图暴露成 LLM 工具 |
| **db** | 双图的 Postgres 落地（pgx）；schema 随 `go:embed` 每次启动幂等建表 |
| **支撑** | 记录型 MITM 代理、审批门、异步补全、MCP/技能/记忆/报告 |

### 双图架构：探索图 + 资产图

系统把「**目标是什么**」和「**测到了什么程度**」拆成两张相互独立、又通过锚点相连的图：

- **资产图（Asset Graph，全局共享）**：跨任务同一份的资产真值库。节点为 `root_domain / subdomain / ip / service / app / endpoint`，归属公司；域名→子域→服务→端点的父子关系与去重 key 全部由程序计算，agent 只提交原始信息。
- **探索图（Exploration Graph，每任务独立）**：一次任务的“思考与推进”过程。节点为 `goal（目标）/ intent（意图）/ fact（事实）/ finding（漏洞）/ hint（提示）`，靠 `spawns / derived_from / yields / proves` 等边连成**血缘链**，回答“哪个方向派生自哪些事实、产出了什么”。
- **两图靠锚点相连**：`exploration_anchors(node_id, asset_id)` 把意图/事实/漏洞锚定到具体资产上——于是既能从“探索方向”看它打的是哪些资产，也能从“某个资产”反查它在本任务被哪些意图测过、得出过哪些事实。这也支撑了**资产测试覆盖度**与**资产覆盖图**（范围内资产 + 已测高亮）。

```mermaid
flowchart LR
  subgraph EG["探索图（每任务独立 · 推进链）"]
    direction TB
    G["goal 目标"]
    I1["intent 意图 A"]
    F1["fact 事实"]
    I2["intent 意图 B"]
    FD["finding 漏洞"]
    G -->|spawns| I1
    I1 -->|yields| F1
    F1 -->|derived_from| I2
    I2 -->|proves| FD
  end
  subgraph AG["资产图（全局共享 · 真值库）"]
    direction TB
    RD["root_domain"]
    SD["subdomain"]
    SV["service"]
    EP["endpoint"]
    RD --> SD --> SV --> EP
  end
  I1 -. anchor .-> SD
  F1 -. anchor .-> SV
  I2 -. anchor .-> EP
  FD -. anchor .-> EP
```

> 分工：**planner** 读探索图态势、判目标、只在有未覆盖的新方向时派**意图**进 frontier；**worker** 领**一条意图**、用真实工具执行、把新资产/事实/漏洞写回两图后即停。资产图是共享事实，探索图是每任务的推进链。

### 引擎与意图生命周期（一次探索的闭环）

引擎是**事件驱动**的闭环：图一变就唤醒 planner，planner 派意图，worker 领意图执行并写回，写回又触发下一轮——直到目标被证明（`prove_goal`）。

```mermaid
sequenceDiagram
  autonumber
  participant EV as 图变更 debounce
  participant P as planner
  participant FR as frontier 意图队列
  participant W as worker
  participant PX as 记录代理
  participant DB as 双图 + activity

  EV-->>P: 唤醒
  P->>DB: 读态势(graph_overview 预取 + coverage/scope)
  P->>FR: 派 0..N 个意图(带 asset_ids)
  Note over P,FR: 大多数唤醒派 0 个——无新方向即结束
  W->>FR: claimNext 领一条意图
  W->>DB: 取意图 asset_ids 的原始资产作为初始信息
  W->>PX: 真实工具执行(Kali / Bash / HTTP)
  PX-->>W: 响应(全程留痕 + CA 验证)
  W->>DB: 写回 fact / asset / finding + 每步 activity
  DB-->>EV: 图变更
  EV-->>P: 再次唤醒(闭环)
```

### worker 间的过程级信息交换

一次深入的探索里，很多有价值的观察（某个报错、某段响应、某个隐藏参数）出现在一个 worker 的**执行过程**中，却未必被写成正式 fact。为避免重复劳动、让链路上的 worker 能站在彼此的肩膀上，worker 具备**跨 work 检索过程**的能力：

- `search_all_worker_traces(q)`：在**本任务其他 work 的执行过程**里按关键字检索（自动排除自己这条意图的步骤），命中项带 `intent_id`；
- `list_worker_traces` / `get_worker_trace(intent_id, step_ids=[…])`：先看有哪些 work 跑过，再取某个 work 具体几步的完整内容做细节交换。

这样即便探索图上还没有对应的 fact，后续 worker 也能复用他人过程中的观察——**信息在 worker 之间以“执行过程”为粒度流动**，而边界不变（每个 worker 仍只做自己领到的那条意图）。

```mermaid
flowchart LR
  WA["worker A（意图 #12）"] -->|"每步 activity"| ACT[("探索图 · activity 过程库")]
  WB["worker B（意图 #34）"] -->|"每步 activity"| ACT
  WC["worker C（意图 #56）"] ==>|"1) search_all_worker_traces(q)"| ACT
  ACT ==>|"2) 命中 A/B 的步骤（排除自己）"| WC
  WC ==>|"3) get_worker_trace(id, step_ids)"| ACT
  ACT ==>|"4) 返回完整过程内容"| WC
```

### planner 多轮共享 todolist → 稳定的攻击链路

真实攻击链往往是**有前后依赖的多步序列**（如：发现注入点 → 拿到凭据 → 横向 → 提权），一次性把这些并行派下去只会乱套。planner 因此持有一份**按任务保留、跨唤醒共享的规划待办（todolist）**：

- planner 是事件驱动的——图一变就被唤醒，但**每次唤醒是全新会话**；共享的 todolist 让它把一条串行利用链**记录一次**、然后在后续多轮里**按依赖逐步派意图**，而不是把整条链在一轮里全部前置展开；
- 每轮只对「前置步骤已完成、其依赖的 fact 已存在」的下一步派意图，并随进展更新清单（把已被 fact 满足的步骤标完成）。

```mermaid
flowchart TB
  subgraph TODO["共享 todolist（按任务保留 · 跨唤醒常驻）"]
    direction LR
    T1["1 注入点　[已完成]"]
    T2["2 取凭据　[进行中]"]
    T3["3 横向　[待前置]"]
    T4["4 提权　[待前置]"]
    T1 -.前置满足.-> T2 -.-> T3 -.-> T4
  end
  R1["第 1 轮唤醒　派意图①"] --> T1
  R2["第 2 轮（①产出 fact）　派意图②"] --> T2
  R3["第 3 轮（②产出 fact）　派意图③"] --> T3
```

于是攻击链在“事件驱动 + 无状态会话”的环境下依然**稳定推进、不重复、不错序**——这是 lynol 能自主走完多步利用链的关键。

---

## 参考

https://github.com/oritera/Cairn


## 许可与免责声明

### 开源协议

本项目采用 **GNU Affero General Public License v3.0（AGPL-3.0）** 授权，完整条款见仓库根目录的 [LICENSE](LICENSE) 文件。

这意味着任何人都可以自由使用、修改和分发本项目，但**衍生作品必须同样以 AGPL-3.0 开源**；特别地，**若你修改本项目并通过网络（如部署为在线服务）向用户提供，也必须向这些用户公开对应的完整源码**。

> ⚠️ **重要提示**：开源协议本身不限制软件的使用用途。以下的「使用限制」与「免责声明」是作者对使用者的额外约定与郑重声明，请务必遵守。

**lynol 仅供个人学习、代码研究与本地技术验证使用，不得用于对任何线上系统或网站发起实际测试。**

### 允许使用范围

- 仅可用于**阅读、学习与研究本项目源码**，以及在**本地隔离环境**中进行技术原理验证；
- 适用于个人学习、学术研究、代码审阅等非攻击性用途。

### 禁止事项

- **严禁使用本工具对任何网站、线上服务或联网系统发起扫描、探测、利用或攻击**（无论是否获得授权、是否为自有资产）；
- 严禁将本工具用于任何实际的渗透测试、攻防对抗或生产环境；
- 严禁将本工具用于非法入侵、数据窃取、勒索、拒绝服务或任何破坏性、犯罪性活动；
- 严禁利用本工具从事违反所在国家/地区法律法规的行为。

### 合规责任

使用者须自行遵守所在国家/地区关于网络安全、数据保护与计算机犯罪的全部法律法规（在中国大陆包括但不限于《网络安全法》《数据安全法》《个人信息保护法》及相关司法解释）。**因使用本工具产生的一切法律责任与后果，均由使用者自行承担。**

### 免责声明

本项目按“现状（AS IS）”提供，不附带任何明示或默示的担保。作者及贡献者不对使用本工具（无论使用方式是否得当）所导致的任何直接或间接损失、数据丢失、系统损坏或法律纠纷承担责任。**下载、安装或使用本项目，即表示你已阅读、理解并同意上述全部条款。**
