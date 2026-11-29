# eino-repository-rag

[English](README.en.md) | [中文](README.md)

基于 [CloudWeGo Eino](https://github.com/cloudwego/eino) 的企业知识库 RAG 服务：多租户 JWT 鉴权、文档导入与异步索引、Hybrid 检索、流式问答，以及 Vue 3 中英文管理台与 Flutter 手机端。

前端说明见 [web/README.md](web/README.md)；手机端见 [mobile/README.md](mobile/README.md)。

## 能力

- **多租户认证**：租户（`tenants`）+ 用户注册/登录；JWT（HS256）；身份从 token 解析，客户端不可伪造 `user_id`
  - 启动时自动确保租户 `default` 及其 `admin`（初始密码只写一次日志）
  - `default` 租户禁止自助注册；其他租户可注册
  - 平台管理员（`default` / `admin`）可创建租户、查看配额、调整限额
  - 各租户 `admin` 可开关本租户用户登录
  - 登录/注册页支持 `?tenant_id=` 预填租户 ID，缺省为 `guest`（平台管理员仍使用租户 `default`）
- **租户配额**：文件总数 / 单文件大小 / 每日新建会话 / 单会话轮次 / 每日语音输入 / 每日 TTS（默认均为 5）
- **文档导入**：本地上传 `POST /api/v1/documents/import`（可按文件填 `title` / `source`）；链接导入 `POST /api/v1/documents/import-links`（异步下载后建索引）。直链路径需以支持的扩展名结尾；另支持**有道云笔记公开分享链接**（富文本/Markdown/表格转 Markdown，PDF 等附件按原文件下载）。知识库内按内容 MD5 去重；经 **Redis 索引队列**异步构建向量索引（限流、重试、崩溃回灌）；**索引成功后删除本地文件**。纯上传且无有效 `source` 的文档此后不可重新索引；带 http(s) 来源的链接文档可重新拉取再索引（失败会保留源文件以便重试）
- **链接增量同步**：直链 / 有道分享支持条件拉取（ETag / Last-Modified / 内容 MD5）；Cron 定时、HMAC Webhook（`POST /api/v1/webhooks/link-sync`）与手动 `POST /api/v1/documents/sync`
- **文档解析 / OCR**：PDF、Office（DOCX/XLSX/PPTX）、Markdown/HTML/文本/CSV/JSON、图片；扫描 PDF / 图片 / 无文字 PPTX·DOCX 调用外部 Vision OCR（如 SiliconFlow `deepseek-ai/DeepSeek-OCR`）
- **知识库分类目录**：多知识库 + 树形目录；导入归属、列表筛选、检索过滤（含子目录）；租户内知识库共享可读
- **向量检索**：可配置 `redis` 或 `milvus_lite`（Eino Indexer/Retriever + OpenAI 兼容 Embedding）
- **Hybrid 检索**：稠密向量 + Redis BM25（RRF 融合）；`milvus` 模式自动维护 BM25 sidecar
- **检索形态（可开关）**
  - Query 改写 / 多路召回、子问题分解、意图路由（simple / multi_hop / keyword / broad）
  - HyDE（假想答案 embed）、标题/摘要多向量、MMR 多样性、邻域扩展（小块检索 → 同文档前后 chunk）
  - 时效 boost（`updated_at` / `indexed_at`）、format facet、跨 KB（`knowledge_base_ids` 各路 RRF）
  - 重排始终用原问题，避免改写 / HyDE / 分解偏移意图
- **结构切分**：PDF/PPTX 按页、XLSX 按工作表、Markdown/HTML 按标题；超长段再 Recursive，保留 `page`/`section` meta
- **引用后校验**：生成完成后校验 `[n]` 是否落在 sources 内，清洗幻觉引用；对话引用片段展示并可点击打开 `source` 链接
- **Agent / Workflow**：Eino ReAct + `knowledge_retrieve` 多步检索（`POST /api/v1/chat/agent`）；标准线性 RAG 走 `/chat/query`（均为 SSE）
- **Rerank**：OpenAI 兼容 Cross-Encoder（如 SiliconFlow `BAAI/bge-reranker-v2-m3`）
- **语音**：ASR 语音输入（SenseVoice / OpenAI 兼容 transcriptions）+ TTS 回答朗读（CosyVoice / OpenAI 兼容 speech）
- **问答反馈**：对助手回答点赞/点踩/1–5 分；为用户问题标注相关文档，用于文档召回率
- **检索可观测**：文档分块列表、索引构建历史、文档召回率（Hit@K）与引用次数
- **Golden Eval**：JSONL 评测集 + Hit@K / Recall@K / MRR（`cmd/eval`）
- **MCP**：知识库 Full 工具集（`mark3labs/mcp-go`）。主服务挂载 Streamable HTTP `/mcp`（JWT）；本地也可用 `cmd/mcp` stdio 接入 Cursor / Claude Desktop
- **大模型回答**：OpenAI 兼容 Chat（默认硅基流动 `deepseek-ai/DeepSeek-V4-Flash`，`eino-ext/components/model/openai`）
- **记忆机制**
  - 短期记忆：Redis List（会话级，带 TTL）
  - 长期记忆：PostgreSQL `messages` / `conversations`（问答原文双写；每轮同时写入短期与长期）
  - 历史压缩：超出条数/token 预算时对「上次摘要之后」的活跃对话做 LLM 滚动摘要；摘要双写 Redis `memory:summary:{session_id}` 与 `conversations.summary`（含 `summarized_at`）；读取优先 Redis，缺失回退 PG 并回填；再按 token 预算裁剪后注入 prompt
  - 用户级记忆：跨会话摘要按**租户 + 用户 + 知识库**（Redis `memory:user_cross:…` / `user_memories`）；长期画像按**租户 + 用户**跨知识库共用（Redis `memory:user_profile:…` / `user_profiles`）。会话摘要落盘后合并跨会话层，并按阈值提炼画像；注入顺序为画像 → 跨会话摘要 → 本会话摘要 → 最近原文（`anonymous` 跳过）

## 架构

```
客户端
  │
  ▼
HTTP API (Gin) + JWT
  ├─ 公开：注册 / 登录 / health
  ├─ MCP：/mcp（Streamable HTTP，需 JWT；mcp.enabled）
  ├─ 管理（需登录）
  │    ├─ 平台管理员：创建租户 / 租户列表 / 配额
  │    └─ 租户管理员：用户列表 / 开关登录
  ├─ 文档导入 → 落盘 / 链接异步下载 + PostgreSQL 记录 → Redis 索引队列 → Index Pipeline
  │                                      ├─（链接）按 Source 拉取直链或有道分享正文/附件
  │                                      ├─ Parser（PDF/Office/文本/图片 OCR）
  │                                      ├─ Recursive / 结构切分
  │                                      ├─ Embedding
  │                                      ├─ Vector Store（redis / milvus_lite）
  │                                      ├─ BM25 sidecar（hybrid + milvus 时）
  │                                      └─ 成功后删除本地上传文件
  └─ 问答检索 →（可选）意图路由
               →（可选）改写 / 子问题分解 / HyDE 多路
               → 短期/长期记忆
               → Dense（+ 标题多向量）+ BM25（可选 Hybrid/RRF）
               →（可选）跨 KB 各路 → 跨路 RRF → 时效 boost → MMR → Rerank
               → TopK →（可选）邻域扩展 → Chat Generate → citation 校验 → 回写记忆
  └─ Agent 问答 → ReAct（knowledge_retrieve 多步，同款 retrieve）→ citation 校验 → 回写记忆
  └─ 链接同步 → Cron / Webhook / 手动 sync → 条件拉取 → 变更则入索引队列
  └─ 语音 → ASR 转写提问 / TTS 朗读回答（计入租户日配额）
```

索引队列：`kb:index:queue`（等待） / `kb:index:active`（在途） / `kb:index:dlq`（死信） / `kb:index:lock:<doc_id>`（执行租约）。多实例共用同一个 Redis 时，同一文档靠租约互斥；只有没有有效租约的在途任务才会被搬回等待队列。持有者崩溃后，重新索引最多等待一个 `index_lock_ttl_seconds`（默认 30 秒）。`rag.index_workers` 控制并发，失败按 `index_max_retries` 重试。

## 快速开始

### 1. 启动依赖

```bash
# 默认：PostgreSQL + Redis Stack
docker compose up -d

# 若使用 milvus_lite 向量索引，额外启动本地 Milvus Standalone
docker compose --profile milvus up -d
```

PostgreSQL 映射 `15433`，Redis 映射 `16379`。本地 `configs/config.yaml` 默认 `vector_index.provider: milvus_lite`，Docker 应用镜像默认 `redis`。

### 2. 配置环境变量

```bash
cp .env.example .env
# 编辑 .env，填入 CHAT_API_KEY 与 EMBEDDING_API_KEY
```

> 容器内还支持 `REDIS_PASSWORD`（可置空覆盖本地 yaml）、`JWT_SECRET`、`VECTOR_INDEX_PROVIDER`、`MILVUS_ADDRESS` 等。

> 对话与 Embedding 均使用 OpenAI 兼容接口（OpenAI / DeepSeek / SiliconFlow / 通义等）。
> 维度需与向量库一致：Redis 对齐 `redis.vector_dim`，Milvus 对齐 `milvus.dimension`（`BAAI/bge-m3` 为 1024）。对 bge-m3 不要传 `embedding.dimensions`（SiliconFlow 会报 20015）。

### 3. 选择向量索引后端

`configs/config.yaml`：

```yaml
vector_index:
  provider: "milvus_lite"   # 或 redis

milvus:
  address: "localhost:19530"
  collection: "kb_docs"
  metric_type: "COSINE"
  dimension: 1024
  connect_timeout_seconds: 10
  init_timeout_seconds: 60   # Indexer/Retriever（含 LoadCollection）；超时请检查 MinIO 对象是否丢失
```

也可用环境变量覆盖：`VECTOR_INDEX_PROVIDER=milvus_lite`、`MILVUS_ADDRESS=localhost:19530`、`MILVUS_INIT_TIMEOUT_SECONDS=60`。

> 说明：官方 Milvus Lite（本地 `.db` 文件）目前主要面向 Python；本项目 Go 侧通过 gRPC 连接本地 Milvus Standalone，配置项命名为 `milvus_lite`，便于本地轻量部署。compose 的 MinIO 使用 Chainguard 镜像（`cgr.dev/chainguard/minio`），避免 Docker Hub 下架导致拉取失败。

### 3.1 Hybrid + Rerank（可选，默认开启）

```yaml
rag:
  hybrid_enabled: true   # 稠密向量 + BM25，RRF 融合
  candidate_k: 20        # 每路候选；0 = top_k*4
  rrf_k: 60

rerank:
  enabled: true
  model: "BAAI/bge-reranker-v2-m3"
  base_url: "https://api.siliconflow.cn/v1"
  # api_key 留空则复用 embedding.api_key
  top_n: 5
```

环境变量：`RERANK_API_KEY`、`RERANK_BASE_URL`、`RERANK_MODEL`。

> milvus 模式下首次开启 Hybrid 后，需对已有文档执行一次 **重新索引**，以写入 BM25 sidecar。
> redis 向量模式直接复用索引上的 `content`/`title` TEXT 字段，无需额外同步。

### 3.2 Query 改写 / 多路召回（可选，默认开启）

```yaml
rag:
  query_expand_enabled: true
  query_expand_n: 2                 # 额外改写条数（不含原问题）
  query_expand_timeout_seconds: 20
```

关闭：`query_expand_enabled: false`。改写失败时自动回退为单路原问题检索。开启意图路由后，`simple` / `keyword` 等意图可能跳过改写以控延迟。

### 3.2.1 检索形态进阶（P0 / P1，可开关）

```yaml
rag:
  # HyDE：假想答案 embed 作为额外召回一路（额外 LLM；默认关）
  hyde_enabled: false
  hyde_timeout_seconds: 20
  # MMR：融合候选多样性选择（lambda 越大越偏相关）
  mmr_enabled: true
  mmr_lambda: 0.5
  # 邻域扩展：命中小块后拼同文档前后 chunk 再进 prompt（无需重索引）
  neighbor_expand_enabled: true
  neighbor_window: 1
  # 子问题分解：对比 / 多跳题拆子查询分路召回
  query_decompose_enabled: true
  query_decompose_n: 3
  query_decompose_timeout_seconds: 20
  # 意图路由：按 simple / multi_hop / keyword / broad 开关 expand/decompose/hyde/hybrid
  query_routing_enabled: true
  query_routing_timeout_seconds: 10
  # 多向量：索引额外写标题/摘要向量，检索 RRF（需重索引后完整生效）
  multi_vector_enabled: true
  # 时效 boost：按 updated_at / indexed_at 衰减加权（需重索引写入时间戳）
  recency_boost_enabled: true
  recency_weight: 0.3
  recency_half_life_days: 30
```

问答请求还可传：

- `formats`：文档格式 facet（如 `pdf` / `md` / `docx`），多个为 OR
- `knowledge_base_ids`：跨知识库融合；与 `knowledge_base_id` 合并去重后各 KB 独立召回再 RRF

> 开启 `multi_vector_enabled` / `recency_boost_enabled` 后，请对已有文档 **重新索引**，否则标题向量与时间戳 meta 不完整（旧索引仍可检索，对应能力自动降级）。

### 3.3 结构切分 + 引用后校验

```yaml
rag:
  structure_split_enabled: true   # 页/表/标题结构切分
  citation_validate_enabled: true # 清洗越界 [n]
  citation_filter_sources: false  # true 时 done 仅保留被引用的 sources
```

结构切分变更后，需对已有文档执行 **重新索引** 才能生效。流式场景下 `delta` 为原始生成；`done.answer` 与写入记忆的内容为校验后的最终回答。

### 3.4 Golden Eval（检索质量回归）

将 `examples/kb_securities_*.md` 导入知识库并索引完成后，按实际 `knowledge_base_id` / `tenant_id` 编辑 `examples/eval/golden.jsonl`，然后：

```bash
make eval
# 或
go run ./cmd/eval -config configs/config.yaml \
  -golden examples/eval/golden.jsonl -k 5 -out /tmp/eval-report.json
```

输出 Hit@K / Recall@K / MRR。样例相关性可用 `relevant_contains`（内容子串）、`relevant_doc_ids`、`relevant_titles` 任一标注。

### 3.5 Agent 多步检索（可选）

```yaml
agent:
  enabled: true   # false 时不注册 /chat/agent
  max_steps: 4    # 约等于检索轮次上限（内部 MaxRunSteps = max_steps*3）
  tool_top_k: 5
```

与线性 RAG（`/chat/query` 一次检索）不同，Agent 使用 Eino ReAct，由模型按需多次调用 `knowledge_retrieve`（与标准检索同款：Hybrid / 路由 / 改写·分解 / 多向量 / MMR / Rerank / 邻域），SSE 会额外推送 `step` / `tool_start` / `tool_result`。延迟与费用更高，适合需要多跳检索的问题。

### 3.6 扫描件 / 图片 OCR

解析器先抽 PDF 内嵌文本；**图片页、扫描件、乱码 CJK PDF** 以及 **PNG/JPG 等图片** 调用外部 Vision OCR。无文字的 PPTX 幻灯片 / DOCX 会识别 `media` 里的图片。扫描 PDF 将**整份文件**一次提交给模型（不在本机渲染分页）。

```yaml
rag:
  ocr:
    enabled: true
    api_key: ""   # 留空则复用 embedding.api_key
    base_url: "https://api.siliconflow.cn/v1"
    model: "deepseek-ai/DeepSeek-OCR"
    prompt: "Free OCR."
    timeout_seconds: 120
    max_tokens: 4096
  index_job_timeout_minutes: 60
```

环境变量 `OCR_API_KEY` / `OCR_BASE_URL` / `OCR_MODEL` / `OCR_TIMEOUT_SECONDS` 可覆盖。关闭：`rag.ocr.enabled: false`。

### 3.7 链接增量同步

对 `sync_enabled=true` 的链接文档（直链 / 有道分享）做条件拉取：优先 ETag / Last-Modified，否则比内容 MD5；有变更才落盘并入索引队列。

```yaml
sync:
  enabled: true
  interval_minutes: 30
  batch_size: 20
  webhook_secret: ""          # 或 SYNC_WEBHOOK_SECRET；未配置时 Webhook 返回 503
  inflight_ttl_seconds: 60
```

触发方式：

1. **Cron**：进程内定时（`interval_minutes`）
2. **Webhook**：`POST /api/v1/webhooks/link-sync`，请求头 `X-Sync-Signature: sha256=<HMAC-SHA256(body)>`
3. **手动**：登录后 `POST /api/v1/documents/sync`（可指定文档 ID）

### 3.7 语音输入 / 回答朗读（可选，默认开启）

```yaml
asr:
  enabled: true
  model: "FunAudioLLM/SenseVoiceSmall"
  base_url: "https://api.siliconflow.cn/v1"
  language: "zh"
  max_audio_mb: 8
  # api_key 留空则复用 embedding.api_key

tts:
  enabled: true
  model: "FunAudioLLM/CosyVoice2-0.5B"
  voice: "anna"          # 可换 bella、alex 等
  max_chars: 4000
  # api_key 留空则复用 asr / embedding
```

环境变量：`ASR_API_KEY`、`ASR_BASE_URL`、`ASR_MODEL`、`TTS_API_KEY`、`TTS_BASE_URL`、`TTS_MODEL`、`TTS_VOICE`。关闭：`asr.enabled: false` / `tts.enabled: false`。

### 4. 启动服务

本地（需 Go 1.26+）：

```bash
go run ./cmd/server -config configs/config.yaml
# 或
make run
```

首次启动会在日志中打印 `default` 租户 `admin` 的初始密码（仅创建时一次）。生产请用 `JWT_SECRET` 覆盖默认密钥。

Docker（构建后端 + 前端镜像并与依赖一起启动，默认向量库为 Redis）：

```bash
make docker-up
# 等价：docker compose --profile app up -d --build
# 仅构建：make docker-build
```

- API：http://localhost:8090（实例 `app-1`）、http://localhost:8091（实例 `app-2`）
- Web：http://localhost:5173（nginx 静态资源；`/api`、`/health` 在两个 app 实例间分流）
- 文档 OSS（`docs-minio`）：API `localhost:19000`，控制台 `localhost:19001`（与 Milvus 的 MinIO 无关）

Milvus 模式：

```bash
VECTOR_INDEX_PROVIDER=milvus_lite docker compose --profile app --profile milvus up -d --build
```

后端镜像使用 `configs/config.docker.yaml`（服务名 `postgres`/`redis`，JSON 日志）。Docker 默认 `rag.storage.provider=oss`，对象写入 `docs-minio` 桶 `eino-rag-docs`；可用 `STORAGE_PROVIDER=local` 回退本地卷。本机 `configs/config.yaml` 默认仍为 `local`（`upload_dir=./storage/uploads`）。默认监听 `:8090`，已启用 CORS。

### 5. 认证（租户 + JWT）

启动时会自动确保存在租户 `default` 及其管理员 `admin`。业务 API 均需 `Authorization: Bearer <token>`。

```bash
# 使用日志中的 default/admin 密码登录
curl -X POST http://localhost:8090/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"tenant_id":"default","username":"admin","password":"<日志中的初始密码>"}'
# 响应 data.token → 后续请求头: Authorization: Bearer <token>

# 当前用户
curl http://localhost:8090/api/v1/auth/me \
  -H "Authorization: Bearer <token>"
```

**平台管理员**（`default` 租户的 `admin`）可创建租户。新租户会自动创建 `admin`，密码同样只写服务日志，响应里只有 `admin_username`。

```bash
curl -X POST http://localhost:8090/api/v1/tenants \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"code":"acme","name":"Acme 公司"}'
```

其他租户可自助注册（`default` 不允许）：

```bash
curl -X POST http://localhost:8090/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"tenant_id":"acme","username":"alice","password":"secret1"}'
```

### 6. 启动 Web 前端（可选）

前后端分离：后端 API `:8090`，前端 Vite 开发服 `:5173`。

### 6.1 启动手机端（可选）

Flutter 客户端（iOS / Android）：登录、配置服务端与默认知识库/目录、扫描录入、流式对话检索。详见 [mobile/README.md](mobile/README.md)。

```bash
cd mobile
flutter pub get
flutter run
```

Android 模拟器默认连接 `http://10.0.2.2:8090`，iOS 模拟器可用 `http://127.0.0.1:8090`，真机请填电脑局域网 IP。

```bash
cd web
npm install
npm run dev
# 或在仓库根目录：make web-install && make web
```

浏览器打开 http://localhost:5173 。开发模式下 Vite 会把 `{VITE_BASE}/api`、`{VITE_BASE}/health` 代理到后端；生产构建通过 `web/.env.production` 的 `VITE_API_BASE` 直连后端（依赖 CORS）。反向代理子路径时设置 `VITE_BASE=/rag`（开发打开 http://localhost:5173/rag/ ）。

Docker 前端镜像（`web/Dockerfile`）构建时默认 `VITE_API_BASE=`（同源），由 nginx 反代后端，无需改 `.env.production`。子路径用构建参数 `VITE_BASE`（默认 `/`）。

前端能力：登录/注册（`?tenant_id=` 预填租户 ID，未提供时默认 `guest`）、中英文界面切换、知识库 CRUD、目录树、文档导入（本地上传可填标题与来源 URL；**链接文档**支持直链与有道云笔记公开分享）/列表/删除/重新索引/分块与召回、带会话记忆的知识问答（标准 RAG / Agent，引用可点开来源）、语音输入与朗读、回答反馈、用户管理；平台管理员另有租户管理与配额配置。索引成功后源文件已清理、且无有效文档链接 `source` 的条目会禁用重新索引。平台管理员登录时需把租户 ID 改为 `default`。

## API

除特别注明外，均需 `Authorization: Bearer <token>`。`user_id` / `tenant_id` 由 JWT 注入，请求体不必也不应伪造。

### 认证与管理

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/auth/register` | 注册（公开；`default` 租户拒绝） |
| POST | `/api/v1/auth/login` | 登录（公开） |
| GET | `/api/v1/auth/me` | 当前用户 |
| GET | `/api/v1/users` | 本租户用户列表 |
| PUT | `/api/v1/users/login-enabled` | 租户 admin 开关登录 |
| POST | `/api/v1/tenants` | 平台管理员创建租户 |
| GET | `/api/v1/tenants` | 平台管理员租户列表与用量 |
| PUT | `/api/v1/tenants/limits` | 平台管理员调整配额 |
| GET | `/health` | 健康检查（公开） |

```bash
# 租户 admin 禁止某用户登录
curl -X PUT http://localhost:8090/api/v1/users/login-enabled \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"username":"alice","enabled":false}'

# 调整租户配额
curl -X PUT http://localhost:8090/api/v1/tenants/limits \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"code":"acme","max_files":20,"max_file_size_mb":50,"max_sessions":20,"max_turns":30,"max_voice_inputs":20,"max_tts":20}'
```

### 知识库

```bash
# 创建知识库
curl -X POST http://localhost:8090/api/v1/knowledge-bases \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"证券合规库","description":"合规与制度文档"}'

# 列表 / 详情 / 更新 / 删除
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/knowledge-bases?page=1&page_size=10"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/knowledge-bases/1"
curl -X PUT http://localhost:8090/api/v1/knowledge-bases/1 \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"证券合规库","description":"更新说明"}'
curl -X DELETE http://localhost:8090/api/v1/knowledge-bases/1 \
  -H "Authorization: Bearer <token>"
```

### 分类目录（树形）

```bash
# 在知识库下创建目录（parent_id 可省略表示根目录）
curl -X POST http://localhost:8090/api/v1/knowledge-bases/1/directories \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"合规制度","description":"红线与适当性","sort_order":1}'

curl -X POST http://localhost:8090/api/v1/knowledge-bases/1/directories \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"融资融券","parent_id":1,"sort_order":2}'

# 获取目录树
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/knowledge-bases/1/directories"

# 更新 / 删除目录
curl -X PUT http://localhost:8090/api/v1/directories/1 \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"合规制度","sort_order":1}'
curl -X DELETE http://localhost:8090/api/v1/directories/2 \
  -H "Authorization: Bearer <token>"
```

### 导入文档

支持一次上传多个文件（表单字段 `file` 或 `files` 均可重复出现）。导入时会计算文件内容 MD5，**同一知识库内**已存在相同 MD5 的文件会返回成功并标记 `duplicated=true`，不重复落盘、不触发索引构建。

支持格式：PDF、DOCX、XLSX/XLSM、PPTX、HTML、Markdown、TXT、CSV、JSON、常见图片。不支持旧版 `.doc`。

单次文件数与单文件大小同时受 `rag.max_upload_*` 与租户配额约束。当前限额：`GET /api/v1/system/upload-limits`。

```bash
# 单文件
curl -X POST http://localhost:8090/api/v1/documents/import \
  -H "Authorization: Bearer <token>" \
  -F "file=@./examples/kb_securities_01_compliance.md" \
  -F "title=合规红线" \
  -F "source=https://intranet.example.com/docs/compliance.md" \
  -F "knowledge_base_id=1" \
  -F "directory_id=1"

# 多文件（title / source 与 file 按顺序一一对应）
curl -X POST http://localhost:8090/api/v1/documents/import \
  -H "Authorization: Bearer <token>" \
  -F "file=@./examples/kb_securities_01_compliance.md" \
  -F "file=@./examples/kb_securities_02_suitability.md" \
  -F "title=合规红线" \
  -F "title=适当性管理" \
  -F "source=https://intranet.example.com/docs/compliance.md" \
  -F "source=https://intranet.example.com/docs/suitability.md" \
  -F "knowledge_base_id=1" \
  -F "directory_id=1"
```

未传 `knowledge_base_id` 时，会自动归入该用户的「默认知识库」。新文件导入后状态：`pending` → `indexing` → `ready` / `failed`。可选字段 `title`、`source` 均可重复提交，与 `file`/`files` **按顺序一一对应**；某项留空时标题回退为文件名。若只传 1 个 `source` 则应用到本次全部文件；只传 1 个 `title` 且多文件时仅作用于第一个文件。`source` 通常为原文 URL，对话引用片段中会展示并可点击打开。

索引成功后会删除本地上传文件并清空 `file_path`；列表/详情返回 `source_available=false`。索引失败会保留源文件，便于重试。

### 链接导入文档

`POST /api/v1/documents/import-links`：提交标题 + URL，服务端立即落库，由索引队列在构建前异步下载。单次条数与单文件大小上限与本地上传相同（`rag.max_upload_*` ∩ 租户配额）。

支持两类链接：

1. **文档直链**：路径以支持的扩展名结尾，可带查询参数（如 `https://example.com/a.pdf?token=1`）
2. **有道云笔记公开分享**：如 `https://share.note.youdao.com/s/xxxx`、带 `id` 的 noteshare 页面。富文本 / Markdown / 表格笔记会转为 Markdown；PDF、Office、图片等附件按原格式下载

```bash
curl -X POST http://localhost:8090/api/v1/documents/import-links \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{
    "knowledge_base_id": 1,
    "directory_id": 1,
    "items": [
      {"title": "合规红线", "url": "https://intranet.example.com/docs/compliance.md"},
      {"title": "有道分享", "url": "https://share.note.youdao.com/s/xxxx"}
    ]
  }'
```

`source` 字段保存为提交的 URL。索引成功后本地副本同样会清理；重新索引时若本地文件已不在，会按 `source` 再次拉取。链接导入默认开启 `sync_enabled`，可参与增量同步（见 §3.7）。

### 查询文档

```bash
curl -H "Authorization: Bearer <token>" \
  "http://localhost:8090/api/v1/documents?knowledge_base_id=1&directory_id=1"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1/chunks"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1/index-builds"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1/recall?k=5"
```

### 删除文档

删除文档会**级联清理**：向量索引中的全部 chunk → 仍存在的本地上传文件 → PostgreSQL 记录。索引中（`indexing`）的文档会拒绝删除。重新索引前也会先删旧向量，避免残留污染检索。已经索引成功的文档通常已无本地源文件。

```bash
# 单文档
curl -X DELETE http://localhost:8090/api/v1/documents/1 \
  -H "Authorization: Bearer <token>"

# 批量
curl -X POST http://localhost:8090/api/v1/documents/delete \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"ids":[1,2,3]}'
```

### 重新索引

对已导入文档重新触发异步索引构建（适用于索引失败重试，或配置变更后重建）。文档 ID 放在请求 body，支持一次多个；不存在、正在 `indexing`、源文件已清理且 `source` 不是可再次拉取的文档/有道链接、或请求内重复的 ID 会跳过。链接导入的文档可在无本地文件时按 `source` 重新下载。

```bash
curl -X POST http://localhost:8090/api/v1/documents/reindex \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"ids":[1,2,3]}'
```

### 知识库问答（SSE，带记忆，可按分类过滤）

```bash
curl -N -X POST http://localhost:8090/api/v1/chat/query \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -H "Accept: text/event-stream" \
  -d '{
    "session_id": "s-demo-001",
    "knowledge_base_id": 1,
    "knowledge_base_ids": [1, 2],
    "directory_id": 1,
    "formats": ["md", "pdf"],
    "query": "从业人员有哪些合规红线？"
  }'
```

指定 `directory_id` 时会包含该目录及其子目录文档。`formats` 按文档格式 facet 过滤（多个为 OR）；`knowledge_base_ids` 与 `knowledge_base_id` 合并后做跨 KB 融合检索。同一 `session_id` 会自动带上短期/长期对话上下文。SSE 事件：`meta` → `delta` → `done`（含 sources）/ `error`。

配额：`GET /api/v1/chat/quota`（今日剩余新建会话、语音输入、TTS 次数）。

### Agent 多步问答

需 `agent.enabled: true`。请求体与 `/chat/query` 相同：

```bash
curl -N -X POST http://localhost:8090/api/v1/chat/agent \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{
    "session_id": "s-agent-001",
    "knowledge_base_id": 1,
    "query": "对比合规红线与适当性评估各自关注什么？"
  }'
```

SSE 事件：`meta` → `step` / `tool_start` / `tool_result`（可多轮）→ `delta` → `done`（含 sources）。

### 语音

```bash
# 语音转写（webm / mp3 / wav / m4a / ogg 等）
curl -X POST http://localhost:8090/api/v1/chat/transcribe \
  -H "Authorization: Bearer <token>" \
  -F "file=@./recording.webm"

# 文本朗读（返回音频二进制）
curl -X POST http://localhost:8090/api/v1/chat/speech \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"text":"从业人员不得泄露内幕信息。"}' \
  --output answer.mp3
```

### 历史、会话、反馈

```bash
# 会话列表（需 knowledge_base_id）
curl -H "Authorization: Bearer <token>" \
  "http://localhost:8090/api/v1/chat/sessions?knowledge_base_id=1"

# 长期记忆
curl -H "Authorization: Bearer <token>" \
  "http://localhost:8090/api/v1/chat/history?session_id=s-demo-001"

# 对助手回答点赞 / 评分（vote 空字符串或 score=0 表示取消该项）
curl -X PUT http://localhost:8090/api/v1/chat/feedback \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"session_id":"s-demo-001","message_id":12,"vote":"up","score":5}'

# 为用户问题标注相关文档（doc_ids 空数组表示清除）
curl -X PUT http://localhost:8090/api/v1/chat/relevance \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"session_id":"s-demo-001","message_id":11,"knowledge_base_id":1,"doc_ids":["1"]}'
```

## 配置说明

见 `configs/config.yaml`：

| 区块 | 说明 |
|------|------|
| `server` | 监听地址（默认 `:8090`）、Gin mode |
| `log` | zap：level / encoding（console \| json）；`rotate_daily` / `max_age_days` 按日轮转与归档保留 |
| `jwt` | HS256 密钥、有效期、issuer（生产用 `JWT_SECRET`） |
| `postgres` | 文档导入记录、长期消息、会话摘要与用户记忆（`conversations.summary` / `user_memories` / `user_profiles`；`connect_timeout_seconds`） |
| `redis` | 短期记忆、会话/用户摘要缓存、索引队列；`provider=redis` 时兼作向量索引 |
| `vector_index` | 向量后端：`redis` / `milvus_lite` |
| `milvus` | `provider=milvus_lite` 时的连接与集合配置（含 `connect_timeout_seconds` / `init_timeout_seconds`） |
| `chat` | OpenAI 兼容对话大模型（默认硅基流动 `deepseek-ai/DeepSeek-V4-Flash`，`timeout_seconds`） |
| `embedding` | OpenAI 兼容向量模型（超时、拆批、重试、并发） |
| `rag` | 切分 / TopK / Hybrid / 改写·分解·路由 / HyDE·MMR·邻域 / 多向量·时效 / 结构切分 / 引用校验 / 索引队列 / OCR / 上传上限 |
| `rerank` | Cross-Encoder 重排 |
| `asr` | 语音输入转写（SiliconFlow SenseVoice / OpenAI 兼容 transcriptions） |
| `tts` | 问答结果朗读（SiliconFlow CosyVoice / OpenAI 兼容 speech） |
| `memory` | 短期 TTL/窗口、长期窗口、会话摘要开关与触发、`keep_recent_messages`、token 预算；用户记忆开关、TTL、注入预算、`profile_update_every_n_merges` |
| `agent` | ReAct Agent（enabled / max_steps / tool_top_k） |
| `sync` | 链接增量同步（Cron 间隔 / 批次 / Webhook 密钥 / 在途 TTL） |
| `mcp` | MCP HTTP 开关（`enabled`，缺省 true；stdio 见 `cmd/mcp`） |

### MCP（Cursor / Claude Desktop）

工具覆盖知识库 / 目录 / 文档 CRUD、导入与同步、`ask` / `agent_ask`、会话与反馈等（不含语音、租户平台管理、Webhook）。身份只来自 JWT，不可在工具参数里伪造 `user_id`。

**HTTP（随 `cmd/server`）**：`mcp.enabled: true`（默认）时挂载 `http://localhost:8090/mcp`，请求头 `Authorization: Bearer <JWT>`。

**stdio（`cmd/mcp`）**：会拉起与主服务相同的依赖（Postgres / Redis / 索引队列）。**不要**与 `cmd/server` 同时消费同一队列，以免两套 worker 抢任务；即便同时跑，租约也会避免同一文档被并行索引。本地单进程调试用 stdio，生产优先 HTTP。

```bash
# 优先 JWT
export RAG_MCP_TOKEN='<login 拿到的 JWT>'
# 或登录凭据
export RAG_MCP_TENANT=guest RAG_MCP_USERNAME=alice RAG_MCP_PASSWORD='***'

go run ./cmd/mcp -config configs/config.yaml
```

Cursor `mcp.json` 示例：

```json
{
  "mcpServers": {
    "eino-rag": {
      "command": "go",
      "args": ["run", "./cmd/mcp", "-config", "configs/config.yaml"],
      "cwd": "/path/to/eino-repository-rag",
      "env": {
        "RAG_MCP_TOKEN": "<jwt>"
      }
    }
  }
}
```

## 目录结构

```
cmd/server/          # HTTP 服务入口（含 /mcp）
cmd/mcp/             # MCP stdio 入口
cmd/eval/            # Golden 检索评测
configs/             # 本地 / Docker 配置
internal/
  asr/               # 语音转写客户端
  tts/               # 语音合成客户端
  auth/              # JWT 签发与中间件
  config/            # 配置加载与环境变量覆盖
  handler/           # HTTP Handler
  logger/            # zap + Gin 中间件
  mcp/               # MCP 工具与 Streamable HTTP / stdio
  memory/            # 短期(Redis) + 长期(PG) + 会话/用户级滚动摘要与画像
  model/             # PostgreSQL 模型
  ocr/               # 外部 Vision OCR 客户端（DeepSeek-OCR）
  rag/               # Eino RAG 流水线、解析、索引队列
  repository/        # 数据访问
  server/            # 路由（含 CORS）
  service/           # 业务编排
  storage/           # 文档原始文件存储（local / S3 兼容 OSS）
web/                 # Vue 3 + Element Plus 前端
mobile/              # Flutter 手机端（iOS / Android）
storage/uploads/     # local 模式下上传文件落盘
examples/            # 示例知识库文档与 golden.jsonl
docker-compose.yml   # Postgres / Redis / docs-minio / Milvus / app / web
```

## 技术栈

- Go + Gin（`gin-contrib/cors`）+ zap
- CloudWeGo Eino / Eino-Ext（OpenAI Chat、OpenAI Embedding、Redis/Milvus Indexer/Retriever、Recursive Splitter）
- PostgreSQL + GORM
- Redis Stack（短期记忆、滚动摘要缓存、索引队列；可选向量检索 + BM25）
- Milvus Standalone（可选，对应 `milvus_lite` 配置）
- SiliconFlow 兼容 Vision OCR（DeepSeek-OCR）
- Vue 3 + Vite + Element Plus + Vue Router + Vue I18n + Axios
- Flutter（mobile：iOS / Android）
