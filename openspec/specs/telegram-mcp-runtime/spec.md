# telegram-mcp-runtime Specification

## Purpose

Provide MCP clients with a locally configured Telegram user-account service using stdio and reusable authentication, read-only except for the explicit `mark_read` and `save_draft` account writes.

## Requirements

### Requirement: Stable MCP tool catalog

The server SHALL expose exactly the following tools and parameter names. Successful results SHALL contain text content; `view_thumbnail` results SHALL also contain one image content item. Tool execution failures SHALL be distinguishable from successful results through MCP error semantics.

| Tool | Required parameters | Optional parameters |
| --- | --- | --- |
| read_messages | groupUrl | limit, beforeId, maxTextChars |
| search_messages | groupUrl, query | limit, beforeId, maxTextChars |
| fetch_since | groupUrl, sinceId | limit, maxTextChars |
| get_message | groupUrl, messageId | none |
| global_search | query | limit, maxTextChars |
| get_group_info | groupUrl | none |
| get_me | none | none |
| list_dialogs | none | limit, archived, unreadOnly |
| list_folders | none | none |
| list_folder_dialogs | folderId | limit, unreadOnly |
| get_pinned | groupUrl | limit, maxTextChars |
| get_media_info | groupUrl, messageId | none |
| download_media | groupUrl, messageId | maxMB |
| get_thumbnail | groupUrl, messageId | none |
| view_thumbnail | groupUrl, messageId | none |
| mark_read | groupUrl | messageId |
| save_draft | groupUrl, text | none |

#### Scenario: Discover tools

- **WHEN** an MCP client initializes and requests the tool list
- **THEN** it receives the 17 tools and their input schemas
- **AND** only `download_media`, `get_thumbnail`, `mark_read` and `save_draft` advertise `readOnlyHint=false`
- **AND** only `save_draft` advertises `destructiveHint=true`, because it replaces an existing draft; all other tools advertise `destructiveHint=false`
- **AND** `mark_read` and `save_draft` advertise `idempotentHint=true`

#### Scenario: Telegram request fails

- **WHEN** Telegram rejects a valid request
- **THEN** the corresponding tool returns an MCP tool error rather than a successful text result

#### Scenario: Thumbnail image result

- **WHEN** `view_thumbnail` succeeds
- **THEN** its result contains one image content item and one text content item

### Requirement: Validate tool arguments

The server SHALL reject unknown properties, missing required parameters, incorrect types, non-integer numeric inputs, non-positive limits, and blank required chat identifiers, search queries or draft texts. `messageId` SHALL be in `[1, 2147483647]` whenever supplied, including the optional `messageId` of `mark_read`, `sinceId` in `[0, 2147483646]`, and `maxMB` SHALL be non-negative and representable as signed 64-bit bytes after multiplication by 1048576. `list_folder_dialogs` SHALL require integer `folderId` in `[2, 2147483647]`; IDs 0 and 1 SHALL remain main/archive selectors for the existing `list_dialogs` behavior, not custom folder IDs. `unreadOnly` SHALL be boolean. `save_draft` `text` SHALL contain at most 4096 Unicode code points.

#### Scenario: Invalid arguments do not reach Telegram

- **WHEN** a caller provides `limit=1.5`, `limit=0`, or an unknown property
- **THEN** the server returns a validation error before calling Telegram

#### Scenario: Oversized media limit is rejected

- **WHEN** a caller provides `maxMB=8796093022208`
- **THEN** the server rejects the value before attempting a download

#### Scenario: Invalid folder selection is rejected

- **WHEN** `folderId` is missing, a string, fractional, less than 2, or greater than 2147483647
- **THEN** the request fails validation before calling Telegram

#### Scenario: Valid folder selection reaches the application

- **WHEN** a caller supplies `folderId=2` and `limit=50` to `list_folder_dialogs`
- **THEN** the tool passes those integer values to the application and returns text or an MCP tool error

#### Scenario: Invalid mark_read arguments do not change read state

- **WHEN** a caller invokes `mark_read` with a blank `groupUrl`, `messageId=0`, a fractional `messageId`, or `messageId` above 2147483647
- **THEN** the request fails validation before calling Telegram

#### Scenario: Invalid unreadOnly is rejected

- **WHEN** a caller passes `unreadOnly="yes"` or `unreadOnly=1`
- **THEN** the request fails validation before calling Telegram

#### Scenario: Invalid draft text does not reach Telegram

- **WHEN** a caller invokes `save_draft` without `text`, with whitespace-only `text`, or with `text` longer than 4096 code points
- **THEN** the request fails validation before calling Telegram and no draft changes

### Requirement: Environment-only configuration

The application SHALL read settings from environment variables and SHALL NOT automatically load a configuration file or `.env` file. `TELEGRAM_API_ID` SHALL be a positive signed 32-bit integer and `TELEGRAM_API_HASH` SHALL contain exactly 32 hexadecimal characters. `TELEGRAM_PHONE` SHALL be required for setup only.

Optional settings SHALL default to `TELEGRAM_SESSION_PATH=~/.telegram-mcp/session.json`, `TELEGRAM_DOWNLOAD_DIR=~/.telegram-mcp/downloads`, `TELEGRAM_MAX_DOWNLOAD_MB=200`, and `TELEGRAM_REQUEST_TIMEOUT=5m`. Download limits SHALL be non-negative whole MiB values fitting signed 64-bit bytes; zero disables the size limit. Timeouts SHALL be positive durations. Paths beginning with `~/` SHALL resolve under the user's home directory; relative paths SHALL resolve against the working directory.

#### Scenario: Defaults are applied

- **WHEN** optional environment variables are absent
- **THEN** the application uses a 200 MiB download limit and a 5 minute request timeout

#### Scenario: Invalid environment configuration fails safely

- **WHEN** a required variable is missing or an environment value is invalid
- **THEN** the application reports a configuration error without starting MCP serving

### Requirement: Interactive setup and reusable session

The setup command SHALL authenticate an existing Telegram user account, requesting a login code and a 2FA password when required, with hidden terminal input. It SHALL persist the session with owner-only 0600 file permissions and SHALL NOT persist login codes or 2FA passwords as configuration. Subsequent serving SHALL reuse the session without consuming MCP stdin for login prompts. Missing or unauthorized sessions SHALL produce an instruction to run setup. Automatic new-account registration SHALL NOT occur.

Before requesting a code, setup SHALL describe Telegram's reported delivery method on stderr, distinguishing an in-app service notification, SMS (including word or phrase), voice call, Fragment SMS, and other delivery types. Delivery types whose code is entered as a phone login code — including Fragment SMS — SHALL reach the normal hidden code prompt. It SHALL NOT equate a successful code request with confirmed receipt. Delivery types requiring an unimplemented authentication flow SHALL produce an actionable explanation instead of a generic code prompt. Sensitive response payloads, code hashes, login codes, passwords, and full phone numbers SHALL NOT appear in diagnostics.

At a supported code prompt, setup SHALL accept `resend` as an explicit recovery action, matched case-insensitively so that letter-case variants do not consume a sign-in attempt. It SHALL request another code only when Telegram supplies a next delivery method and the server-provided timeout has elapsed. An early request SHALL report the remaining wait without issuing a resend RPC; an absent timeout SHALL impose no additional local delay. Without a next method, setup SHALL explain that retry is unavailable and SHALL NOT request another code. Each successful resend SHALL replace the active delivery metadata and code hash; subsequent login SHALL use the newest hash. Setup SHALL NOT force SMS delivery or automatically loop on errors. When Telegram rejects an entered login code as invalid, setup SHALL prompt for the code again using the current code hash without requesting another code; when the 2FA password is incorrect, setup SHALL prompt for the password again. Expired codes and all other failures SHALL still terminate the attempt. Telegram rate limits and unsupported responses SHALL terminate the attempt with an actionable error and no false success message.

Setup SHALL also provide a code-free `setup qr` alternative that renders a QR login token on stderr for confirmation in the phone app's device-scan flow. QR login SHALL require no phone number and SHALL persist the same reusable session with identical permissions and success behavior. An expired token SHALL refresh with a new rendering while setup keeps waiting. A confirmed scan on a 2FA-protected account SHALL request the 2FA password with hidden terminal input and complete authorization the same way as the code flow. QR export or import failures, including rate limits, SHALL terminate the attempt with an actionable error and no session-saved message. All diagnostics SHALL stay on stderr and stdout SHALL remain empty.

#### Scenario: First login creates a private session

- **WHEN** setup completes with a valid code and required 2FA password, or with a confirmed QR scan
- **THEN** it creates a reusable session file with 0600 permissions

#### Scenario: Noninteractive login requires an interactive terminal

- **WHEN** setup needs credentials but no interactive terminal is available
- **THEN** setup fails with an instruction to run it from a terminal

#### Scenario: Serving without authorization directs setup

- **WHEN** the server starts without an authorized session
- **THEN** it reports that setup must be run
- **AND** it does not consume MCP stdin for prompts

#### Scenario: Delivery channel is visible

- **WHEN** Telegram reports in-app, SMS, voice-call, or Fragment-SMS delivery
- **THEN** setup identifies that channel on stderr before hidden code input
- **AND** it does not claim that the user has received the code

#### Scenario: Fragment-delivered code reaches the code prompt

- **WHEN** Telegram reports code delivery by Fragment SMS
- **THEN** setup describes the channel and prompts for the code with hidden input
- **AND** entering the delivered code completes sign-in like any other supported delivery

#### Scenario: Unsupported delivery does not wait for an unusable code

- **WHEN** Telegram requests a delivery flow that does not yield an enterable code (such as flash call, missed call, required email setup, an email code that needs email verification sign-in, or Firebase SMS that needs device attestation) or returns an unknown delivery type
- **THEN** setup explains the limitation and suggests checking the account in an official Telegram client
- **AND** it does not display a generic login-code prompt or dump the response payload

#### Scenario: Resend is case-insensitive

- **WHEN** the user enters `Resend`, `RESEND`, or any other letter-case variant of `resend` at the code prompt
- **THEN** setup treats it as the resend recovery action, not as a login code
- **AND** no sign-in attempt is consumed by the variant

#### Scenario: Retry waits for Telegram eligibility

- **WHEN** the user enters `resend` before the returned timeout expires
- **THEN** setup reports the remaining wait and allows further input without requesting another code

#### Scenario: Retry uses current authorization state

- **WHEN** the user enters `resend` after the timeout and Telegram supplies a next method
- **THEN** setup requests another code using the current phone and code hash
- **AND** it displays the new delivery method and uses the new hash for subsequent login or resend

#### Scenario: No fallback is available

- **WHEN** the user enters `resend` and Telegram supplied no next delivery method
- **THEN** setup explains that Telegram offers no resend path for this attempt
- **AND** it allows code input or exit without issuing a resend RPC

#### Scenario: Rate limits do not cause repeated requests

- **WHEN** Telegram rejects an initial or repeated code request with a rate limit
- **THEN** setup reports the retry delay when supplied and exits without automatic retries or a session-saved message

#### Scenario: Mistyped login code can be re-entered

- **WHEN** Telegram rejects an entered login code as invalid
- **THEN** setup reports the rejection and prompts for the code again
- **AND** it does not request another code, and a correct code then completes login with the same code hash

#### Scenario: Incorrect 2FA password can be re-entered

- **WHEN** Telegram rejects the entered 2FA password
- **THEN** setup reports the incorrect password and prompts for it again with hidden input

#### Scenario: Expired code terminates setup

- **WHEN** Telegram reports the entered code as expired
- **THEN** setup exits with an actionable error and no session-saved message

#### Scenario: QR login needs no code or phone

- **WHEN** setup runs as `setup qr`
- **THEN** it renders the QR login token on stderr without requiring `TELEGRAM_PHONE`
- **AND** a confirmed scan creates the same reusable 0600 session as the code flow

#### Scenario: Expired QR token refreshes

- **WHEN** the displayed QR token expires before confirmation
- **THEN** setup renders the replacement token and keeps waiting

#### Scenario: QR failure is explicit

- **WHEN** QR export or import fails, including rate limits
- **THEN** setup reports an actionable error without a session-saved message

#### Scenario: QR scan on a 2FA-protected account requests the password

- **WHEN** the QR scan is confirmed but Telegram requires the 2FA password
- **THEN** setup prompts for the password with hidden input
- **AND** a correct password completes authorization with the same reusable session

#### Scenario: Authorization succeeds without another code

- **WHEN** Telegram returns successful existing-account authorization from an initial or repeated code request
- **THEN** setup completes without requesting another login code
- **AND** a sign-up-required response is rejected without registering an account

### Requirement: Stdio isolation and read-only account access

Invocation without arguments SHALL serve MCP over stdin/stdout. The `http` command SHALL serve MCP over HTTP instead and SHALL NOT read MCP messages from stdin. Diagnostics and setup prompts SHALL go to stderr. Help SHALL succeed without credentials. Tools SHALL NOT send, edit, delete, or join chats. No tool other than `mark_read` SHALL acknowledge messages as read. No tool other than `mark_read` and `save_draft` SHALL change Telegram account state. Each tool call SHALL receive the configured request deadline and propagate cancellation to external operations; normal serving SHALL respond to process termination signals by canceling its lifecycle.

#### Scenario: Help and startup errors keep stdout clean

- **WHEN** help is requested or startup fails before MCP serving
- **THEN** stdout remains empty and diagnostics are written to stderr

#### Scenario: Deadline cancellation reaches Telegram

- **WHEN** a tool request exceeds its configured deadline or its MCP request is cancelled
- **THEN** the Telegram operation receives cancellation and the tool returns an error

#### Scenario: Read acknowledgement requires the explicit tool

- **WHEN** a caller reads, searches, polls or downloads messages
- **THEN** Telegram read state is unchanged unless the caller separately invokes `mark_read`

#### Scenario: HTTP mode does not use stdio for MCP

- **WHEN** the server runs as `telegram-mcp http`
- **THEN** it serves MCP only over HTTP and writes nothing to stdout

#### Scenario: Saving a draft sends nothing

- **WHEN** a caller invokes `save_draft`
- **THEN** no message is sent, edited or deleted, and only the chat's draft changes

### Requirement: Crash-safe session persistence

Every write of the Telegram session file, during setup and while serving, SHALL replace the file atomically with owner-only 0600 permissions. An interrupted or failed write, including process termination or a full disk, SHALL leave the previously stored session readable and intact, and SHALL NOT leave temporary files behind on a reported failure.

#### Scenario: Failed session write keeps the previous session

- **WHEN** a session file holds a valid session and a later session write fails before completion
- **THEN** the session file still contains the previous session and no temporary file remains

#### Scenario: Successful session write is private

- **WHEN** a session write completes
- **THEN** the session file contains the new data and has 0600 permissions

### Requirement: Absorb short Telegram rate limits

While serving MCP over stdio or HTTP, when Telegram answers a request with FLOOD_WAIT or FLOOD_PREMIUM_WAIT of at most 30 seconds, the server SHALL wait the indicated time and retry that request once before reporting a result. Longer waits, a second rate-limit answer, and cancellation or deadline expiry during the wait SHALL fail as before, without further retries. The setup command SHALL NOT retry rate-limited requests.

#### Scenario: Short wait is retried

- **WHEN** Telegram answers a tool's request with FLOOD_WAIT of 3 seconds and then succeeds
- **THEN** the tool returns its normal successful result after the wait

#### Scenario: Long wait is reported

- **WHEN** Telegram answers a request with FLOOD_WAIT longer than 30 seconds
- **THEN** the request is not retried and the tool returns an error naming the rate limit

#### Scenario: Retry is attempted only once

- **WHEN** Telegram answers both the request and its retry with a short FLOOD_WAIT
- **THEN** the tool returns an error without a third attempt

#### Scenario: Deadline interrupts the wait

- **WHEN** the tool's deadline expires or its MCP request is cancelled while waiting out a FLOOD_WAIT
- **THEN** the wait stops immediately and the tool returns an error without retrying

#### Scenario: Setup keeps failing fast on rate limits

- **WHEN** Telegram answers a setup login request with a FLOOD_WAIT of any length
- **THEN** setup sends no retry and reports the rate limit as before
