package mcp

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adlandh/telegram-mcp/internal/app"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	token      = "0123456789abcdef0123456789abcdef"
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
)

func connectHTTP(t *testing.T, srv *httptest.Server) session {
	t.Helper()
	c, err := client.NewStreamableHttpClient(srv.URL+"/mcp", transport.WithHTTPHeaders(map[string]string{"Authorization": "Bearer " + token}))
	return connect(t, c, err)
}

func TestHTTPHandler(t *testing.T) {
	calls := 0
	handler, _ := HTTPHandler(New(executorFunc(func(_ context.Context, name string, _ app.Arguments) (string, error) {
		calls++
		return name, nil
	})), token)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	endpoint := srv.URL + "/mcp"
	post := func(t *testing.T, edit func(*http.Request)) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, strings.NewReader(initialize))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		edit(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for name, tt := range map[string]struct {
		edit func(*http.Request)
		want int
	}{
		"no header":   {func(*http.Request) {}, http.StatusUnauthorized},
		"basic":       {func(r *http.Request) { r.SetBasicAuth("u", token) }, http.StatusUnauthorized},
		"wrong token": {func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.ToUpper(token)) }, http.StatusUnauthorized},
		"two spaces":  {func(r *http.Request) { r.Header.Set("Authorization", "Bearer  "+token) }, http.StatusOK},
		"cross site": {func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}, http.StatusForbidden},
		"proxied public host": {func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Host = "tg.example.com"
		}, http.StatusForbidden},
		"event stream": {func(r *http.Request) {
			r.Method = http.MethodGet
			r.Header.Set("Authorization", "Bearer "+token)
		}, http.StatusMethodNotAllowed},
		"unauthenticated event stream": {func(r *http.Request) { r.Method = http.MethodGet }, http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			if got := post(t, tt.edit); got != tt.want {
				t.Fatalf("status %d, want %d", got, tt.want)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("rejected requests reached the executor %d times", calls)
	}

	cs := connectHTTP(t, srv)
	tools, err := cs.ListTools(t.Context(), mcp.ListToolsRequest{})
	if err != nil || len(tools.Tools) != 17 {
		t.Fatalf("tools: %v, %v", tools, err)
	}
	r, err := cs.call(t.Context(), "list_folders", map[string]any{})
	if err != nil || r.IsError || r.Content[0].(mcp.TextContent).Text != "list_folders" || calls != 1 {
		t.Fatalf("call: %+v, %v, calls=%d", r, err, calls)
	}
}

func TestHTTPHandlerCancelsCalls(t *testing.T) {
	started, cancelled := make(chan struct{}, 1), make(chan struct{}, 1)
	handler, _ := HTTPHandler(New(executorFunc(func(ctx context.Context, _ string, _ app.Arguments) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		cancelled <- struct{}{}
		return "", ctx.Err()
	})), token)
	life, stop := context.WithCancel(t.Context())
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.BaseContext = func(net.Listener) context.Context { return life }
	srv.Start()
	t.Cleanup(srv.Close)
	t.Cleanup(stop) // a failed case must not leave Close waiting for its call

	post := func(ctx context.Context, session, body string) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Session-Id", session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		return resp.Header.Get("Mcp-Session-Id"), resp.Body.Close()
	}
	send := func(session, body string) string {
		t.Helper()
		id, err := post(t.Context(), session, body)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	call := func(ctx context.Context, session string) {
		t.Helper()
		go func() {
			_, _ = post(ctx, session, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"list_folders","arguments":{}}}`)
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("call did not start")
		}
	}
	wantCancelled := func(by string) {
		t.Helper()
		select {
		case <-cancelled:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not cancel the call", by)
		}
	}
	const cancel = `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`

	mine, other := send("", initialize), send("", initialize)
	call(t.Context(), mine)
	send(other, cancel)
	select {
	case <-cancelled:
		t.Fatal("another session cancelled the call")
	case <-time.After(100 * time.Millisecond):
	}
	send(mine, cancel)
	wantCancelled("notification")

	ctx, disconnect := context.WithCancel(t.Context())
	call(ctx, other)
	disconnect()
	wantCancelled("disconnect")
}

func TestHTTPHandlerRejectsCallsAfterWait(t *testing.T) {
	life, stop := context.WithCancel(t.Context())
	var running, finished atomic.Int32
	handler, wait := HTTPHandler(New(executorFunc(func(ctx context.Context, name string, _ app.Arguments) (string, error) {
		running.Add(1)
		defer finished.Add(1)
		<-ctx.Done()
		return "", ctx.Err()
	})), token)
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.BaseContext = func(net.Listener) context.Context { return life }
	srv.Start()
	t.Cleanup(srv.Close)
	cs := connectHTTP(t, srv)
	call := func() (*mcp.CallToolResult, error) {
		return cs.call(context.WithoutCancel(t.Context()), "list_folders", map[string]any{})
	}
	// Requests racing with shutdown must either be drained by wait or rejected, never both missed.
	for range 20 {
		go func() { _, _ = call() }()
	}
	stop()
	wait()
	if running.Load() != finished.Load() {
		t.Fatalf("wait returned with %d of %d accepted calls still running", running.Load()-finished.Load(), running.Load())
	}
	before := running.Load()
	if r, err := call(); err == nil && !r.IsError {
		t.Fatal("call after wait succeeded")
	}
	if running.Load() != before {
		t.Fatal("call after wait reached the executor")
	}
}

func TestHTTPHandlerBoundsRequestBodies(t *testing.T) {
	old := bodyTimeout
	bodyTimeout = 200 * time.Millisecond
	t.Cleanup(func() { bodyTimeout = old })
	handler, _ := HTTPHandler(New(executorFunc(func(context.Context, string, app.Arguments) (string, error) {
		time.Sleep(3 * bodyTimeout) // outlives the body deadline
		return "done", nil
	})), token)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	for name, auth := range map[string]string{"unauthenticated": "", "authenticated": "Authorization: Bearer " + token + "\r\n"} {
		t.Run("stalled body "+name, func(t *testing.T) {
			conn, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_, _ = fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: %s\r\n%sContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{}", srv.Listener.Addr(), auth)
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			start := time.Now()
			// ReadAll returns only once the server closes the connection.
			resp, err := io.ReadAll(conn)
			if err != nil || time.Since(start) > 2*time.Second || !strings.Contains(string(resp), " 408 ") {
				t.Fatalf("connection held %v: %q, %v", time.Since(start), resp, err)
			}
		})
	}

	t.Run("oversized body", func(t *testing.T) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/mcp", strings.NewReader(strings.Repeat("x", maxBodyBytes+1)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status %d, want 413", resp.StatusCode)
		}
	})

	t.Run("long call", func(t *testing.T) {
		cs := connectHTTP(t, srv)
		r, err := cs.call(t.Context(), "list_folders", map[string]any{})
		if err != nil || r.IsError || r.Content[0].(mcp.TextContent).Text != "done" {
			t.Fatalf("long call: %+v, %v", r, err)
		}
	})
}
