# QQ AI 机器人

一个面向 QQ 群与私聊的 AI 机器人 MVP。系统使用 QQ Webhook 接收事件，通过统一消息入口完成上下文、知识库和大模型处理，再由统一出口调用 QQ HTTP OpenAPI 回复。管理端提供机器人、模型、群策略、消息链路和知识库配置。

## 技术栈与结构

- 后端：Go、Gin、pgx，单进程运行管理 API、Webhook、AI/知识索引/出口 Worker。
- 管理端：Vue 3、TypeScript、Vite、Pinia、Element Plus。
- 数据库：PostgreSQL 18 + pgvector，统一保存业务数据、任务、知识分块与向量。生产环境直接安装在宿主机。
- 文件：TXT/Markdown 原文件和 QQ 消息图片缓存默认保存在本地数据目录。

```text
QQ Webhook -> 统一入口 -> 上下文 / RAG / 大模型 -> 统一出口 -> QQ OpenAPI
                         ^
Vue 管理端 ------------> Go 管理 API ------------> PostgreSQL + pgvector
```

仓库目录：

```text
backend/                 Go 后端
frontend/                Vue 管理端
deploy/                  本地数据库与生产 Docker / Nginx 部署文件
.env.example             本地环境变量模板
dev.ps1                  Windows 开发入口
```

## 本地启动

前置要求：Go 和 pnpm。数据库可以使用 Docker Desktop，也可以使用项目提供的免管理员权限 Windows 原生 PostgreSQL 运行时。

1. 初始化本地配置：

   ```powershell
   ./dev.ps1 init
   ```

2. 编辑 `.env`，至少替换 `POSTGRES_PASSWORD`、`ADMIN_PASSWORD` 和 `APP_MASTER_KEY`。生成 Master Key 的示例：

   ```powershell
   $bytes = New-Object byte[] 32
   [Security.Cryptography.RandomNumberGenerator]::Fill($bytes)
   [Convert]::ToBase64String($bytes)
   ```

3. 启动 PostgreSQL 18 + pgvector，二选一。

   Docker Desktop：

   ```powershell
   ./dev.ps1 infra-up
   ```

   Windows 原生运行时（从国内 GitHub 代理下载 PostgreSQL 18.4 + pgvector 0.8.3，并校验 SHA-256）：

   ```powershell
   ./dev.ps1 native-db-start
   ```

4. 分别打开两个终端运行后端和前端：

   ```powershell
   ./dev.ps1 backend
   ```

   ```powershell
   cd frontend
   pnpm install
   pnpm dev
   ```

5. 打开 `http://localhost:5173`，使用 `.env` 中的初始管理员账号登录。后端默认监听 `http://localhost:8080`。

前端在开发模式下会在后端不可用时展示示例数据，便于独立预览界面。生产构建默认关闭此回退；只有显式设置 `VITE_ENABLE_MOCK_FALLBACK=true` 才会启用，生产环境不要开启。

常用命令：

```powershell
./dev.ps1 doctor
./dev.ps1 infra-logs
./dev.ps1 infra-down
./dev.ps1 native-db-status
./dev.ps1 native-db-stop
```

`dev.ps1` 是本项目面向 Windows/PowerShell 的 Makefile 替代入口。所有命令也可以根据脚本内容手动执行。

## 国内镜像配置

仅在需要下载依赖时配置国内镜像；不要把个人代理、Token 或镜像凭据提交到仓库。

Go 模块：

```powershell
go env -w GOPROXY=https://goproxy.cn,direct
```

pnpm/npm：

```powershell
pnpm config set registry https://registry.npmmirror.com
```

本地开发数据库镜像可以在 `.env` 中覆盖：

```dotenv
PGVECTOR_IMAGE=<国内镜像代理域名>/pgvector/pgvector:pg18
```

生产 Dockerfile 默认从 Docker Hub 拉取 Node、Go 和 Alpine 基础镜像，并从官方源 `proxy.golang.org`、`registry.npmjs.org` 和 `dl-cdn.alpinelinux.org` 下载依赖。阿里云和 GitHub Actions 构建均可直接使用默认值。需要内部镜像时，可通过 Docker 构建参数 `NODE_IMAGE`、`GO_IMAGE`、`RUNTIME_IMAGE`、`GOPROXY`、`PNPM_REGISTRY` 和 `ALPINE_MIRROR` 覆盖。

## 生产部署：单应用容器

生产环境只有 AI Bot 应用运行在 Docker 中。Vue 会在镜像构建阶段编译并内嵌进 Go 二进制；PostgreSQL + pgvector 和 Nginx 直接安装在宿主机：

```text
Internet -> 宿主机 Nginx(HTTPS) -> 127.0.0.1:8080 -> AI Bot 容器
                                                        |
                                                        v
                                             宿主机 PostgreSQL + pgvector
```

### 1. 准备宿主机 PostgreSQL

以 PostgreSQL 管理员身份创建用户、数据库和 pgvector 扩展：

```sql
CREATE ROLE ai_bot LOGIN PASSWORD '请替换为强密码';
CREATE DATABASE ai_bot OWNER ai_bot;
\connect ai_bot
CREATE EXTENSION IF NOT EXISTS vector;
```

应用容器固定使用 `172.30.0.0/24` 网段。在 `postgresql.conf` 中允许监听 Docker 网桥，并在 `pg_hba.conf` 中只授权该应用网段：

```conf
# postgresql.conf
listen_addresses = '*'
```

```conf
# pg_hba.conf
host  ai_bot  ai_bot  172.30.0.0/24  scram-sha-256
```

重载或重启 PostgreSQL 后，确认服务器防火墙没有向公网开放 5432。`pg_hba.conf` 和防火墙应同时限制数据库访问来源。

### 2. 从 GitHub Actions 获取镜像

工作流 [`.github/workflows/build-docker.yml`](.github/workflows/build-docker.yml) 会执行后端测试、前端测试与构建，然后生成 `linux/amd64` 镜像压缩包。它不会登录或推送任何 Docker Registry。

在 GitHub 仓库的 Actions 页面手动运行 `Build Docker artifact`，下载 Artifact 后上传到服务器并导入：

```bash
sha256sum -c ai-bot-linux-amd64.tar.gz.sha256
gzip -dc ai-bot-linux-amd64.tar.gz | docker load
docker image inspect ai-bot:latest >/dev/null
```

### 3. 启动单应用容器

HTML 截图使用 Chromium 的用户命名空间沙箱。将 `chromium-seccomp.json` 与 `docker-compose.yml` 放在同一目录。自定义 Compose 部署也要在应用服务的 `security_opt` 中加入 `no-new-privileges:true` 和 `seccomp=./chromium-seccomp.json`，并在更新配置后重建应用容器。该配置基于 [Moby seccomp 默认配置](https://github.com/moby/profiles/blob/a0fa70805f742f7da15b367770d802ea2a86c68b/seccomp/default.json)，仅调整 Chromium 使用的 user、PID、network 命名空间规则。

复制生产环境模板并填写真实配置：

```bash
cd /opt/ai-bot/deploy
cp ai-bot.env.example .env
chmod 600 .env
```

其中：

- `DATABASE_URL` 的主机名保持 `host.docker.internal`，密码中若有 `@`、`:`、`/` 等保留字符必须进行 URL 编码。
- `APP_MASTER_KEY` 必须是随机 32 字节的 Base64，并长期备份；不要在已有数据后直接更换。
- `PUBLIC_BASE_URL` 填写真实 HTTPS 域名，`COOKIE_SECURE=true`。
- `ADMIN_PASSWORD` 只在数据库中尚无管理员时用于首次初始化。

启动：

```bash
cd /opt/ai-bot/deploy
docker compose up -d
docker compose ps
docker compose logs -f app
```

Compose 只启动一个 `app` 容器，并只把端口发布到宿主机 `127.0.0.1:8080`。知识库原文件保存在 `deploy/data` 中；容器入口会在启动时自动修正目录所有权，避免上传文件出现 `permission denied`。

### 4. 配置宿主机 Nginx

复制 [`deploy/nginx/ai-bot.conf.example`](deploy/nginx/ai-bot.conf.example) 到 Nginx 配置目录，将 `bot.example.com` 和证书路径替换为真实值：

```bash
sudo nginx -t
sudo systemctl reload nginx
```

Nginx 将管理端、`/api` 和 `/callbacks` 全部反向代理给同一个 Go 容器。模型测试最长可运行 10 分钟，因此示例配置的代理超时为 660 秒；上传限制为 12MB，应用内部仍限制 TXT/Markdown 不超过 10MB。

### 5. 升级与回滚

新版本构建完成后下载新的 Artifact，然后执行：

```bash
gzip -dc ai-bot-linux-amd64.tar.gz | docker load
cd /opt/ai-bot/deploy
docker compose up -d --force-recreate app
```

升级前应备份 PostgreSQL 和 `deploy/data`。回滚时重新 `docker load` 上一版镜像并重建容器；应用启动会自动执行幂等数据库迁移和恢复未完成任务。

## 智能客服能力（Agent）

完整设计见 [`docs/PRODUCT_DOC.md`](docs/PRODUCT_DOC.md)。上线后建议按以下顺序配置：

1. **智能体 → 回复风格**：调整人设与风格提示词，群聊/私聊目标字数；从官方客服真实回复中挑 5～10 条填入“示例对话”。
2. **智能体 → 上下文与记忆**：选一个便宜快速的“辅助模型”（问题改写、摘要、质检、记忆抽取、客服答案挖掘都用它），选择候选知识默认发布到的知识库。
3. **智能体 → 网站数据**：填写 new-api 站点地址（如 `https://cooper-api.com`）并启用，点“立即同步”确认公告、分组状态、模型价格都能读到。保存配置和客服回复只读取最近一次手动同步的快照，公告可由客服查询。公开接口不需要令牌；若价格页需要登录，填写系统访问令牌和用户 ID。
4. **会话 → 成员**：把群里的官方客服标记为“官方客服”。他们的发言会进入机器人上下文，回答会被挖掘为候选知识（需要群聊全量消息事件）。
5. **学习**：审核候选知识、补答知识缺口、查看反馈和用户记忆。
6. **人工台**：处理转人工工单，可直接以机器人身份回复（QQ 群聊和私聊被动回复时限均为 60 分钟）。
7. **智能体 → 效果评测**：从已发布 FAQ 生成用例，修改提示词/模型前后各跑一次对比得分与平均字数。

说明：

- 实时价格不会写入向量库，AI 只能通过 `get_model_price` 工具查询；按 new-api 约定换算为美元/百万 tokens（按量）或美元/次（按次），再乘分组倍率。
- 分组状态来自 new-api 的 `/api/uptime/status`（Uptime Kuma 集成）；站点未配置监控时该项为空。分组由正常变为异常时会写入系统告警。
- 每轮回复后会异步调用一次辅助模型做质检和记忆抽取；如需节省费用可在设置中关闭。
- 数据库迁移 `009_agent_memory_learning.sql` 只新增表和列，可直接在现有生产库上升级，旧镜像也能继续运行。

## 服务器原地升级

服务器上有 Docker 时，可直接用源码在服务器上构建并升级（会先备份数据库，健康检查失败自动回滚）：

```bash
cd /opt/ai-bot/src && git pull   # 或上传新的源码包
sh deploy/server-upgrade.sh /opt/ai-bot/deploy
```

## QQ 机器人配置

1. 在 QQ 开放平台创建并发布机器人，取得 AppID 和 AppSecret，并开通所需群聊/单聊事件权限。
2. 将后端部署到可被 QQ 平台访问的公网 HTTPS 地址。开发环境可使用可信的 HTTPS 反向代理或隧道，生产环境应由 Nginx/网关终止 TLS。
3. 登录管理端创建 QQ 机器人记录，填写 AppID、AppSecret 并保存；密钥只允许覆盖更新，不会回显明文。
4. 使用该记录在管理端显示的内部 `botId` 配置回调地址：

   ```text
   https://<你的域名>/callbacks/qq/<botId>
   ```

5. 在 QQ 开放平台完成回调地址验证并订阅至少以下事件：

   - `GROUP_AT_MESSAGE_CREATE`：群内 @机器人，触发回答。
   - `C2C_MESSAGE_CREATE`：单聊消息，触发回答。
   - `GROUP_MESSAGE_CREATE`：有权限时保存为上下文，默认不主动回答。

6. 在管理端配置一个 Chat 模型和一个 Embedding 模型。两者都使用 OpenAI 兼容 API，可分别设置 Base URL、API Key 和模型名。
7. 创建知识库、上传 `.txt` 或 `.md` 文件，等待索引完成后绑定到目标群。

QQ 回调必须快速返回：服务会先完成验签、幂等入库和 ACK，再由后台任务调用知识库与大模型。QQ 回复仍通过 HTTP OpenAPI 发送，不需要 WebSocket。

对需要 AI 回答的消息，系统不再发送“正在处理”ARK 23 占位卡片；AI 正式回复直接从 `msg_seq=1` 起按序分条发送，纯文本回复默认通过 QQ 原生自定义 Markdown（`msg_type=2`、`markdown.content`）投递（不支持或失败时自动降级普通文本 `msg_type=0`），独立图片/视频则通过 QQ `/files` 上传并以 `msg_type=7` 发送。

要启用新人智能欢迎，请在 QQ 开放平台订阅群成员加入事件（`GROUP_MEMBER_EVENT`），确认群内允许主动消息，再到「群与会话 → 设置 → QQ 群管理」按群开启。欢迎沿用 AI 客服人设，每次使用一条主动消息额度。群公告和入群须知仅供查询，如使用工具选名单，请勾选「查询本群公告与入群须知」。群内状态支持手动刷新，订阅 `GROUP_AND_C2C_EVENT` 可接收权限变更。

QQ 群聊和单聊消息事件现在可提供群内昵称、用户昵称、头像和跨应用标识。管理端仍会生成便于区分的默认名称，成员数表示系统通过消息和成员事件已识别的成员数量；群资料同步可补齐群主 OpenID，实际接口权限不足时会明确提示。

会话的“始终触发”依赖 `GROUP_MESSAGE_CREATE`。除了在管理端开启外，还必须在开放平台订阅群聊全量消息，并由群主允许机器人接收群内全部消息。管理端会标记尚未收到全量事件的会话。

## 模型测试与索引排查

- 模型页面为 Chat 和 Embedding 分别提供“对话测试”和“向量测试”。测试结果会展示实际请求 endpoint、耗时、Token 或向量维度与预览。
- OpenAI 兼容服务的 Base URL 是否包含 `/v1` 取决于服务商；请以测试工作台展示的最终 endpoint 和服务商文档为准。
- Embedding 配置的向量维度会随请求发送，并校验上游实际返回维度，避免文档索引后才发现维度不一致。
- 文档索引失败时，知识库文档表会直接展示失败阶段和原因；完整错误可查看、复制并在修正配置后重试。
- 对话模型可以配置内置联网搜索协议：推荐的 Responses 模式请求 `{Base URL}/responses`，并发送 `tools: [{"type":"web_search"}]`；Qwen/DashScope 模式继续使用 `enable_search`，Chat Completions 兼容模式使用 `web_search_options`。模型测试和机器人真实回答使用同一配置。
- 对话模型可以单独配置思考等级。Responses API 使用 `reasoning.effort`，Chat Completions 兼容模式使用 `reasoning_effort`；选择“模型默认”时不会额外发送该参数。
- Responses 模式会把系统提示词写入 `instructions`，把历史对话写入 `input`，并从 `output[].content[].output_text` 读取回复。额外请求参数不能覆盖 `model`、`input`、`instructions` 和 `tools`。
- 升级到包含迁移 `004_responses_web_search.sql` 的镜像后，原先选择“OpenAI Chat Completions 联网搜索”的 Chat 配置会自动切换为 Responses 模式。部署完成后建议进入模型测试工作台，确认 endpoint 为 `/v1/responses` 并实际提问一条需要最新信息的问题；如果服务商不支持该接口，页面会显示上游返回的具体错误。

## 概览管道健康度

- 管道健康度和消息记录都以实际创建了入口任务的消息为准，展示排队、上下文、知识检索、模型和投递状态。
- 在“仅 @ 回复”模式下，全量普通群消息仍保存在数据库中供上下文使用，但不会出现在消息记录和管道列表中。
- 新处理的消息会保存实际发给模型的完整上下文快照；消息详情同时展示真实模型名称、输入/输出 Token、各阶段耗时、知识召回和投递结果。
- 上下文消息数包含当前问题：设置为 `1` 时不读取任何历史消息，只使用系统提示、知识召回和当前问题；设置为 `20` 时最多携带 19 条历史消息。
- 模型返回 HTTP 403 时，后台保留审计记录，后续上下文排除该条消息及其已有 AI 回复。首次出错保留其他历史和摘要。同一会话在 10 分钟内有两条不同消息遇到 403，且中间没有成功生成回复或成功判断无需回复，后台才将截止时间推进到两条消息中较晚的消息时间，并清除该会话的摘要。同一条消息的重复报错只计一次。升级后沿用已有截止时间，连续次数重新计算。
- QQ 图片附件会在 AI 处理前安全下载到临时缓存，单张最大 10MB，每条消息最多处理 4 张；支持 JPEG、PNG、GIF 和 WebP。支持视觉输入的 OpenAI 兼容模型会收到图文多模态请求，消息详情可预览图片。
- 模型需要回复图片时可输出 `![图片说明](https://公开图片地址)`。AI 最终回复会保留这段 Markdown 并交给 QQ 原生 Markdown 下载、转存和渲染；图片 URL 必须能从公网访问，并应按 QQ 平台要求提前配置消息 URL。非 Markdown 的独立图片出口仍使用 QQ `/files` 和 `msg_type: 7`。
- 知识库文档支持分别“删除索引”和“删除文件”：删除索引会保留原文件并允许重新索引；删除文件会同时级联删除该文件生成的全部向量分块。

## 动态系统设置

管理端“系统设置”中的默认上下文数、AI 请求超时和消息保留天数保存在 PostgreSQL 的 `system_settings` 表中，保存后不需要重启服务：

- AI 请求超时会从下一次模型调用开始生效。
- 默认上下文数只应用于之后新发现的群或私聊，不覆盖已有会话的单独配置。
- 消息保留策略由后台维护任务约每分钟执行一次，同时清理对应的过期 Webhook 事件。

`DEFAULT_CONTEXT_LIMIT`、`AI_REQUEST_TIMEOUT` 和 `MESSAGE_RETENTION_DAYS` 环境变量只用于数据库尚未建立运行时设置时的首次初始化；后续重启不会覆盖管理端保存的值。

## 数据与安全

- `.env`、本地数据、上传文件、日志和构建产物均被 `.gitignore` 排除。
- `APP_MASTER_KEY` 用于加密 AppSecret/API Key；更换它之前必须先完成密钥轮换，否则已有密文将无法读取。
- 管理端会话使用 HttpOnly Cookie。公网 HTTPS 部署时必须设置 `COOKIE_SECURE=true`。
- 生产环境不要直接暴露 PostgreSQL 端口；Compose 的端口映射仅用于本地开发。
- 消息、模型调用和投递错误会记录到数据库，日志中不得输出完整 AccessToken、AppSecret 或 API Key。

## 运行检查

本地开发数据库健康状态：

```powershell
docker compose --env-file .env -f deploy/docker-compose.dev-db.yml ps
```

确认 pgvector 已启用：

```powershell
docker compose --env-file .env -f deploy/docker-compose.dev-db.yml exec postgres psql -U ai_bot -d ai_bot -c "SELECT extversion FROM pg_extension WHERE extname = 'vector';"
```

首次初始化脚本只会在新建数据卷时运行。若数据库卷已经存在，后端迁移仍应使用 `CREATE EXTENSION IF NOT EXISTS vector` 保证扩展可用。
