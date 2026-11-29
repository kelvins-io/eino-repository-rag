# eino-repository-rag

[English](README.en.md) | [中文](README.md)

Enterprise knowledge-base RAG service built on [CloudWeGo Eino](https://github.com/cloudwego/eino): multi-tenant JWT auth, document ingest with async indexing, hybrid retrieval, streaming Q&A, plus a Vue 3 Chinese/English admin UI and a Flutter mobile client.

Frontend details: [web/README.en.md](web/README.en.md). Mobile app: [mobile/README.md](mobile/README.md).

## Features

- **Multi-tenant auth**: tenants + user register/login; JWT (HS256); identity comes from the token, clients cannot forge `user_id`
  - Startup ensures tenant `default` and its `admin` (initial password is logged once)
  - Self-registration is blocked on `default`; other tenants can register
  - Platform admin (`default` / `admin`) can create tenants, view quotas, and update limits
  - Each tenant `admin` can enable/disable login for users in that tenant
  - Login and register accept `?tenant_id=` to prefill the tenant ID, and default to `guest` when it is absent (platform admin still uses tenant `default`)
- **Tenant quotas**: total files / max file size / new sessions per day / turns per session / voice inputs per day / TTS per day (defaults are all 5)
- **Document import**: local upload `POST /api/v1/documents/import` (optional per-file `title` / `source`); link import `POST /api/v1/documents/import-links` (async download then index). Direct links must end with a supported extension; **Youdao Cloud Note public share links** are also supported (rich text/Markdown/tables → Markdown; PDF and other attachments downloaded as-is). MD5 dedup within a knowledge base; async vector indexing via a **Redis index queue** (rate limit, retries, crash recovery); **local files are deleted after a successful index**. Pure uploads without a valid `source` cannot be reindexed afterward; http(s) link documents can be fetched again on reindex (failed jobs keep the source file for retry)
- **Link incremental sync**: conditional fetch for direct URLs / Youdao shares (ETag / Last-Modified / content MD5); Cron, HMAC webhook (`POST /api/v1/webhooks/link-sync`), and manual `POST /api/v1/documents/sync`
- **Parsing / OCR**: PDF, Office (DOCX/XLSX/PPTX), Markdown/HTML/text/CSV/JSON, images; scanned PDFs / images / text-less PPTX·DOCX call an external Vision OCR (e.g. SiliconFlow `deepseek-ai/DeepSeek-OCR`)
- **Knowledge bases and directories**: multiple KBs + directory tree; import targeting, list filters, retrieval filters (including children); KBs are readable across the tenant
- **Vector search**: `redis` or `milvus_lite` (Eino Indexer/Retriever + OpenAI-compatible embedding)
- **Hybrid retrieval**: dense vectors + Redis BM25 (RRF fusion); `milvus` mode maintains a BM25 sidecar
- **Retrieval morphology (toggleable)**
  - Query rewrite / multi-query recall, sub-question decomposition, intent routing (`simple` / `multi_hop` / `keyword` / `broad`)
  - HyDE (hypothetical-answer embed), title/summary multi-vector, MMR diversity, neighbor expand (hit small chunk → adjacent chunks in the same doc)
  - Recency boost (`updated_at` / `indexed_at`), format facet, cross-KB (`knowledge_base_ids` with per-KB RRF)
  - Rerank always uses the original question so rewrite / HyDE / decompose do not shift intent
- **Structure-aware split**: PDF/PPTX by page, XLSX by sheet, Markdown/HTML by heading; oversize segments go through Recursive split, keeping `page`/`section` meta
- **Citation post-check**: after generation, drop `[n]` citations that are not in `sources`; chat citations show and open the document `source` URL when present
- **Agent / workflow**: Eino ReAct + `knowledge_retrieve` multi-step retrieval (`POST /api/v1/chat/agent`); linear RAG uses `/chat/query` (both SSE)
- **Rerank**: OpenAI-compatible cross-encoder (e.g. SiliconFlow `BAAI/bge-reranker-v2-m3`)
- **Speech**: ASR (SenseVoice / OpenAI-compatible transcriptions) + TTS (CosyVoice / OpenAI-compatible speech)
- **Q&A feedback**: upvote/downvote/1–5 score on assistant answers; label relevant docs on user questions for document recall
- **Retrieval observability**: chunk list, index-build history, document recall (Hit@K), citation counts
- **Golden eval**: JSONL set + Hit@K / Recall@K / MRR (`cmd/eval`)
- **MCP**: full knowledge-base tool surface (`mark3labs/mcp-go`). Main server mounts Streamable HTTP at `/mcp` (JWT); use `cmd/mcp` for local stdio with Cursor / Claude Desktop
- **LLM answers**: OpenAI-compatible Chat (default SiliconFlow `deepseek-ai/DeepSeek-V4-Flash`, `eino-ext/components/model/openai`)
- **Memory**
  - Short-term: Redis List (per session, with TTL)
  - Long-term: PostgreSQL `messages` / `conversations` (Q&A text is dual-written to short- and long-term each turn)
  - Compression: rolling LLM summary of active turns **after** the last `summarized_at` when over message/token budget; dual-write to Redis `memory:summary:{session_id}` and `conversations.summary` (with `summarized_at`); load Redis first, fall back to PG and warm Redis; then trim to the token budget before prompt injection
  - User memory: cross-session summary is scoped by **tenant + user + knowledge base** (Redis `memory:user_cross:…` / `user_memories`); long-term profile is scoped by **tenant + user** and shared across knowledge bases (Redis `memory:user_profile:…` / `user_profiles`). After a session summary is saved, merge cross-session memory and periodically refine the profile; prompt order is profile → cross-session summary → session summary → recent turns (`anonymous` skipped)

## Architecture

```
Client
  │
  ▼
HTTP API (Gin) + JWT
  ├─ Public: register / login / health
  ├─ MCP: /mcp (Streamable HTTP, JWT; mcp.enabled)
  ├─ Admin (authenticated)
  │    ├─ Platform admin: create tenant / tenant list / quotas
  │    └─ Tenant admin: user list / toggle login
  ├─ Document import → disk / async link download + PostgreSQL row → Redis index queue → Index Pipeline
  │                                      ├─ (links) fetch direct URL or Youdao share body/attachment
  │                                      ├─ Parser (PDF/Office/text/image OCR)
  │                                      ├─ Recursive / structure split
  │                                      ├─ Embedding
  │                                      ├─ Vector Store (redis / milvus_lite)
  │                                      ├─ BM25 sidecar (hybrid + milvus)
  │                                      └─ delete local upload on success
  └─ Q&A retrieval → (optional) intent routing
               → (optional) rewrite / sub-question decompose / HyDE
               → short/long-term memory
               → Dense (+ title multi-vector) + BM25 (optional Hybrid/RRF)
               → (optional) per-KB paths → cross-path RRF → recency boost → MMR → Rerank
               → TopK → (optional) neighbor expand → Chat Generate → citation check → persist memory
  └─ Agent Q&A → ReAct (multi-step knowledge_retrieve, same retrieve()) → citation check → persist memory
  └─ Link sync → Cron / webhook / manual sync → conditional fetch → enqueue index on change
  └─ Speech → ASR for questions / TTS for answers (counts toward daily tenant quota)
```

Index queue keys: `kb:index:queue` (pending) / `kb:index:active` (in-flight) / `kb:index:dlq` (dead letter) / `kb:index:lock:<doc_id>` (execution lease). When several instances share one Redis, a document lease keeps the same document from being indexed concurrently; only in-flight jobs with an expired lease are moved back to the pending queue. After a crash, re-index waits at most `index_lock_ttl_seconds` (default 30). `rag.index_workers` sets concurrency; failures retry up to `index_max_retries`.

## Quick start

### 1. Start dependencies

```bash
# Default: PostgreSQL + Redis Stack
docker compose up -d

# For milvus_lite vector index, also start local Milvus Standalone
docker compose --profile milvus up -d
```

PostgreSQL is mapped to `15433`, Redis to `16379`. Local `configs/config.yaml` defaults to `vector_index.provider: milvus_lite`; the Docker app image defaults to `redis`.

### 2. Environment variables

```bash
cp .env.example .env
# Edit .env and set CHAT_API_KEY and EMBEDDING_API_KEY
```

> Containers also honor `REDIS_PASSWORD` (empty value can override local yaml), `JWT_SECRET`, `VECTOR_INDEX_PROVIDER`, `MILVUS_ADDRESS`, and more.

> Chat and embeddings both use OpenAI-compatible APIs (OpenAI / DeepSeek / SiliconFlow / Tongyi, etc.).
> Dimensions must match the vector store: Redis uses `redis.vector_dim`, Milvus uses `milvus.dimension` (`BAAI/bge-m3` is 1024). Do not send `embedding.dimensions` for bge-m3 (SiliconFlow returns 20015).

### 3. Choose a vector backend

`configs/config.yaml`:

```yaml
vector_index:
  provider: "milvus_lite"   # or redis

milvus:
  address: "localhost:19530"
  collection: "kb_docs"
  metric_type: "COSINE"
  dimension: 1024
  connect_timeout_seconds: 10
  init_timeout_seconds: 60   # Indexer/Retriever (incl. LoadCollection); on timeout check MinIO objects
```

Env overrides: `VECTOR_INDEX_PROVIDER=milvus_lite`, `MILVUS_ADDRESS=localhost:19530`, `MILVUS_INIT_TIMEOUT_SECONDS=60`.

> Official Milvus Lite (local `.db` file) is mainly a Python story. This Go service talks to local Milvus Standalone over gRPC; the config name `milvus_lite` is for lightweight local deploy. Compose MinIO uses the Chainguard image (`cgr.dev/chainguard/minio`) to avoid Docker Hub removals.

### 3.1 Hybrid + rerank (optional, on by default)

```yaml
rag:
  hybrid_enabled: true   # dense vectors + BM25, fused with RRF
  candidate_k: 20        # candidates per path; 0 = top_k*4
  rrf_k: 60

rerank:
  enabled: true
  model: "BAAI/bge-reranker-v2-m3"
  base_url: "https://api.siliconflow.cn/v1"
  # empty api_key reuses embedding.api_key
  top_n: 5
```

Env: `RERANK_API_KEY`, `RERANK_BASE_URL`, `RERANK_MODEL`.

> After turning Hybrid on for milvus, **reindex** existing documents so the BM25 sidecar is populated.
> Redis vector mode reuses `content`/`title` TEXT fields on the index; no extra sync.

### 3.2 Query rewrite / multi-query recall (optional, on by default)

```yaml
rag:
  query_expand_enabled: true
  query_expand_n: 2                 # extra rewrites (excluding the original)
  query_expand_timeout_seconds: 20
```

Disable with `query_expand_enabled: false`. On rewrite failure the service falls back to a single original-query retrieve. With intent routing on, intents such as `simple` / `keyword` may skip rewrite to control latency.

### 3.2.1 Advanced retrieval morphology (P0 / P1, toggleable)

```yaml
rag:
  # HyDE: embed a hypothetical answer as an extra recall path (extra LLM; off by default)
  hyde_enabled: false
  hyde_timeout_seconds: 20
  # MMR: diversity selection on fused candidates (higher lambda → more relevance)
  mmr_enabled: true
  mmr_lambda: 0.5
  # Neighbor expand: stitch adjacent chunks of the same doc into the prompt (no reindex)
  neighbor_expand_enabled: true
  neighbor_window: 1
  # Sub-question decompose: split compare / multi-hop questions into per-path retrieves
  query_decompose_enabled: true
  query_decompose_n: 3
  query_decompose_timeout_seconds: 20
  # Intent routing: toggle expand/decompose/hyde/hybrid by simple|multi_hop|keyword|broad
  query_routing_enabled: true
  query_routing_timeout_seconds: 10
  # Multi-vector: index title/summary vectors and RRF at retrieve (needs reindex)
  multi_vector_enabled: true
  # Recency boost: decay by updated_at / indexed_at (needs reindex for timestamps)
  recency_boost_enabled: true
  recency_weight: 0.3
  recency_half_life_days: 30
```

Chat requests may also send:

- `formats`: document format facet (e.g. `pdf` / `md` / `docx`); multiple values are OR
- `knowledge_base_ids`: cross-KB fusion; merged with `knowledge_base_id`, then per-KB retrieve + RRF

> After enabling `multi_vector_enabled` / `recency_boost_enabled`, **reindex** existing documents so title vectors and timestamp meta are complete (old indexes still retrieve; those features degrade gracefully).

### 3.3 Structure split + citation post-check

```yaml
rag:
  structure_split_enabled: true   # split by page/sheet/heading
  citation_validate_enabled: true # strip out-of-range [n]
  citation_filter_sources: false  # if true, done keeps only cited sources
```

Reindex existing documents after changing structure split. In streaming, `delta` is raw generation; `done.answer` and persisted memory use the validated text.

### 3.4 Golden eval (retrieval regression)

Import `examples/kb_securities_*.md`, wait until indexed, edit `examples/eval/golden.jsonl` with real `knowledge_base_id` / `tenant_id`, then:

```bash
make eval
# or
go run ./cmd/eval -config configs/config.yaml \
  -golden examples/eval/golden.jsonl -k 5 -out /tmp/eval-report.json
```

Reports Hit@K / Recall@K / MRR. Label relevance with any of `relevant_contains` (content substring), `relevant_doc_ids`, or `relevant_titles`.

### 3.5 Agent multi-step retrieval (optional)

```yaml
agent:
  enabled: true   # false: do not register /chat/agent
  max_steps: 4    # roughly max retrieve rounds (internal MaxRunSteps = max_steps*3)
  tool_top_k: 5
```

Unlike linear RAG (`/chat/query`, one retrieve), Agent uses Eino ReAct and may call `knowledge_retrieve` several times (same retrieve path: Hybrid / routing / expand·decompose / multi-vector / MMR / rerank / neighbor). SSE also emits `step` / `tool_start` / `tool_result`. Higher latency and cost; better for multi-hop questions.

### 3.6 Scanned docs / image OCR

The parser first extracts embedded PDF text. **Image pages, scans, garbled CJK PDFs**, and **PNG/JPG images** call an external Vision OCR. Text-less PPTX slides / DOCX files OCR images under `media`. Scanned PDFs are submitted as the **whole file** in one request (no local page rasterization).

```yaml
rag:
  ocr:
    enabled: true
    api_key: ""   # empty → reuse embedding.api_key
    base_url: "https://api.siliconflow.cn/v1"
    model: "deepseek-ai/DeepSeek-OCR"
    prompt: "Free OCR."
    timeout_seconds: 120
    max_tokens: 4096
  index_job_timeout_minutes: 60
```

`OCR_API_KEY` / `OCR_BASE_URL` / `OCR_MODEL` / `OCR_TIMEOUT_SECONDS` override the yaml. Disable with `rag.ocr.enabled: false`.

### 3.7 Link incremental sync

For link documents with `sync_enabled=true` (direct URL / Youdao share), conditional fetch prefers ETag / Last-Modified, otherwise content MD5; only changes are written and enqueued for indexing.

```yaml
sync:
  enabled: true
  interval_minutes: 30
  batch_size: 20
  webhook_secret: ""          # or SYNC_WEBHOOK_SECRET; webhook returns 503 if unset
  inflight_ttl_seconds: 60
```

Triggers:

1. **Cron**: in-process timer (`interval_minutes`)
2. **Webhook**: `POST /api/v1/webhooks/link-sync` with header `X-Sync-Signature: sha256=<HMAC-SHA256(body)>`
3. **Manual**: authenticated `POST /api/v1/documents/sync` (optional document IDs)

### 3.7 Voice input / answer speech (optional, on by default)

```yaml
asr:
  enabled: true
  model: "FunAudioLLM/SenseVoiceSmall"
  base_url: "https://api.siliconflow.cn/v1"
  language: "zh"
  max_audio_mb: 8
  # empty api_key reuses embedding.api_key

tts:
  enabled: true
  model: "FunAudioLLM/CosyVoice2-0.5B"
  voice: "anna"          # bella, alex, etc.
  max_chars: 4000
  # empty api_key reuses asr / embedding
```

Env: `ASR_API_KEY`, `ASR_BASE_URL`, `ASR_MODEL`, `TTS_API_KEY`, `TTS_BASE_URL`, `TTS_MODEL`, `TTS_VOICE`. Disable with `asr.enabled: false` / `tts.enabled: false`.

### 4. Start the service

Local (Go 1.26+):

```bash
go run ./cmd/server -config configs/config.yaml
# or
make run
```

On first boot the `default` tenant `admin` password is printed in logs (once, when created). Override the default JWT secret with `JWT_SECRET` in production.

Docker (build backend + frontend and start with deps; default vector store is Redis):

```bash
make docker-up
# equivalent: docker compose --profile app up -d --build
# images only: make docker-build
```

- API: http://localhost:8090 (instance `app-1`), http://localhost:8091 (instance `app-2`)
- Web: http://localhost:5173 (nginx static files; `/api` and `/health` are split across the two app instances)
- Document OSS (`docs-minio`): API `localhost:19000`, console `localhost:19001` (separate from Milvus MinIO)

Milvus mode:

```bash
VECTOR_INDEX_PROVIDER=milvus_lite docker compose --profile app --profile milvus up -d --build
```

The backend image uses `configs/config.docker.yaml` (hostnames `postgres`/`redis`, JSON logs). Docker defaults to `rag.storage.provider=oss` writing to the `docs-minio` bucket `eino-rag-docs`; set `STORAGE_PROVIDER=local` to use the local volume. Local `configs/config.yaml` still defaults to `local` (`upload_dir=./storage/uploads`). Listens on `:8090` with CORS enabled.

### 5. Auth (tenant + JWT)

Startup ensures tenant `default` and admin `admin`. Business APIs require `Authorization: Bearer <token>`.

```bash
# Log in with the default/admin password from logs
curl -X POST http://localhost:8090/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"tenant_id":"default","username":"admin","password":"<initial password from logs>"}'
# data.token → later requests: Authorization: Bearer <token>

# Current user
curl http://localhost:8090/api/v1/auth/me \
  -H "Authorization: Bearer <token>"
```

**Platform admin** (`admin` of tenant `default`) can create tenants. A new tenant gets an `admin` user; the password is logged only, the response includes `admin_username`.

```bash
curl -X POST http://localhost:8090/api/v1/tenants \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"code":"acme","name":"Acme Inc."}'
```

Other tenants can self-register (`default` cannot):

```bash
curl -X POST http://localhost:8090/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"tenant_id":"acme","username":"alice","password":"secret1"}'
```

### 6. Start the web UI (optional)

Split deploy: API `:8090`, Vite dev server `:5173`.

```bash
cd web
npm install
npm run dev
# or from repo root: make web-install && make web
```

Open http://localhost:5173 . In development Vite proxies `{VITE_BASE}/api` and `{VITE_BASE}/health` to the backend. Production builds use `VITE_API_BASE` from `web/.env.production` and talk to the API directly (needs CORS). For a reverse-proxy subpath, set `VITE_BASE=/rag` (then open http://localhost:5173/rag/ ).

The Docker frontend image (`web/Dockerfile`) builds with `VITE_API_BASE=` (same origin); nginx reverse-proxies the API, so you do not need to change `.env.production`. Pass `VITE_BASE` (default `/`) as a build arg for a subpath.

UI: login/register (`?tenant_id=` prefills the tenant ID, otherwise `guest`), Chinese/English locale switch, knowledge-base CRUD, directory tree, document import (local upload with optional title and source URL; **Link documents** for direct URLs and Youdao Cloud Note public shares)/list/delete/reindex/chunks/recall, Q&A with session memory (standard RAG / Agent, clickable citation sources), voice in/out, answer feedback, user management; platform admin also gets tenant management and quotas. After a successful index, rows with no local file and no re-fetchable document/Youdao `source` cannot be reindexed. Platform admin login still requires tenant ID `default`.

See [web/README.en.md](web/README.en.md) for frontend-only docs.

## API

Unless noted, send `Authorization: Bearer <token>`. `user_id` / `tenant_id` are injected from JWT; do not forge them in the body.

### Auth and admin

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/auth/register` | Register (public; rejected for `default`) |
| POST | `/api/v1/auth/login` | Login (public) |
| GET | `/api/v1/auth/me` | Current user |
| GET | `/api/v1/users` | Users in this tenant |
| PUT | `/api/v1/users/login-enabled` | Tenant admin toggles login |
| POST | `/api/v1/tenants` | Platform admin creates a tenant |
| GET | `/api/v1/tenants` | Platform admin tenant list and usage |
| PUT | `/api/v1/tenants/limits` | Platform admin updates quotas |
| GET | `/health` | Health (public) |

```bash
# Tenant admin disables a user
curl -X PUT http://localhost:8090/api/v1/users/login-enabled \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"username":"alice","enabled":false}'

# Update tenant quotas
curl -X PUT http://localhost:8090/api/v1/tenants/limits \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"code":"acme","max_files":20,"max_file_size_mb":50,"max_sessions":20,"max_turns":30,"max_voice_inputs":20,"max_tts":20}'
```

### Knowledge bases

```bash
# Create
curl -X POST http://localhost:8090/api/v1/knowledge-bases \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"Securities compliance","description":"Policies and procedures"}'

# List / get / update / delete
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/knowledge-bases?page=1&page_size=10"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/knowledge-bases/1"
curl -X PUT http://localhost:8090/api/v1/knowledge-bases/1 \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"Securities compliance","description":"Updated notes"}'
curl -X DELETE http://localhost:8090/api/v1/knowledge-bases/1 \
  -H "Authorization: Bearer <token>"
```

### Directory tree

```bash
# Create under a KB (omit parent_id for a root directory)
curl -X POST http://localhost:8090/api/v1/knowledge-bases/1/directories \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"Compliance","description":"Red lines and suitability","sort_order":1}'

curl -X POST http://localhost:8090/api/v1/knowledge-bases/1/directories \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"Margin trading","parent_id":1,"sort_order":2}'

# Tree
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/knowledge-bases/1/directories"

# Update / delete
curl -X PUT http://localhost:8090/api/v1/directories/1 \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"Compliance","sort_order":1}'
curl -X DELETE http://localhost:8090/api/v1/directories/2 \
  -H "Authorization: Bearer <token>"
```

### Import documents

Multiple files per request (`file` or `files`, repeatable). Content MD5 is computed; **within the same knowledge base** an existing MD5 returns success with `duplicated=true` and does not write to disk or enqueue indexing.

Formats: PDF, DOCX, XLSX/XLSM, PPTX, HTML, Markdown, TXT, CSV, JSON, common images. Legacy `.doc` is not supported.

Per-request file count and size are capped by both `rag.max_upload_*` and the tenant quota. Current limits: `GET /api/v1/system/upload-limits`.

```bash
# Single file
curl -X POST http://localhost:8090/api/v1/documents/import \
  -H "Authorization: Bearer <token>" \
  -F "file=@./examples/kb_securities_01_compliance.md" \
  -F "title=Compliance red lines" \
  -F "source=https://intranet.example.com/docs/compliance.md" \
  -F "knowledge_base_id=1" \
  -F "directory_id=1"

# Multiple files (title / source match file order)
curl -X POST http://localhost:8090/api/v1/documents/import \
  -H "Authorization: Bearer <token>" \
  -F "file=@./examples/kb_securities_01_compliance.md" \
  -F "file=@./examples/kb_securities_02_suitability.md" \
  -F "title=Compliance red lines" \
  -F "title=Suitability" \
  -F "source=https://intranet.example.com/docs/compliance.md" \
  -F "source=https://intranet.example.com/docs/suitability.md" \
  -F "knowledge_base_id=1" \
  -F "directory_id=1"
```

If `knowledge_base_id` is omitted, files go to the user's default knowledge base. New files: `pending` → `indexing` → `ready` / `failed`. Optional `title` and `source` may be repeated to match `file`/`files` **in order**; empty title falls back to the filename. A single `source` applies to every file; a single `title` with multiple files applies only to the first file. `source` is usually an original URL and appears as a clickable link in chat citations.

After a successful index the local upload is deleted and `file_path` is cleared; list/detail responses set `source_available=false`. Failed jobs keep the source file so you can retry.

### Import documents from links

`POST /api/v1/documents/import-links`: submit title + URL; the server creates the row immediately and the index queue downloads before building. Per-request count and size limits match local upload (`rag.max_upload_*` ∩ tenant quota).

Two link kinds are supported:

1. **Direct document URLs**: path ends with a supported extension; query parameters are allowed (e.g. `https://example.com/a.pdf?token=1`)
2. **Youdao Cloud Note public shares**: e.g. `https://share.note.youdao.com/s/xxxx` or noteshare pages with `id`. Rich text / Markdown / table notes become Markdown; PDF, Office, and image attachments are downloaded as-is

```bash
curl -X POST http://localhost:8090/api/v1/documents/import-links \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{
    "knowledge_base_id": 1,
    "directory_id": 1,
    "items": [
      {"title": "Compliance", "url": "https://intranet.example.com/docs/compliance.md"},
      {"title": "Youdao share", "url": "https://share.note.youdao.com/s/xxxx"}
    ]
  }'
```

The submitted URL is stored as `source`. After a successful index the local copy is removed as usual; reindex re-fetches from `source` when the local file is gone. Link imports enable `sync_enabled` by default and can join incremental sync (see §3.7).

### Query documents

```bash
curl -H "Authorization: Bearer <token>" \
  "http://localhost:8090/api/v1/documents?knowledge_base_id=1&directory_id=1"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1/chunks"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1/index-builds"
curl -H "Authorization: Bearer <token>" "http://localhost:8090/api/v1/documents/1/recall?k=5"
```

### Delete documents

Delete **cascades**: all vector chunks → remaining local upload (if any) → PostgreSQL row. Documents in `indexing` cannot be deleted. Reindex also drops old vectors first to avoid stale hits. Successfully indexed documents usually no longer have a local source file.

```bash
# One
curl -X DELETE http://localhost:8090/api/v1/documents/1 \
  -H "Authorization: Bearer <token>"

# Batch
curl -X POST http://localhost:8090/api/v1/documents/delete \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"ids":[1,2,3]}'
```

### Reindex

Re-enqueue async index builds (retry failures, or rebuild after config changes). IDs in the body; missing, currently `indexing`, source already cleaned with no re-fetchable document/Youdao `source`, or duplicate IDs in the request are skipped. Link-imported documents can be downloaded again from `source` when the local file is gone.

```bash
curl -X POST http://localhost:8090/api/v1/documents/reindex \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"ids":[1,2,3]}'
```

### Knowledge Q&A (SSE, with memory, optional directory filter)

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
    "query": "What compliance red lines apply to practitioners?"
  }'
```

`directory_id` includes that directory and its descendants. `formats` filters by document format facet (OR); `knowledge_base_ids` merges with `knowledge_base_id` for cross-KB fusion. The same `session_id` carries short/long-term context. SSE events: `meta` → `delta` → `done` (with sources) / `error`.

Quota: `GET /api/v1/chat/quota` (remaining new sessions, voice inputs, and TTS for today).

### Agent multi-step Q&A

Requires `agent.enabled: true`. Body matches `/chat/query`:

```bash
curl -N -X POST http://localhost:8090/api/v1/chat/agent \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{
    "session_id": "s-agent-001",
    "knowledge_base_id": 1,
    "query": "Compare what compliance red lines vs suitability assessment each focus on."
  }'
```

SSE events: `meta` → `step` / `tool_start` / `tool_result` (multiple rounds) → `delta` → `done` (with sources).

### Speech

```bash
# Transcribe (webm / mp3 / wav / m4a / ogg, etc.)
curl -X POST http://localhost:8090/api/v1/chat/transcribe \
  -H "Authorization: Bearer <token>" \
  -F "file=@./recording.webm"

# Synthesize (binary audio)
curl -X POST http://localhost:8090/api/v1/chat/speech \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"text":"Practitioners must not leak insider information."}' \
  --output answer.mp3
```

### History, sessions, feedback

```bash
# Sessions (knowledge_base_id required)
curl -H "Authorization: Bearer <token>" \
  "http://localhost:8090/api/v1/chat/sessions?knowledge_base_id=1"

# Long-term memory
curl -H "Authorization: Bearer <token>" \
  "http://localhost:8090/api/v1/chat/history?session_id=s-demo-001"

# Upvote / score an assistant message (empty vote or score=0 clears that field)
curl -X PUT http://localhost:8090/api/v1/chat/feedback \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"session_id":"s-demo-001","message_id":12,"vote":"up","score":5}'

# Label relevant docs for a user question (empty doc_ids clears)
curl -X PUT http://localhost:8090/api/v1/chat/relevance \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"session_id":"s-demo-001","message_id":11,"knowledge_base_id":1,"doc_ids":["1"]}'
```

## Configuration

See `configs/config.yaml`:

| Block | Purpose |
|-------|---------|
| `server` | Listen address (default `:8090`), Gin mode |
| `log` | zap: level / encoding (`console` \| `json`); `rotate_daily` / `max_age_days` for daily rotation and retention |
| `jwt` | HS256 secret, TTL, issuer (use `JWT_SECRET` in production) |
| `postgres` | Import records, long-term messages, session summaries, and user memory (`conversations.summary` / `user_memories` / `user_profiles`; `connect_timeout_seconds`) |
| `redis` | Short-term memory, session/user summary cache, index queue; also the vector store when `provider=redis` |
| `vector_index` | Vector backend: `redis` / `milvus_lite` |
| `milvus` | Connection and collection when `provider=milvus_lite` (incl. `connect_timeout_seconds` / `init_timeout_seconds`) |
| `chat` | OpenAI-compatible chat LLM (default SiliconFlow `deepseek-ai/DeepSeek-V4-Flash`, `timeout_seconds`) |
| `embedding` | OpenAI-compatible embeddings (timeout, batching, retries, concurrency) |
| `rag` | Split / TopK / Hybrid / rewrite·decompose·routing / HyDE·MMR·neighbor / multi-vector·recency / structure split / citation check / index queue / OCR / upload caps |
| `rerank` | Cross-encoder rerank |
| `asr` | Speech-to-text (SiliconFlow SenseVoice / OpenAI-compatible transcriptions) |
| `tts` | Answer speech (SiliconFlow CosyVoice / OpenAI-compatible speech) |
| `memory` | Short-term TTL/window, long-term window, session summary on/off and trigger, `keep_recent_messages`, token budget; user-memory toggles, TTL, inject budget, `profile_update_every_n_merges` |
| `agent` | ReAct Agent (`enabled` / `max_steps` / `tool_top_k`) |
| `sync` | Link incremental sync (Cron interval / batch / webhook secret / in-flight TTL) |
| `mcp` | MCP HTTP toggle (`enabled`, default true; stdio via `cmd/mcp`) |

### MCP (Cursor / Claude Desktop)

Tools cover knowledge-base / directory / document CRUD, import & sync, `ask` / `agent_ask`, sessions and feedback (no speech, tenant admin, or webhook). Identity comes only from JWT; tools cannot forge `user_id`.

**HTTP (with `cmd/server`)**: when `mcp.enabled: true` (default), mount is `http://localhost:8090/mcp` with `Authorization: Bearer <JWT>`.

**stdio (`cmd/mcp`)**: boots the same Postgres / Redis / index-queue stack as the main server. Do **not** run it alongside `cmd/server` on the same queue, so two worker pools do not compete; a lease still prevents the same document from being indexed in parallel if both run. Prefer HTTP in production and stdio for a single local process.

```bash
export RAG_MCP_TOKEN='<JWT from login>'
# or
export RAG_MCP_TENANT=guest RAG_MCP_USERNAME=alice RAG_MCP_PASSWORD='***'

go run ./cmd/mcp -config configs/config.yaml
```

Cursor `mcp.json` example:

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

## Layout

```
cmd/server/          # HTTP server (includes /mcp)
cmd/mcp/             # MCP stdio entry
cmd/eval/            # Golden retrieval eval
configs/             # Local / Docker config
internal/
  asr/               # Speech-to-text client
  tts/               # Speech synthesis client
  auth/              # JWT issue and middleware
  config/            # Config load and env overrides
  handler/           # HTTP handlers
  logger/            # zap + Gin middleware
  mcp/               # MCP tools + Streamable HTTP / stdio
  memory/            # Short-term (Redis) + long-term (PG) + session/user rolling summary and profile
  model/             # PostgreSQL models
  ocr/               # External Vision OCR client (DeepSeek-OCR)
  rag/               # Eino RAG pipeline, parsers, index queue
  repository/        # Data access
  server/            # Routes (incl. CORS)
  service/           # Business logic
  storage/           # Document blob store (local / S3-compatible OSS)
web/                 # Vue 3 + Element Plus UI
mobile/              # Flutter mobile app (iOS / Android)
storage/uploads/     # Local-mode upload directory
examples/            # Sample KB docs and golden.jsonl
docker-compose.yml   # Postgres / Redis / docs-minio / Milvus / app / web
```

## Stack

- Go + Gin (`gin-contrib/cors`) + zap
- CloudWeGo Eino / Eino-Ext (OpenAI Chat, OpenAI embedding, Redis/Milvus indexer/retriever, recursive splitter)
- PostgreSQL + GORM
- Redis Stack (short-term memory, rolling-summary cache, index queue; optional vector search + BM25)
- Milvus Standalone (optional, `milvus_lite` config)
- SiliconFlow-compatible Vision OCR (DeepSeek-OCR)
- Vue 3 + Vite + Element Plus + Vue Router + Vue I18n + Axios
- Flutter (mobile: iOS / Android)
