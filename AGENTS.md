# 仓库架构与协作规范（AGENTS.md）

> 本文档是人类开发者与所有 AI 编码助手（Antigravity / Claude / Codex 等）在本仓库工作的**最高工程约束**。  
> 任何新增功能、重构或缺陷修复，必须先遵守本规范，再动手修改代码。

---

## 1. 单一事实来源（Source of Truth）

- **产品定义与业务边界**：见 [`docs/PRODUCT_DOC.md`](./docs/PRODUCT_DOC.md)（10 大业务域、统一领域名词、配置继承优先级、页面映射）。
- **架构现状与重构路线**：见 [`docs/ARCHITECTURE_AUDIT.md`](./docs/ARCHITECTURE_AUDIT.md)。
- **历史文档**：[`docs/archive/`](./docs/archive/) 仅作历史溯源参考，**禁止**再把旧文档中的过时设计（如“独立性格预设”“独立旧智能体”“奶油珊瑚/白底蓝风旧 UI”）当作现行需求。

### 统一领域名词（严禁重新发明或混用）
- **QQ 机器人（Bot）**：`bots` 表，QQ 开放平台凭证与 Webhook 入口，与 AI 客服严格 1:1 绑定。
- **AI 客服（Service）**：`bot_services` 表（`UNIQUE(bot_id)`），与 QQ 机器人 1:1 对应，已吸收原“性格”和“智能体”，承载独立人设、陪伴、模型、知识库、网站实时数据、工具与排班。**禁止**再往废弃的 `personality_presets` / `support_agents` 扩展新功能，也不允许为同一机器人绑定多个 AI 客服。
- **会话（Conversation）**：`conversations` 表，单个 QQ 群或私聊窗口。
- **人物主体（Memory Subject）**：`memory_subjects` 表，跨群跨机器人的统一人物抽象。
- **知识库（Knowledge Base）**：`knowledge_bases` 表，承载文档、FAQ、待审核候选、知识缺口与反馈。

---

## 2. 防止代码腐化的六条红线

1. **禁止继续往巨型文件里“顺手追加”**：
   - 后端严禁再往 `backend/internal/app/app.go` 堆业务处理逻辑，严禁把新阶段硬塞进 `handleInbox()` 巨型函数体。
   - 前端严禁继续膨胀单文件超过 **400 行**的页面视图（`DashboardView`、`KnowledgeView`、`MemoriesView` 等）；新增区块或抽屉一律拆成独立子组件或 Composable。
2. **单文件 / 单函数体量红线**：
   - 常规业务代码文件建议 **≤ 400 行**（超过 500 行需评估拆分）；核心函数建议 **≤ 100 行**。
3. **改版必清理（童子军铁律）**：
   - 替换、合并或下线任何旧功能、旧路由、旧组件、旧样式时，**必须在同一次提交中彻底删除无人引用的旧代码与旧说明**，不允许留下“备用文件”或“先注释掉”。
4. **先设计后写码（5 分钟 Mini-Spec）**：
   - 新增需求动手前必须明确四点：① 归属 `PRODUCT_DOC.md` 10 大域的哪一块；② 修改哪些文件与表；③ 复用什么现有能力；④ 淘汰什么旧逻辑。
5. **文档随代码同步**：
   - 涉及新增/变更产品能力、内置工具、配置项或导航页面时，必须在同一轮迭代中同步更新 [`docs/PRODUCT_DOC.md`](./docs/PRODUCT_DOC.md)。
6. **数据与存储边界**：
   - 禁止再把新的大二进制文件（图片/视频/音频）以 `bytea` 形式直接存入 PostgreSQL 业务表，统一走本地对象存储（`storage.Local`）并在数据库中保存元数据与 `storage_key`。
   - 密钥类字段（AppSecret、API Key、代理密码、HTTP 工具头、AccessToken）必须经 `secure.Cipher` 加密落库，严禁在响应、日志或前端报错中输出明文。

---

## 3. 后端开发规范（Go）

- **模块边界**：
  - 通用基础设施留在独立包：`internal/config`、`internal/db`、`internal/secure`、`internal/storage`、`internal/domain`、`internal/openai`、`internal/qq`、`internal/newapi`、`internal/knowledge`、`internal/agent`、`internal/statuscard`。
  - `internal/app` 内严格按业务域分文件组织，路由注册集中维护于 `routes.go` 或对应子域的 `*_routes.go`，不要混在启动/鉴权代码里。
  - 消息主流水线按显式阶段（Stage）拆分在 `pipeline_*.go` 中，保持每个阶段职责单一、可独立阅读与测试。
- **API 契约与错误返回**：
  - 统一使用 `ok(c, data)`、`created(c, data)`、`fail(c, status, code, msg)` 响应包装。
  - 新增接口优先定义显式具名请求/响应结构体（使用稳定 camelCase JSON tag），避免继续用无约束的匿名 `gin.H` 或大小写混用字段。
- **测试底线**：
  - 修改任何后端逻辑必须跑通单元测试并补充回归测试：
    ```powershell
    cd backend
    go test ./internal/agent/... ./internal/knowledge/... ./internal/newapi/... ./internal/openai/... ./internal/qq/... ./internal/secure/... ./internal/statuscard/... ./internal/storage/... ./internal/webui/...
    go test -run "^Test" -skip "Integration" ./internal/app/...
    ```
  - 当本地 PostgreSQL 可用时，同步运行集成测试 `go test ./internal/app/...`。

---

## 4. 前端开发规范（Vue 3 + TypeScript）

- **目录与职责边界**：
  - `src/views/`：**只放路由级页面容器**，负责编排布局、加载数据与连接子组件；禁止把非路由局部子组件放进 `views/`。
  - `src/components/<domain>/`：按业务域放置可复用子组件、面板、抽屉与弹窗（如 `dashboard/`、`knowledge/`、`memory/`、`conversation/`、`agent/`、`message/`）。
  - `src/api/`：按业务域拆分接口文件（通过 `src/api/index.ts` 或对应子模块导出），避免单一巨型文件；保持请求映射函数单一职责。
  - `src/types/`：按业务域拆分 TypeScript 类型定义，通过 `src/types/index.ts` 统一 barrel 导出，禁止在组件或零散 API 文件里重复定义同一业务实体。
  - `src/stores/`：跨页面共享的基础目录数据（机器人列表、模型列表、知识库列表等）通过 Pinia Store 复用，避免多页各自重复请求与手动同步。
- **样式与弹层硬规则**：
  - 弹窗与抽屉统一挂载到 `body`（`append-to-body`），防止被父容器 `backdrop-filter` / `overflow` 裁切。
  - 提示信息统一走 `ElMessage` toast，遵循设计变量（`src/styles/index.css`、`src/styles/theme-tech.css`），不随意硬编码魔法色值。
  - 禁止新增无明确交互价值的独立 WebGL / Three.js 场景组件。
- **测试与构建底线**：
  - 修改任何前端代码必须全部通过：
    ```powershell
    cd frontend
    pnpm typecheck
    pnpm test
    pnpm build
    ```
