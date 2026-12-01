# 前端开发规范（frontend/AGENTS.md）

> 全局架构与领域规范请先阅读仓库根目录 [`../AGENTS.md`](../AGENTS.md) 与产品基线 [`../docs/PRODUCT_DOC.md`](../docs/PRODUCT_DOC.md)。  
> 历史多版旧 UI 草案已废止并归档，不再作为实现依据。

## 目录组织规则

- `src/views/`：仅存放路由级页面，负责页面框架与子组件装配，避免单文件超过 400 行。
- `src/components/<domain>/`：按业务域拆分面板、表格、抽屉、弹窗与可视化组件。
- `src/api/`：按业务域模块化拆分接口请求，`src/api/index.ts` 与 `src/api/agent.ts` 保留兼容导出。
- `src/types/`：按业务域拆分类型，经 `src/types/index.ts` 统一 re-export。
- `src/stores/`：通过 Pinia 管理认证（`auth.ts`）、导航外壳（`shell.ts`）与公共元数据目录（`catalog.ts`）。

## 视觉与交互约定

- 当前主题变量定义于 `src/styles/index.css` 与 `src/styles/theme-tech.css`；通用界面可用性自检清单参考 `.claude/skills/ui-taste/SKILL.md`（排版、对比度、弹窗限高、加载/空/错误态、toast 提示）。
- 所有 `el-dialog` / `el-drawer` 保持 `append-to-body`，防止 `backdrop-filter` 裁切，高度不超过视口且仅滚内容区。
- 避免重复编写同一业务视图的模板代码（例如浮层与抽屉共用同一筛选/详情组件），先抽离公共子组件再复用。
- 删除或替换页面/组件时，同步清理对应 `src/router/index.ts` 过期引用与无用文件。

## 本地验证命令

```powershell
cd frontend
pnpm typecheck
pnpm test
pnpm build
```
