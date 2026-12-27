package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// HTTPHandler serves srv at /mcp for requests carrying the static bearer token.
// TLS is expected to be terminated by a reverse proxy on the same host.
// Tool calls run under their request's context, so the http.Server's BaseContext cancels them.
// The returned wait rejects further tool calls and blocks until the accepted ones have returned.
func HTTPHandler(srv *server.MCPServer, token string) (http.Handler, func()) {
	var (
		mu     sync.Mutex
		closed bool
		calls  sync.WaitGroup
	)

	srv.Use(func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			// http.Server.Shutdown can time out with a request still being read;
			// reject its call instead of racing Add against Wait.
			mu.Lock()
			if closed {
				mu.Unlock()
				return nil, errShuttingDown
			}

			calls.Add(1)
			mu.Unlock()

			defer calls.Done()

			return next(ctx, req)
		}
	})

	mux := http.NewServeMux()
	mux.Handle("/mcp", http.NewCrossOriginProtection().Handler(
		requireBearer(token, server.NewStreamableHTTPServer(srv, server.WithDisableStreaming(true)))))

	return boundedBody(mux), func() {
		mu.Lock()
		closed = true
		mu.Unlock()
		calls.Wait()
	}
}

// requireBearer responds 401 unless the request carries the static bearer token.
func requireBearer(token string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, got, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		// RFC 6750 allows several spaces after the scheme.
		// Hash both sides so the comparison is constant-time regardless of length.
		sum := sha256.Sum256([]byte(strings.TrimLeft(got, " ")))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)

			return
		}

		next.ServeHTTP(w, r)
	})
}

var errShuttingDown = errors.New("server is shutting down")

// bodyTimeout bounds how long a client may take to send a request body; tests shorten it.
var bodyTimeout = 30 * time.Second

const maxBodyBytes = 1 << 20

// boundedBody reads each request body within bodyTimeout and maxBodyBytes before
// authentication. Otherwise a client could stall a connection indefinitely: the 401
// path never reads the body, and net/http drains it afterwards without a deadline.
// The deadline is cleared before next runs, so long tool calls and streams are unaffected.
func boundedBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(bodyTimeout))

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			status := http.StatusRequestTimeout
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				status = http.StatusRequestEntityTooLarge
			}

			w.Header().Set("Connection", "close")
			http.Error(w, http.StatusText(status), status)

			return
		}

		_ = rc.SetReadDeadline(time.Time{})
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}
