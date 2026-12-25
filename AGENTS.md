# AGENTS.md — echobackend

## Commands

```bash
# First-time setup: start services → apply schema → run
docker compose up -d --wait  # or: make up. Postgres 18 + Redis + RustFS; creates `custom` schema via scripts/init-db.sql
goose up                     # apply migrations (needs GOOSE_* vars from .env)
go run cmd/main.go           # run server (or: air for hot reload; make dev / make run)

go test ./...                # all tests — no DB required (service + pkg layers only, hand-written mocks)
go test ./internal/service/...  # single package
go test -race ./...          # race checker
go vet ./...                 # static analysis
golangci-lint run            # lint (see .golangci.yml)
golangci-lint fmt ./...      # canonical formatter (= make fmt; gofmt + goimports)
make check                   # vet + test + lint — same gate as CI
```

Make only works under Git Bash/WSL/Chocolatey on Windows — otherwise run the underlying commands directly (`make help` lists all targets).

```bash
goose down                    # roll back one
goose status                  # check current
goose create <name> sql       # new migration (always `sql`, never `go`)
# External Postgres only (compose already handles this): create schema once before first `goose up`
psql "$DATABASE_URL" -c 'CREATE SCHEMA IF NOT EXISTS custom;'
```

Local `.env` after first `docker compose up`: set `REDIS_URL=redis://localhost:6379` and `S3_USE_SSL=false` (local RustFS speaks plain HTTP).

## Architecture

- **Framework**: Echo **v5** (not v4) — handlers receive `*echo.Context` (pointer).
- **Entry**: `cmd/main.go` — `config.Load()` → `di.NewContainer` → `container.Routes.Setup(e)` → server with graceful shutdown (10s) + resource cleanup (5s).
- **DI**: manual wiring in `internal/di/container.go`. No DI framework. New handler/service/repo must be wired there and passed to `routes.NewRoutes`.
- **Layering**: `handler` → `service` → `repository` (inside each module, and in the legacy core packages). `internal/model/` = GORM entities, `internal/dto/` = request/response structs, `internal/apperror/` = shared error sentinels.
- **Modules** (modular monolith, migrating domain by domain): `internal/modules/<name>/` is one self-contained package holding that domain's model, DTOs, errors, repo, service, handlers and routes, exposed via `New(Deps)` + `RegisterRoutes(api, requireAuth)` and wired in `di/container.go`. Done: `portfolio` (holdings, corporate actions, exchange rates), `aichat` (chat conversations, AI article generation), `guilds` (guilds, channels, messages, SSE), `blog` (posts, tags, comments, likes, views, bookmarks, reports/moderation, post/tag stats). What is left in the legacy `handler`/`service`/`repository`/`dto`/`model` packages is core: users, auth/sessions, follows, notifications, user stats. When a module needs a core service it declares a small interface (e.g. `blog.AdminChecker`, `blog.Notifier`) and `internal/di/adapters.go` implements it. Name module packages so exported names don't stutter (`guilds.GuildService`, not `guild.GuildService`). Modules may import core only (`config`, `internal/core/*`, `middleware`, `platform`, `pkg`, `apperror` for shared sentinels) — never another module or the legacy `handler`/`service`/`repository`/`dto`/`model` packages; only `di` and `routes` may import a module. Enforced by `depguard` in `.golangci.yml`. Embed users as `userref.Ref` (GORM projection of `users`, keeps the soft-delete scope) and return them as `userref.Brief` (= `dto.UserBrief`) — never `model.User`, whose relations span every domain. Get the caller's ID with `middleware.UserIDFromContext` and paginate with `response.ParsePaginationParams` (the `handler.*` versions just delegate).
- **Guild publishing**: `posts.guild_id` is nullable (`NULL` = personal post); `created_by` stays the author. Who may publish or remove is decided only in `guilds/guild_access.go` (`accessFor`); `blog` consumes it through `blog.GuildAccess` and the shared types in `internal/core/guildref`, and never reads roles. Load posts with the `preloadPost` scope (`preloadBookmarkedPost` for bookmarks) so the author and guild label are never dropped; `guildref.ToBrief` hides private guilds.
- **`internal/platform/`** = app-owned infra adapters (`cache`, `database`, `email`, `market`, `openrouter`, `storage`). **`pkg/`** = reusable helpers (`response`, `validator`, `applog`, `password`).
- **Routes**: all under `/api/*`. Single `Routes` struct (`internal/routes/routes.go`); per-module `setupXxxRoutes` live in `*_routes.go` files.
- **Refresh tokens rotate** (RFC 9700 §4.14): `POST /api/auth/refresh` returns a **new** refresh token and retires the old one. Rows in `sessions` form a family (`family_id`) per login; rotated rows are kept, not deleted, so a replayed token is detectable — outside `REFRESH_TOKEN_GRACE_PERIOD` it revokes the whole family. `REFRESH_TOKEN_EXPIRY` is a sliding inactivity window, `REFRESH_TOKEN_ABSOLUTE_EXPIRY` a hard ceiling inherited unchanged by every rotation. Never return the same refresh token twice, and never store one unhashed.
- **Web sessions** (`/api/auth/web/*`, `internal/handler/web_auth_handler.go`, same contract as axumbackend): the refresh token is only ever in an `HttpOnly; SameSite=Strict` cookie (`__Host-refresh_token`; plain `refresh_token` when `FRONTEND_URL` is `http://`). Never return it in a body there, never read the cookie in the JSON (native) auth routes, and never make GitHub codes redeemable through JSON (there is no `POST /api/auth/oauth/exchange`). Each route takes `middleware.RequireOrigin` (exact `FRONTEND_URL` origin, else 403) **before** its rate limiter; CORS credentials are enabled only for that origin on these routes. Session lookups return `ErrInvalidToken` only for an unknown token: database errors must stay distinct so they never clear the cookie.
- **Auth**: `r.authMiddleware.Auth()` for login-required; admin routes must chain `Auth()` **first**, then `AuthAdmin()` (`AuthAdmin` reads `c.Get("user")` set by `Auth()` and returns 401 without it). `OptionalAuth()` exists for public-but-personalized endpoints. Claims shortcut `is_super_admin` is a fast path only — DB (`GetAdminByID`) is authoritative.
- **Guild chat** (Discord-style): channels + messages under `/api/guilds/:slug/channels`, realtime via one SSE stream per guild (`GET /api/guilds/:slug/events`). Events go through `internal/platform/realtime.Hub` — Redis pub/sub fan-out when Redis is up, in-process otherwise. SSE handlers must lift the read deadline and set a per-write deadline with `http.ResponseController` (the server's 60s timeouts would cut the stream), and `main.go` closes the hub via `RegisterOnShutdown` so open streams don't stall graceful shutdown. Message history paginates by `?before=<uuidv7 id>` cursor, not offset.
- **Comment moderation** (`internal/modules/blog/comment_moderation_*.go`, same contract as axumbackend): a comment is `visible`, `hidden` or `spam`; public listings return `visible` only. The **post's owner** or a super admin moderates (`PATCH …/comments/:comment_id/status`, `GET`/`PATCH …/reports`); the comment's author may only edit/delete. Hiding, marking spam or deleting settles pending `comment_reports` as `reviewed` in the same transaction. Never disclose the reporter to the post owner.
- **Health**: `GET /health` pings DB (200/503). `GET /` returns Hello World via `response.Success`.
- **Docs**: endpoint reference is a hand-written OpenAPI 3.1 spec rooted at `docs/api/openapi.yaml`, split per-module into `docs/api/paths/<module>.yaml` and `docs/api/schemas/<module>.yaml` (see `docs/api/README.md` for the layout) — no codegen, update the relevant module file(s) in the same commit as route/DTO changes; `npx @redocly/cli lint docs/api/openapi.yaml` must stay at 0 errors. Migration notes in `migrations/README.md`.

## Config & Env

- `config.Load()` reads `.env` (stdlib loader, best-effort) then env vars; system env always wins. Many keys accept fallback aliases (first-set wins) — see `config/config.go`.
- **Required**: `DATABASE_URL`, `JWT_SECRET` (≥ 32 chars). App panics otherwise.
- `GOOSE_TABLE=custom.goose_migrations` — non-default table; `custom` schema must exist before first `goose up`.
- Cache primary key is **`REDIS_URL`** (`VALKEY_URL` alias) — empty disables caching. Fail-open: `NewRedisCache` returns nil and app runs without it (all `RedisCache` methods are nil-receiver safe, but guard with `if cache != nil` before building keys).
- Integrations degrade to disabled/echo when keys are empty (not errors): GitHub OAuth (`GITHUB_CLIENT_*` → `ErrOAuthNotConfigured`), OpenRouter (`OPENROUTER_API_KEY` — streams echo user message), SMTP (`SMTP_HOST` — reset links stay in activity metadata), RapidAPI market data (`RAPIDAPI_KEY`; `RAPIDAPI_QUOTE_KEY` / `RAPIDAPI_IDX_KEY` override it per provider).

## Handler conventions

- All responses via `pkg/response` (`success` envelope, `omitempty` on data/meta/error/errors):
  `Success` (200), `Created` (201), `BadRequest` (400), `Unauthorized`/`Forbidden` (fixed `"Unauthorized access"`/`"Access forbidden"` strings), `NotFound` (404), `Conflict` (409 — takes a **string** reason, not `error`), `ValidationError`/`FromValidateError` (422), `TooManyRequests` (429), `InternalServerError` (500 — logs `err` server-side only, never sends it to client).
- Validate with `c.Validate(dto)` (custom validator set in `main.go`, includes `free_model` tag) → on error `return response.FromValidateError(c, err)`.
- Pagination: `limit, offset := response.ParsePaginationParams(c, defaultLimit)` (or `handler.ParsePaginationParams` in legacy handlers) (hard cap 100 everywhere) → `meta := response.CalculatePaginationMeta(total, offset, limit)` → `response.SuccessWithMeta(c, msg, data, meta)`.
- Global body limit 10 MB (larger → 413); server read/write timeouts 60s (see `cmd/main.go` before changing).

## Database gotchas

- Goose + raw SQL in `migrations/`. New PK defaults are **`uuidv7()`** (Postgres 18+); migration 009 switched from v4, 010 dropped `uuid-ossp`.
- Triggers maintain `view/like/bookmark/followers/following_count` and `guilds.member_count` — don't update counts by hand.
- Soft deletes via `deleted_at` apply to `users`, `post_views`, `post_comments`, `user_follows`, `files`, `chat_conversations` only. **`posts` and `post_likes` are hard-deleted since 014** (destructive migration that also purges old soft-deleted rows). **`guilds`, `guild_members`, `guild_channels` and `guild_channel_messages` are hard-deleted too** — deleting a guild cascades to its memberships, channels and messages and cannot be undone.
- `.Table(...)` opts out of GORM's soft-delete scope — add `deleted_at IS NULL` by hand in raw/`Table` queries (see `post_repository.go`, `report_repository.go`).

## Testing

- `go test ./...` needs no Postgres/Redis. No testcontainers, no repo/DB integration tests, no mockgen — hand-written mocks in `internal/service/mocks_test.go`.
- White-box `*_test.go` in same package. Tests live mostly in `internal/service/`, `internal/handler/`, `internal/middleware/`, `config/`, `pkg/`.

## CI & deploy

- `.github/workflows/main.yml` on PRs + pushes to `main`: `go vet ./...` → `go test ./...` → `golangci-lint` (**pinned v2.12.2**) + `golang/govulncheck-action@v1` (known-vulnerability scan; blocks the Docker job on findings). Run `make check` locally before pushing.
- Push to `main` only (after test): Docker build → `cecep31/echobackend:latest`, `:sha-<12-char>`, `:sha-<full>`. Multi-stage Go 1.26 image, non-root. Pull a pinned `sha-*` tag for reproducible deploys.
