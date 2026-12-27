# mcp-http-transport Specification

## Purpose

Lets remote or containerized MCP clients reach the Telegram MCP server over an authenticated HTTP endpoint published through a TLS-terminating reverse proxy instead of a local stdio child process.

## Requirements

### Requirement: Opt-in HTTP transport

The command `telegram-mcp http` SHALL serve MCP over the Streamable HTTP transport at path `/mcp` on the address in `TELEGRAM_MCP_HTTP_ADDR` (`host:port`, default `127.0.0.1:8080`). Without arguments, the server SHALL serve stdio only, and HTTP settings SHALL be neither read for mode selection nor validated. Extra arguments after `http` SHALL be rejected. Both transports SHALL expose the same tools, validation, deadlines and read-only guarantees, and require the same authorized session.

#### Scenario: Stdio remains the default

- **WHEN** the server starts without arguments, even if `TELEGRAM_MCP_HTTP_ADDR` or `TELEGRAM_MCP_HTTP_TOKEN` is set or invalid
- **THEN** it serves MCP over stdin/stdout and opens no network listener

#### Scenario: HTTP command uses the default address

- **WHEN** `telegram-mcp http` runs with a valid token, no `TELEGRAM_MCP_HTTP_ADDR`, and an authorized session
- **THEN** it listens on `127.0.0.1:8080` and does not read MCP messages from stdin

#### Scenario: HTTP mode serves the tool catalog

- **WHEN** `telegram-mcp http` runs with a valid token and an authorized session
- **THEN** an authenticated MCP client connecting to `/mcp` can initialize and list the same 17 tools as over stdio

#### Scenario: Extra HTTP arguments are rejected

- **WHEN** the command is `telegram-mcp http extra`
- **THEN** it fails with an argument error before loading the session or opening a listener

#### Scenario: HTTP mode without a session directs setup

- **WHEN** `telegram-mcp http` runs but the session is missing or unauthorized
- **THEN** the server reports that setup must be run and does not open a listener

### Requirement: Bearer token authentication

The `http` command SHALL require `TELEGRAM_MCP_HTTP_TOKEN`, at least 32 characters after trimming whitespace, and SHALL reject the placeholder value published in `.env.example`. Every HTTP request SHALL carry `Authorization: Bearer <token>`. The comparison SHALL run in constant time. Requests within the body limits of the bounded connection lifetime requirement that have a missing, malformed or wrong token SHALL receive `401 Unauthorized` before any MCP message is processed or Telegram is contacted; requests failing those limits receive `408` or `413` instead. The token SHALL NOT appear in diagnostics.

#### Scenario: Missing token configuration fails startup

- **WHEN** `telegram-mcp http` runs and `TELEGRAM_MCP_HTTP_TOKEN` is unset or shorter than 32 characters
- **THEN** the application reports a configuration error before loading the session and does not start serving

#### Scenario: Published placeholder token fails startup

- **WHEN** `telegram-mcp http` runs with `TELEGRAM_MCP_HTTP_TOKEN=replace_with_output_of_openssl_rand_hex_32`
- **THEN** the application reports a configuration error telling the operator to generate a random token, and does not start serving

#### Scenario: Unauthenticated request is rejected

- **WHEN** a request to `/mcp` has no `Authorization` header, a non-bearer scheme, or a wrong token
- **THEN** the server responds `401` and no tool executes

#### Scenario: Authenticated request is served

- **WHEN** a request carries the configured bearer token
- **THEN** the server processes it as an MCP message

### Requirement: Loopback-only plaintext listener

The server SHALL serve plain HTTP only and SHALL NOT terminate TLS itself; HTTPS is the responsibility of a reverse proxy on the same host. The server SHALL refuse to start unless the listen host in `TELEGRAM_MCP_HTTP_ADDR` is a loopback IP literal or `localhost`. An empty host such as `:8080` counts as non-loopback. The server SHALL keep DNS-rebinding and cross-origin request protection enabled.

#### Scenario: Non-loopback address is refused

- **WHEN** `telegram-mcp http` runs and `TELEGRAM_MCP_HTTP_ADDR` is `0.0.0.0:8080`, `:8080` or a non-loopback IP
- **THEN** the application reports a configuration error that tells the operator to bind to loopback and publish through a reverse proxy

#### Scenario: Loopback address is accepted

- **WHEN** `telegram-mcp http` runs and `TELEGRAM_MCP_HTTP_ADDR` is `127.0.0.1:8080`, `[::1]:8080` or `localhost:8080`
- **THEN** the server serves plain HTTP on that address

#### Scenario: Proxied request with loopback Host is served

- **WHEN** a reverse proxy forwards an authenticated request and sets the `Host` header to the loopback upstream address
- **THEN** the server processes it as an MCP message

#### Scenario: Non-loopback Host header is rejected

- **WHEN** a request reaches the loopback listener with a non-loopback `Host` header, such as a public domain forwarded unchanged by a proxy or a DNS-rebinding attack
- **THEN** the server responds `403` without processing the MCP message

#### Scenario: Cross-origin browser request is rejected

- **WHEN** a request arrives with browser cross-site fetch metadata or a mismatched `Origin`
- **THEN** the server rejects it without processing the MCP message

### Requirement: HTTP lifecycle and output isolation

In HTTP mode, the server SHALL write diagnostics, including the listening address, only to stderr and SHALL leave stdout empty. On SIGINT or SIGTERM it SHALL stop accepting connections, cancel in-flight tool calls and exit. A listen failure, such as an address already in use, SHALL terminate startup with an error. When serving stops for any reason, including a listener error after startup, the server SHALL cancel in-flight tool calls and wait for them to finish their cleanup before the Telegram connection is closed, and SHALL return the serving error.

#### Scenario: Termination stops the HTTP server

- **WHEN** the process receives SIGTERM while serving HTTP
- **THEN** the listener closes, in-flight Telegram operations receive cancellation, and the process exits

#### Scenario: Listen failure is reported

- **WHEN** the configured address is already in use
- **THEN** the application exits with an error on stderr

#### Scenario: Listener error drains in-flight calls

- **WHEN** the listener fails while a tool call is blocked in a Telegram operation
- **THEN** the call receives cancellation and completes its cleanup before HTTP serving returns the listener error

### Requirement: Bounded HTTP connection lifetime

The HTTP listener SHALL close a connection whose request body is not fully received within a fixed deadline, whether or not the request is authenticated, and SHALL close keep-alive connections that stay idle between requests beyond a fixed timeout. Request bodies larger than 1 MiB SHALL be rejected with `413` before authentication. These limits SHALL NOT end response streams or tool calls that run longer than the deadlines once the request body has been received.

#### Scenario: Stalled request body is dropped

- **WHEN** a client sends complete headers to `/mcp` with a `Content-Length` larger than the bytes it sends, then stops sending
- **THEN** the server closes the connection after the body deadline, whether or not the request carried a valid token

#### Scenario: Oversized request body is rejected

- **WHEN** a client sends a request body larger than 1 MiB to `/mcp`
- **THEN** the server responds `413` and no tool executes

#### Scenario: Idle keep-alive connection is closed

- **WHEN** a client completes a request and leaves the keep-alive connection idle past the idle timeout
- **THEN** the server closes the connection

#### Scenario: Long tool call is not cut off

- **WHEN** an authenticated tool call runs longer than the body deadline after its request body was received
- **THEN** the call completes and its response is delivered

### Requirement: HTTP tool call cancellation

In HTTP mode, a running tool call SHALL be cancelled when the client closes the connection carrying that call, or when the client sends an MCP `notifications/cancelled` message for its request ID in the same MCP session. Cancellation SHALL reach the Telegram operation, and incomplete download files SHALL be cleaned up as for any other cancelled call.

#### Scenario: Client disconnect cancels the call

- **WHEN** a client closes its HTTP connection while its tool call is blocked in a Telegram operation
- **THEN** the Telegram operation receives cancellation

#### Scenario: Cancellation notification cancels the call

- **WHEN** an authenticated client sends `notifications/cancelled` with the ID of its running tool call and the same `Mcp-Session-Id`
- **THEN** the Telegram operation receives cancellation

#### Scenario: Cancellation does not cross sessions

- **WHEN** a client sends `notifications/cancelled` with a request ID that is in use only by a tool call in another MCP session
- **THEN** that tool call keeps running

### Requirement: No standalone server event stream

The HTTP endpoint SHALL NOT offer a standalone server-to-client event stream. An authenticated `GET` request to `/mcp` that passes the `Host` check and the body limits of the bounded connection lifetime requirement SHALL receive `405 Method Not Allowed`. Tool results SHALL be delivered in the response to the `POST` request that carried the call.

#### Scenario: GET is not supported

- **WHEN** an authenticated client sends `GET /mcp` with `Accept: text/event-stream` and no request body
- **THEN** the server responds `405`

#### Scenario: Unauthenticated GET reveals nothing

- **WHEN** a client sends `GET /mcp` without a valid bearer token and with no request body
- **THEN** the server responds `401`
