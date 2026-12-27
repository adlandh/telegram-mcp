# Agent guidance

- Apply `cc-skills-golang:golang-how-to` for Go coding, review, debugging and setup.
- Write OpenSpec specs and planning artifacts in English (`openspec/config.yaml`).

## Commands

Run from the repository root with Go 1.26+ and golangci-lint v2:

- `task build` — builds `bin/telegram-mcp` from the root package `.`.
- `task test` — runs `go test -race ./...`; tests need no Telegram credentials or network.
- `task lint` — downloads the shared `.golangci.yml` from `adlandh/golangci-lint-config` (untracked, gitignored), then runs `golangci-lint run ./...`.
- `task fmt` — runs `gofmt -w *.go internal`.
- Single package: `go test -race -count=1 ./internal/app`.
- Single test: `go test -race -count=1 ./internal/adapter/telegram -run '^TestHistoryPaginationDoesNotLoseBacklog$'`.
- MCP schemas, handshake and tool calls: `go test -race ./internal/adapter/mcp -run '^TestMCPContract$'`.
- Run `task test`, `task lint` and `task build` after meaningful changes. CI runs the same checks plus `govulncheck` on pull requests and pushes to `main`.

## Hexagonal architecture

- Call flow: MCP adapter → `Executor` → `app.Service` → `port.Telegram` → Telegram adapter → MTProto.
- Core: `internal/domain` holds domain models; `internal/app` owns use cases, validation, limits and result formatting.
- Outbound port: `internal/port.Telegram` defines the operations the application needs; `internal/adapter/telegram` implements them with gotd/td and local file downloads.
- Inbound adapter: `internal/adapter/mcp` owns MCP schemas, stdio transport and the consumer-defined `Executor` interface implemented by `app.Service`.
- Keep `internal/domain`, `internal/port` and `internal/app` free of SDK and transport dependencies; the core must not read environment variables.
- Root `main.go` is the composition root: load settings from `internal/config`, construct adapters and service, and manage authorization and lifecycle. Use Uber Fx for dependency wiring at this root; keep internal constructors independent of Fx.

## Boundaries and behavior

- This is a personal-account MTProto client using gotd/td and the `mark3labs/mcp-go` SDK, not a Bot API service.
- Telegram tools are read-only except two explicit, user-approved account writes: `mark_read` (read cursor) and `save_draft` (replaces a chat's cloud draft, never sends). Never add sends, edits, deletes, joins or read acknowledgements, and never add account writes as incidental behavior; a new write tool needs its own approved OpenSpec change.
- `download_media` and `get_thumbnail` write local files, `mark_read` changes Telegram read state and `save_draft` changes a draft; all four must retain their non-read-only MCP annotations, and `save_draft` stays `destructiveHint=true`.
- `view_thumbnail` returns the preview as inline MCP image content, writes no file and stays read-only.
- `maxTextChars` truncates texts only in `read_messages`, `search_messages`, `fetch_since`, `get_pinned` and `global_search`; `get_message` always returns the full text.
- Preserve tool/parameter names, including camelCase keys such as `groupUrl`, `sinceId`, `beforeId` and `maxTextChars`. Numeric chat IDs are strings; numeric parameters are integers.
- `archived=true` selects only archived dialogs, not main plus archived.
- `fetch_since` must return the earliest messages after `sinceId` with a safe `maxId` cursor; do not skip backlog when the limit is reached.
- `read_messages` and `search_messages` page backward through an exclusive `beforeId`; `nextBeforeId` is the smallest returned ID and is omitted on empty pages.
- Preserve download byte limits, no-forward restrictions, `0600` file permissions and incomplete-file cleanup.

## Runtime gotchas

- Configuration comes exclusively from environment variables; `.env` is not loaded automatically. See `.env.example` and README setup instructions.
- Authorize with `./bin/telegram-mcp setup` (login code, may be resend-able) or `./bin/telegram-mcp setup qr` (code-free QR login) in an interactive terminal; codes, QR tokens and 2FA passwords are prompts, not configuration variables.
- Normal startup requires API ID/hash and a saved gotd session; `TELEGRAM_PHONE` is setup-only. GramJS string sessions are incompatible.
- Use the same OS user/session path for setup and the MCP client, with one server process per session. Relative paths resolve from the process working directory.
- stdout belongs to MCP. Diagnostics and setup prompts go to stderr.
- Session writes must stay atomic (temp file, fsync, rename) so a failed write keeps the previous session.
- `telegram-mcp http` must cancel and drain in-flight tool calls on every exit before the Telegram client stops, so download cleanup completes.
- Offline tests do not validate real authorization or Telegram access; those require an explicit manual check after setup.
- Do not commit credentials, session files or downloaded Telegram content.
