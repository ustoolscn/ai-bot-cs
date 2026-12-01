# 项目代码结构体检报告与工程治理方案

> **体检时间**：2026-12-01  
> **体检范围**：`backend/`（Go 后端与 52 个数据库迁移）、`frontend/`（Vue 3 管理端）、`docs/`（历史文档与协作规则）  
> **核心目的**：定位因持续增量堆砌引发的架构腐化问题，给出不推倒重来的分阶段重构路线，以及防止未来继续变乱的工程护栏。

---

## 1. 量化体检总览

当前仓库总代码体量已达到中等偏大项目规模（生产代码近 **4.8 万行**），但组织方式仍停留在早期的“MVP 单包扁平脚本式”结构：

| 维度 | 量化现状 | 健康基线参考 | 风险评级 |
|---|---|---|---|
| **后端代码分布** | 生产代码 27,438 行；其中 **`backend/internal/app` 单个包独占 20,797 行（75.8%）**，包含 63 个业务 `.go` 文件 | 单业务包 1,500–3,000 行，按领域拆分 | **严重（P0）** |
| **上帝对象耦合** | `type App struct` 挂载 **300+ 个方法**，单个 `app.go` 1,636 行注册 142+ 条路由并直连 74 条 SQL；`internal/app` 散落约 **650+ 处裸 SQL** | Handler / Service / Repository 分层 | **严重（P0）** |
| **巨型核心函数** | `agent_pipeline.go` 的 `handleInbox()` 单函数长达 **807 行**；`reply_addressee.go` 单文件 **1,036 行**；`knowledge_map.go` **987 行** | 单函数 ≤80–120 行，阶段可插拔 | **高（P1）** |
| **前端巨型视图** | 生产代码 20,919 行；`KnowledgeView.vue` 1,434 行、`DashboardView.vue` 1,406 行、`MemoriesView.vue` 1,023 行、`KnowledgeUniverse3D.vue` 1,194 行 | 页面视图 ≤300–400 行，逻辑拆 Composable/子组件 | **高（P1）** |
| **数据库模式演进** | 连续 **52 个增量 SQL 迁移**，约 45+ 张表；核心表频繁打补丁，存在二进制大文件入库（`bytea[]`）与废弃表并存 | 定期梳理领域边界与对象存储规范 | **高（P1）** |
| **死代码与文档腐化** | 发现 4+ 处已无引用的废弃前端组件/工具（含 581 行 3D 组件）；`docs/PRODUCT_PLAN.md` 与 `frontend/AGENTS.md` 严重过时且相互矛盾 | 改版同步清理旧代码与旧规范 | **中（P2）** |
| **测试资产（亮点）** | 后端拥有 **12,190 行测试（49 个测试文件在 `internal/app`）**；前端测试仅 653 行 | 后端有极佳的重构安全网；前端需补核心链路测试 | **优势资产** |

---

## 2. 八大核心结构性问题（附代码证据）

### 问题 1：后端出现超级“上帝包（`internal/app`）”与“上帝结构体（`*App`）”
- **证据**：
  - [`backend/internal/app/`](../backend/internal/app/) 聚集了 63 个业务文件、20,797 行生产代码，涵盖认证鉴权、Webhook、对话流水线、知识库管理、ZIP 导出、认知记忆、群管审核、黑名单、定时播报、HTML 截图、代理池、成本核算、评测系统等**全部 10 个业务域**。
  - [`backend/internal/app/app.go`](../backend/internal/app/app.go)（1,636 行）里的 `Router()` 直接平铺注册 142+ 条路由，且不同时期加的路由风格各异（有的直接裸写在 `Router()`，有的拆成 `supportRoutes`/`guardRoutes`/`proxyRoutes`/`operatorRoutes`/`scheduledPostRoutes`）。
  - **完全缺失分层**：HTTP 参数校验、业务规则判断、数据库裸 SQL 查询全部混在同一个 `(a *App)` 方法内。
- **后果**：任何微小的业务变更都面临全局包内符号污染，难以单独理解、测试或替换某一子域；AI 辅助开发时也很难一次性读懂上下文，只能继续往大文件末尾追加代码。

### 问题 2：核心消息流水线高度紧耦合（807 行巨型函数 + 6 表联查锁队列）
- **证据**：
  - [`backend/internal/app/agent_pipeline.go`](../backend/internal/app/agent_pipeline.go#L45-L849) 中的 `handleInbox()` 单函数长达 **807 行**，把接单校验、合并分段、历史图片回溯、上下文装配、记忆召回、情绪感知、群回复受众门控、问题改写、知识检索、工具循环、风格拆条、落库发件箱、入队异步评估全部线性揉在一个函数体里。
  - [`backend/internal/app/workers.go`](../backend/internal/app/workers.go#L218-L250) 中的 `claimInbox()` 通过一条 30 行嵌套 `NOT EXISTS` 的 SQL 同时耦合了 `inbox_tasks`、`messages`、`conversations`、`group_reviews`、`agent_jobs`、`outbox_tasks` 六张表的状态机。
  - `agent_jobs` 表充当了“万能异步队列”：[`backend/internal/app/jobs.go`](../backend/internal/app/jobs.go#L84-L124) 的 `runJob()` 用 `switch` 硬编码了 **17 种**完全不同业务领域的后台任务（图片缓存、群审核、入群审批、定时发帖、黑名单踢人、对话评估、人物反思、群摘要、主动触发、FAQ 索引、效果评测等）。
- **后果**：新增一个群聊规则或记忆逻辑时，极易引发意想不到的副作用（如近期连续修复的“多段合并消息情绪丢失”、“@群主被受众门控误拦截”、“多段回复同事务时间戳相同导致乱序”等 Bug，均源于该链路状态耦合过重）。

### 问题 3：历史业务概念叠加残留，形成“三代同堂”的数据与代码包袱
- **证据**：
  1. **客服 / 智能体 / 性格残留**：早在 `2026-11-23` 就已决定取消独立的“性格”和“智能体”概念、统一合并为 `bot_services`（AI 客服），但 [`backend/internal/app/support_agents.go`](../backend/internal/app/support_agents.go#L17-L39) 仍保留着 `/personalities`、`/support-agents` 路由与表写入逻辑；`conversationAgent()` 每次处理消息仍需先 JOIN 旧视图 `conversation_support_config` 再用 `bot_services.settings` JSONB 覆盖，逻辑绕弯。
  2. **记忆体系三代叠加**：`009` 引入 `user_memories` + `conversation_summaries`；`023`/`039` 引入 `user_profiles` + `persona jsonb`；`049` 又引入 `memory_subjects` + `user_identity_links` + `group_memories` + `bot_mood_states` + `proactive_triggers`。三代结构相互交织，查询和维护路径复杂。
  3. **媒体与二进制存储混杂**：文档原件存在本地 `DataDir`，消息图片存在 `DataDir/message-images`，而 `047` 与 `048` 两次迁移直接把知识问答的演示图片与多素材数组（`image_data bytea`、`material_data bytea[]`）**以二进制大对象存进 PostgreSQL 业务表**，且同时保留了单图与多图两套列与接口（`/image` 与 `/materials/:materialId`）。随着演示图片/视频增多，会显著拖慢数据库备份与 VACUUM 性能。
  4. **已取消功能的僵尸后台链路残留（ARK 23 处理中卡片）**：系统早已取消入站发送 ARK 23“处理中”卡片（`qq_webhook.go` 已不创建 `PROCESSING_ACK`，`app_integration_test.go` 也明确断言禁止入队），但当时仅截断了入口并让 `handleOutbox()` 将旧 `PROCESSING_ACK` 标为过期，却留下了整套无用代码和常驻协程——包括 `qq/client.go` 的 `ark_ack` / `processingArk()` / `👀` 降级逻辑、`pipeline_inbox.go` 与 `workers.go` 中多处对 `scheduleProcessingAckRetraction()` 的空跑调用、`workers.go` 中常驻轮询空表的 `retractions` Worker、`app.go` 的 `message_retractions` 启动恢复以及旧 `README.md` 中的过时说明。

### 问题 4：前后端无统一接口契约，前端充斥脆弱的手工映射兜底
- **证据**：
  - Go 后端大量使用 Handler 内联匿名 `struct{...}` 和 `gin.H{...}` 返回 JSON，没有统一的 DTO 定义或 OpenAPI Schema。
  - 前端 [`frontend/src/api/index.ts`](../frontend/src/api/index.ts#L9-L87) 不得不手写大量私有的 `BackendBot`、`BackendMessage`、`BackendOverview` 类型做字段翻译，甚至被迫写出 `message.name || message.Name`、`message.role || message.Role` 这种大小写双兼容补丁。
  - 前端类型定义本身也分裂在 [`frontend/src/types/index.ts`](../frontend/src/types/index.ts)（627 行）、[`frontend/src/api/agent.ts`](../frontend/src/api/agent.ts)（511 行）与 `api/support.ts` 三处；150+ 个接口全塞在 3 个 `api/*.ts` 文件里。

### 问题 5：前端“巨型页面组件”+ 模板代码大段复制粘贴
- **证据**：
  - 四个核心页面高度膨胀：[`KnowledgeView.vue`](../frontend/src/views/KnowledgeView.vue)（1,434 行）、[`DashboardView.vue`](../frontend/src/views/DashboardView.vue)（1,406 行）、[`MemoriesView.vue`](../frontend/src/views/MemoriesView.vue)（1,023 行）、[`ModelsView.vue`](../frontend/src/views/ModelsView.vue)（563 行）。
  - [`MemoriesView.vue`](../frontend/src/views/MemoriesView.vue) 中存在明显的大段模板复制：第 49–152 行（星图侧浮层）与第 217–339 行（底部抽屉表格）把关系阶段筛选、机器人选择、档案编辑器、`PersonaCard`、记忆表格完整复制了两遍。
  - 目录职责混乱：[`frontend/src/views/KnowledgeDocuments.vue`](../frontend/src/views/KnowledgeDocuments.vue) 并非路由页面，而是被 `KnowledgeView.vue` 当作局部子组件引入。

### 问题 6：前端缺乏业务状态层，且视觉方向多次大改残留大量死代码与重型 3D 负担
- **证据**：
  - Pinia Store 只有 `auth.ts` 和 `shell.ts`（合计 58 行），Bots、Models、KnowledgeBases 等基础元数据没有公共 Store，多个页面重复请求、状态各自维护。
  - 短时间内视觉方案迭代了 4 版（浅暖灰靛蓝 → 奶油珊瑚小Q → QQ 后台白底浅蓝 → 暗黑科幻 + 7 个 Three.js 3D 场景），导致：
    - **已确认的死代码未清理**：[`CommandCenter3D.vue`](../frontend/src/components/three/CommandCenter3D.vue)（581 行 Three.js 代码，首页改为 Vue Flow 拓扑后彻底无人引用）、[`PipelineFlow.vue`](../frontend/src/components/fx/PipelineFlow.vue)、[`QueueFlow.vue`](../frontend/src/components/fx/QueueFlow.vue)、[`treemap.ts`](../frontend/src/utils/treemap.ts)（含测试）。
    - **旧路由重定向堆积**：[`frontend/src/router/index.ts`](../frontend/src/router/index.ts) 保留了 7 条历史废弃路由的重定向补丁。
    - **重型可视化栈叠加**：一个管理后台同时维护 `element-plus` + `echarts` + `@vue-flow/core` + `three`（7 个 WebGL 场景组件，合计 3,588 行）+ `gsap` + 1,472 行全局覆盖 CSS（`index.css` + `theme-tech.css`），后续改动样式和排查性能的维护成本极高。

### 问题 7：文档体系滞后且自相矛盾，缺乏权威协作规范
- **证据**：
  - [`docs/PRODUCT_PLAN.md`](./PRODUCT_PLAN.md) 停留在早期版本（迁移 `009`），缺失了后来新增的 70% 核心能力。
  - [`frontend/AGENTS.md`](../frontend/AGENTS.md) 同时写着早已废止的第二版“奶油色+珊瑚渐变”、第三版“白底浅蓝”以及“智能体引用性格预设”的过时指令，与当前暗黑 3D 界面和合并后的 AI 客服架构完全冲突。
  - 仓库根目录没有统一的 `AGENTS.md`（架构与开发规范），导致不同 AI 工具（Claude / Codex / Antigravity）在接力开发时各按各的习惯写代码，进一步加剧风格割裂。

### 问题 8：前端自动化测试覆盖极低
- **证据**：后端有 12,190 行集成/单元测试保驾护航，但前端仅有 653 行工具类单测，核心业务视图、API 映射层和状态流转基本处于“裸奔”状态，重构或改版时高度依赖人工点测。

---

## 3. 根治之道：为什么“只写详细产品文档”不够？

这是一个非常关键的工程认知：

> **产品文档（PRD）解决的是“需求不打架、概念不分裂”，但解决不了“代码越堆越乱”。**

如果底层没有清晰的代码边界和开发护栏，哪怕产品文档写得再厚再细，只要下次继续以“最小改动加个需求”的方式迭代，人或 AI 依然会顺手往 `internal/app/` 和 `1400 行的 Vue 页面` 里继续追加代码，最终导致**代码越来越烂、文档迅速过期**。

真正能根治“持续迭代导致混乱”的，是一套 **“四层工程治理体系”**：

| 治理层 | 核心载体 | 解决什么问题 | 维护原则 |
|---|---|---|---|
| **1. 产品真相层** | [`docs/PRODUCT_DOC.md`](./PRODUCT_DOC.md) | 统一领域名词、功能边界、配置优先级，防止功能重复造轮子与概念打架 | **只写“是什么与规则”，不写碎流水账**；每次新增大功能前先更新此文档 |
| **2. 架构宪章层** | 根目录 `AGENTS.md`（面向人与 AI 的硬规矩） | 规定模块边界、分层方式、单文件行数红线、命名与契约规范，防止 AI 随手堆代码 | **精简、可执行、强约束**（1–2 页纸），取代过时的 `frontend/AGENTS.md` |
| **3. 增量重构层** | 分阶段微创重构计划（见第 4 节） | 消化存量技术债，拆解上帝包与巨型文件，切忌推倒重写 | **依靠后端 1.2 万行测试护航**，每阶段独立可发布、可回滚 |
| **4. 迭代门禁层** | 开发前 Mini-Spec + 改版必清理（童子军规则） | 阻止新代码继续腐化，保证架构熵减 | 新增功能先定模块归属；替换旧功能/旧 UI 时**必须在同一 PR/提交里删干净旧代码** |

---

## 4. 分阶段重构路线图与落地进度

原则：**先止血、立规矩，再按业务域切蛋糕，充分利用现有 12,190 行后端测试做回归护航。**

### Phase 0：止血、立规矩与零风险大扫除（已完成 ✅）
- [x] 已在仓库根目录落地 [`AGENTS.md`](../AGENTS.md)（架构与 AI 协作宪法），并重写对齐过时的 [`frontend/AGENTS.md`](../frontend/AGENTS.md)。
- [x] 已将 9 份过期历史文档（含旧 `PRODUCT_PLAN.md`、`ui-redesign-proposal.md`、`2026-11-23` 零散文档）归档至 `docs/archive/`，删除过时的旧 UI 设计笔记 `frontend/design-qa.md`，同步更新 `README.md` 指向 [`docs/PRODUCT_DOC.md`](./PRODUCT_DOC.md)。
- [x] 已删除零引用前端死代码与样式：`CommandCenter3D.vue`（及残留于 `pipeline-steps.ts` 的 `CommandNodeKey` / `stageToCommandNode`）、`PipelineFlow.vue`、`QueueFlow.vue`、`treemap.ts` 及测试、废弃多主题切换 API（`theme.ts`）、`MainLayout.vue` 死路由匹配表、5 个页面未用 `pageRef`、`spotlight.ts` 死选择器、7 组前端零调用旧 API 及连锁僵尸 Mock/类型、以及 `index.css` / `theme-tech.css` 中 200+ 行旧版 UI 僵尸 CSS 与重复 `:root` 变量；已将 `KnowledgeDocuments.vue` 迁回 `frontend/src/components/knowledge/`。
- [x] 已彻底清理后端僵尸代码与废弃路由：
  - 清除已取消的 ARK 23 处理中卡片整套后端链路（`qq/client.go` 中 `ark_ack` / `processingArk()` / `👀` 降级 / 废弃 `Retract` 方法、`pipeline_inbox.go` 与 `workers.go` 的 `scheduleProcessingAckRetraction` 及常驻轮询空表的 `retractions` Worker、`app.go` 的 `message_retractions` 启动恢复、前端 2 处 `message_retractions` 事件监听）；
  - 下线前端早已不再调用的废弃 HTTP 路由：`/personalities`、`/support-agents`、旧单群 `/conversations/:id/schedules`、旧单条 `/feedback/:id/read`；
  - 清除零引用死函数、孤岛接口与只写不读配置：`domain.go` 7 个孤岛抽象、`Settings.GroupThreadMode`（前后端同步清除）、`historyMessages`、`generateImage`/`requestImage`/`generateLimitedImage`、`perceivePrivateTurn`、`projectVectorsPCA2D`/`clusterPoints2D`、`createCandidate`/`insertCandidate`，并修复 `ops.go`/`proactive.go` 两处 `rows != nil` 恒真死分支。

### Phase 1：前端模块化瘦身与状态收口（全部已完成 ✅）
- [x] **三大千行视图拆解与去重**：
  - `MemoriesView.vue`（1,102 → 573 行）：拆出 `SubjectProfileSection`、`SubjectMemoriesTable`、`GroupMemoriesPane`、`ProactiveTriggersPane`、`MemoryDialogs` 与 `constants.ts`，彻底消除星图侧浮层与抽屉表格两套重复模板。
  - `KnowledgeView.vue`（1,506 → 721 行）：拆出 `KnowledgeGapsFeedbackPane`、`KnowledgeEntriesCandidatesPane`、`KnowledgeEntryDialog`、`KnowledgeChunkDrawer`、`KnowledgeBaseDialogs`，消除未归属池与当前库两套重复表格。
  - `DashboardView.vue`（1,501 → 410 行）：拆出 `DashboardTelemetryBar`、`BotFleetPanel`、`LivePipelineTracker`、`TraceAndLatencyColumn`。
- [x] **按业务域拆分 `types/` 与 `api/`**：
  - `types/` 拆为 `common.ts`、`bot.ts`、`conversation.ts`、`knowledge.ts`、`overview.ts`、`agent.ts` + 汇总 `index.ts`（同时收口了原散落在 `api/agent.ts` 的 390 行类型）。
  - `api/` 拆为 `helpers.ts`、`core.ts`、`knowledge.ts`、`overview.ts`、`agent.ts`、`services.ts` + 聚合入口 `index.ts`。
- [x] **补齐共享 Pinia Store**：新增并发去重的 `frontend/src/stores/catalog.ts` 及单元测试 `catalog.test.ts`，并已在记忆模块接入。
- [x] **清理全部历史交互/视觉/兼容遗留**：移除 7 条历史废弃路由重定向、将 6 个二级页装饰性 `HoloBanner3D.vue` 降级为纯 CSS 科幻渐变顶栏并删除组件、精简登录页 `NeuralCoreCanvas.vue` 移除 `idle`/`busy` 死分支、移除旧版小Q `Mascot.vue` 并升级 `EmptyState.vue` 为暗色科幻图标空态、移除登录页无效“保持登录”复选框、删除只写不读的 `SystemOverview.metrics` 与 `knowledge` 映射、并将 `SupportView.vue`/`api/support.ts` 对齐重命名为 `BotServicesView.vue`/`api/services.ts`。

### Phase 2：后端拆解“上帝包 `internal/app`”、流水线解耦与应用层历史脱钩（核心已完成 ✅）
- [x] **拆解 1,666 行上帝文件 `app.go`**：拆分为 8 个高内聚文件——`app.go`（137 行装配根）、`routes.go`（按 6 大业务组注册全部路由）、`handlers_auth.go`、`handlers_bots.go`、`handlers_models.go`、`handlers_conversations_messages.go`、`handlers_knowledge.go`、`qq_webhook.go`。
- [x] **拆解 807 行巨型函数 `handleInbox()`**：从 `agent_pipeline.go`（1,472 → 621 行）迁出至 `pipeline_inbox.go` 与 `pipeline_inbox_exec.go`，封装回合状态 `inboxTurn`，将巨型流程拆解为 8 个显式阶段（接单检查 → 图片加载 → 上下文与记忆装配 → 群聊受众决策 → Run 初始化 → 私聊情绪与记忆精排 → 检索与 Agent 循环 → 回复拆条与事务投递）。
- [x] **应用层彻底脱钩历史三代兼容包袱**：
  - `support_agents.go`、`scheduled_posts.go`、`overview.go` 全面脱离 `personality_presets`、`support_agents` 与 `conversation_support_config` 视图，直接读取 `bot_services`；
  - `user_profiles.go`、`jobs.go`、`memory.go`、`reflection.go`、`subjects.go`、`blacklist.go` 彻底收敛至 `memory_subjects` 为唯一事实来源，移除旧表 `user_profiles` 读写及 `/conversations/:id/user-profiles/:user`、`/memories/directory`、`POST /memories` 废弃路由；
  - 移除知识库单图旧路由 `/knowledge/{entries,candidates}/:id/image`、单图 `image` 表单兼容与 `image_mime`/`image_data` 读写，`jobs.go` 的 `jobIndexEntry` 改由 `material_meta`/`material_data` 读图；
  - 移除全局 `/agent/live-data` 路由及前端 `LiveDataPanel.vue` fallback。
- [ ] **后续渐进演进**：视迭代节奏将 `internal/app` 下的边缘子域（如 `eval`、`livedata`、`proxies`）逐步独立出子包，并引入强类型 DTO 逐步替代匿名 `gin.H`。

### Phase 3：物理数据库瘦身与对象存储化（核心瘦身已完成 ✅，剩余为渐进优化）
- [x] **引入版本化数据库迁移机制**：升级 [`backend/internal/db/db.go`](../backend/internal/db/db.go) 的 `Migrate()`，新增 `schema_migrations` 版本登记表、按 `current_schema()` 隔离的 PostgreSQL 会话级咨询锁（`pg_advisory_lock`）与单迁移原子事务提交；老库首次升级会安全跑完 `001`~`053` 并登记，此后每次启动自动跳过已执行迁移。
- [x] **物理下线历史遗留表、视图、旧列与脏数据（`053_cleanup_legacy_schema.sql`）**：
  - 物理删除历史 `PROCESSING_ACK` 消息行、重建不含 `PROCESSING_ACK` 过滤条件的 `chat_history_page` 索引，并清理全仓 Go 生产代码中全部 `PROCESSING_ACK` SQL 过滤与分支；
  - 物理删除 4 张零引用废弃表（`message_retractions`、`support_agents`、`personality_presets`、`user_profiles`）、1 个废弃视图（`conversation_support_config`）与 `bot_services.agent_id` 列；
  - 兜底无损回填任意未迁旧单图至 `material_meta`/`material_data` 后，物理删除 `knowledge_entries`/`knowledge_candidates` 的旧单图触发器 `sync_materials`、`sync_reply_materials()` 函数及 `image_mime`/`image_data` 列。
- [ ] **规范二进制大文件存储（后续可选）**：将 `knowledge_entries` / `knowledge_candidates` 中的 `material_data bytea[]` 逐步迁移到本地对象存储目录（与 `DataDir` 一致），数据库仅保留元数据与 `storage_key`。
- [ ] **拆分万能 `agent_jobs` 调度边界（后续可选）**：为高优先级实时审核任务（如 `group_review`、`group_join_review`）与低优先级异步学习任务（`evaluate`、`user_reflection`、`group_digest`）设置清晰的队列优先级与超时回收策略。

---

## 5. 未来开发防腐化工作流（每次加新功能照此执行）

后续无论是人工开发还是让 AI（Claude / Codex / Antigravity）开发新功能，建议固定走以下 **4 步闭环**：

1. **先查产品文档，再定模块归属（5 分钟）**：
   - 打开 [`docs/PRODUCT_DOC.md`](./PRODUCT_DOC.md)，确认新功能属于 10 大业务域的哪一个？是否已有类似能力可以复用，还是会替代某个旧功能？
2. **先写简短变更设计，再动代码**：
   - 写清 4 件事：① 改哪几个模块文件；② 改哪张表（避免无脑往 `conversations`/`messages` 塞字段）；③ 前后端接口 DTO 长什么样；④ 淘汰哪些旧代码。
3. **强制执行“改版必清理”**：
   - 只要需求明确“合并/替换/取消”某个旧概念或旧页面，必须在同一次迭代中清理废弃路由、废弃组件和旧文档说明，绝不留“注释代码”或“无人引用的备份组件”。
4. **交付前过一遍自检清单**：
   - 后端测试通过（`go test ./...`）且前端类型检查/构建通过（`pnpm build`）；
   - 新增或变更的能力是否已同步更新 [`docs/PRODUCT_DOC.md`](./PRODUCT_DOC.md)；
   - 没有新建超过 500 行的单文件或继续膨胀旧巨型函数。
