# Dev Line

一人（或小团队）的 AI 研发流水线：网页上推进

**需求 → PRD → 审核 → 技术方案 → 审核 → 写代码 → 审核 → 部署测试 → 验证 → Bug 修复 → 上线**

## 结构

```
apps/
  api/   Go（chi + SQLite）流程编排、调 Cursor Cloud Agents REST
  web/   Vite + React 流水线界面
```

后端用 Go，方便同事接手；前端仍是 React。接 Cursor 走官方 HTTP API，不依赖 TypeScript SDK。

## 本地启动

```bash
cp .env.example .env

# 终端 1：API
pnpm dev:api
# 或：cd apps/api && go run ./cmd/server

# 终端 2：Web
pnpm install
pnpm dev:web
```

打开 http://localhost:5173

默认 `MOCK_AI=true`，不调 Cursor，用假数据把整条链路跑通。

## 接真实 Cursor

1. 打开 [Cursor Dashboard → API Keys](https://cursor.com/dashboard/api) 创建 Key  
2. 写入项目根目录 `.env`：

```env
MOCK_AI=false
CURSOR_API_KEY=你的key
CURSOR_MODEL=composer-2.5
```

3. 重启 API：`pnpm dev:api`  
4. 创建项目时：
   - **PRD / 技术方案**：可不填仓库（no-repo Agent）
   - **写代码 / 部署 / 修 Bug**：必须填 GitHub `repoUrl`，且该仓库对 Cursor GitHub App 可见

5. 执行后可在事件流里看到 Agent 链接，或打开 https://cursor.com/agents 查看

调用的是官方 Cloud Agents REST：`POST /v1/agents`，轮询 `GET /v1/agents/{id}/runs/{runId}`。

## 流程说明

| 阶段 | 谁做 |
|------|------|
| 新建需求 | 人 |
| 生成 PRD / 技术方案 / 写代码 / 部署 / 修 Bug | AI（Mock 或 Cursor） |
| 审核 PRD / 方案 / 代码、测试验证 | 人 |

## API 摘要

- `GET /api/health`
- `GET /api/meta`
- `GET/POST /api/projects`
- `POST /api/projects/:id/run` — 执行当前 AI 阶段
- `POST /api/projects/:id/review` — `{ "decision": "approve"|"reject" }`
- `POST /api/projects/:id/verify` — `{ "passed": true|false, "notes": "", "bugDesc": "" }`
