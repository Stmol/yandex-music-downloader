package utils

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ya-music/ya/model"
)

const (
	UserAgent             = "Yandex-Music-API"
	DefaultRequestTimeout = 30 * time.Second
)

type HttpClient struct {
	httpClient      *http.Client
	headers         map[string]string
	logger          *DownloadLogger
	mu              sync.RWMutex
	ctx             context.Context
	cancel          context.CancelFunc
	requestTimeout  time.Duration
	downloadTimeout time.Duration
	apiUnauthorized atomic.Bool
}

func NewHttpClient() *HttpClient {
	return NewHttpClientWithLogger(nil)
}

func NewHttpClientWithLogger(logger *DownloadLogger) *HttpClient {
	if logger == nil {
		logger = NewDiscardDownloadLogger()
	}

	ctx, cancel := context.WithCancel(context.Background())

	client := &HttpClient{
		httpClient: &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// A 307 or 308 could replay the private form even without OAuth.
			if via[0].Method == http.MethodPost {
				return http.ErrUseLastResponse
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			req.Header.Del("Referer")
			restrictAuthorization(req)
			return nil
		}},
		headers:         make(map[string]string),
		logger:          logger,
		ctx:             ctx,
		cancel:          cancel,
		requestTimeout:  DefaultRequestTimeout,
		downloadTimeout: 0,
	}

	client.headers["User-Agent"] = UserAgent
	client.headers["Content-Type"] = "application/json"

	return client
}

// WithContext shares the configured transport but isolates cancellation for one operation.
func (c *HttpClient) WithContext(ctx context.Context) *HttpClient {
	return &HttpClient{
		httpClient:      c.httpClient,
		headers:         maps.Clone(c.headers),
		logger:          c.logger,
		ctx:             ctx,
		requestTimeout:  c.requestTimeout,
		downloadTimeout: c.downloadTimeout,
	}
}

func (c *HttpClient) Logger() *DownloadLogger {
	return c.logger
}

func (c *HttpClient) Cancel() {
	if c == nil {
		return
	}

	c.mu.RLock()
	cancel := c.cancel
	c.mu.RUnlock()
	if cancel == nil {
		return
	}

	cancel()
}

func (c *HttpClient) ResetCancel() {
	if c == nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())

	c.mu.Lock()
	c.ctx = ctx
	c.cancel = cancel
	c.mu.Unlock()
}

// APIUnauthorized records 401s even when a fallback succeeds. WithContext
// creates an independent scope so abandoned reads cannot expire another one.
func (c *HttpClient) APIUnauthorized() bool { return c.apiUnauthorized.Load() }

func (c *HttpClient) SetToken(token string) {
	c.apiUnauthorized.Store(false)
	if token == "" {
		delete(c.headers, "Authorization")
		return
	}
	c.headers["Authorization"] = "OAuth " + token
}

// Resource URLs and redirects can point outside the authenticated API.
func restrictAuthorization(req *http.Request) {
	if !apiDestination(req.URL) {
		req.Header.Del("Authorization")
	}
}

func apiDestination(u *url.URL) bool {
	return u.Scheme == "https" && strings.EqualFold(u.Hostname(), "api.music.yandex.net") && (u.Port() == "" || u.Port() == "443")
}

// PostAPIForm keeps private form data and potentially echoed errors out of diagnostics.
func (c *HttpClient) PostAPIForm(endpoint string, form url.Values) ([]byte, error) {
	ctx, cancel := withOptionalTimeout(c.baseContext(), c.requestTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil || !apiDestination(req.URL) || req.URL.User != nil {
		return nil, errors.New("invalid API destination")
	}
	for key, value := range c.headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _, err := c.do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &TransportError{errors.New("API request failed")}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, &HTTPStatusError{StatusCode: resp.StatusCode}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("unexpected API response")
	}
	body, err := io.ReadAll(resp.Body)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, &TransportError{errors.New("API response read failed")}
	}
	return body, nil
}

func (c *HttpClient) SetProxy(u *url.URL) error {
	transport, err := NewProxyTransport(u)
	if err != nil {
		return err
	}

	c.SetTransport(transport)
	return nil
}

func (c *HttpClient) SetTransport(rt http.RoundTripper) {
	c.httpClient.Transport = rt
}

// Transport returns the configured transport, or nil for http.DefaultTransport.
func (c *HttpClient) Transport() http.RoundTripper {
	if c == nil || c.httpClient == nil {
		return nil
	}
	return c.httpClient.Transport
}

func (c *HttpClient) SetDownloadTimeout(timeout time.Duration) {
	if timeout < 0 {
		timeout = 0
	}

	c.downloadTimeout = timeout
}

func (c *HttpClient) Get(url string) ([]byte, error) {
	return c.GetWithContext(RequestLogContext{}, url)
}

func (c *HttpClient) GetWithContext(reqCtx RequestLogContext, url string) ([]byte, error) {
	return c.GetWithContextAndHeaders(reqCtx, url, nil)
}

func (c *HttpClient) GetWithContextAndHeaders(reqCtx RequestLogContext, url string, headers map[string]string) ([]byte, error) {
	ctx, cancel := withOptionalTimeout(c.baseContext(), c.requestTimeout)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := c.newGetRequest(ctx, url, headers)
	if err != nil {
		c.logRequest(slog.LevelError, reqCtx, "http request create failed", url,
			"error", err,
		)
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	startedAt := time.Now()
	c.logRequest(slog.LevelInfo, reqCtx, "http request started", url,
		"headers", SanitizeHeaders(req.Header),
		"request_bytes", req.ContentLength,
	)

	logFailure := func(msg string, err error, attrs ...any) {
		attrs = append(attrs, "duration_ms", time.Since(startedAt).Milliseconds())
		if errors.Is(err, context.Canceled) {
			c.logRequest(slog.LevelInfo, reqCtx, "http request canceled", url, attrs...)
			return
		}
		c.logRequest(slog.LevelError, reqCtx, msg, url, append(attrs, "error", err)...)
	}
	resp, final, err := c.do(req)
	if err != nil {
		logFailure("http request failed", err)
		return nil, &TransportError{fmt.Errorf("failed to send request: %w", err)}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		err = c.safeRequestError(err)
		logFailure("http response read failed", err, "status_code", resp.StatusCode)
		readErr := &TransportError{fmt.Errorf("failed to read response body: %w", err)}
		if resp.StatusCode >= http.StatusBadRequest {
			return nil, &HTTPStatusError{StatusCode: resp.StatusCode, readErr: readErr}
		}
		return nil, readErr
	}

	logLevel := slog.LevelInfo
	if resp.StatusCode >= http.StatusBadRequest {
		logLevel = slog.LevelError
	}

	c.logRequest(logLevel, reqCtx, "http request finished", url,
		"status_code", resp.StatusCode,
		"duration_ms", time.Since(startedAt).Milliseconds(),
		"response_bytes", len(body),
	)

	if resp.StatusCode == http.StatusPartialContent && req.Header.Get("Range") == "" {
		return nil, errors.New("unexpected partial response")
	}

	// A provider can echo credentials anywhere in the payload, including error names.
	private := c.headers["Authorization"] != "" || apiDestination(req.URL) || apiDestination(final.URL)
	var errorResp model.ErrorResponse
	if err := json.Unmarshal(body, &errorResp); err == nil && errorResp.IsError() {
		if private || sensitiveDiagnostic(string(body)) || sensitiveDiagnostic(errorResp.Error()) {
			errorResp = model.ErrorResponse{}
			errorResp.APIError.Name = "API error"
		}
		c.logRequest(slog.LevelError, reqCtx, "api returned error payload", url,
			"status_code", resp.StatusCode,
		)
		if resp.StatusCode >= http.StatusBadRequest {
			return nil, &HTTPStatusError{StatusCode: resp.StatusCode, APIError: &errorResp}
		}
		return nil, &errorResp
	}

	if resp.StatusCode >= http.StatusBadRequest {
		if private || json.Valid(body) {
			return nil, &HTTPStatusError{StatusCode: resp.StatusCode}
		}
		return nil, newHTTPStatusError(resp.StatusCode, body)
	}

	return body, nil
}

func (c *HttpClient) newGetRequest(ctx context.Context, url string, extraHeaders map[string]string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("invalid request URL")
	}

	for key, value := range c.headers {
		req.Header.Set(key, value)
	}
	for key, value := range extraHeaders {
		req.Header.Set(key, value)
	}
	restrictAuthorization(req)
	return req, nil
}

func (c *HttpClient) DownloadBytesWithContext(reqCtx RequestLogContext, url string) ([]byte, error) {
	ctx, cancel := withOptionalTimeout(c.baseContext(), c.downloadTimeout)
	defer cancel()

	req, err := c.createDownloadRequest(ctx, url)
	if err != nil {
		c.logRequest(slog.LevelError, reqCtx, "download request create failed", url,
			"error", err,
		)
		return nil, err
	}

	startedAt := time.Now()
	c.logRequest(slog.LevelInfo, reqCtx, "download request started", url,
		"headers", SanitizeHeaders(req.Header),
	)

	resp, _, err := c.do(req)
	if err != nil {
		c.logRequest(slog.LevelError, reqCtx, "download request failed", url,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"error", err,
		)
		return nil, fmt.Errorf("failed to download bytes: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		err = c.safeRequestError(err)
		c.logRequest(slog.LevelError, reqCtx, "download response read failed", url,
			"status_code", resp.StatusCode,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"error", err,
		)
		return nil, fmt.Errorf("failed to read download response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		c.logRequest(slog.LevelError, reqCtx, "download request finished with bad status", url,
			"status_code", resp.StatusCode,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"response_bytes", len(body),
		)
		return nil, fmt.Errorf("failed to download bytes: status code %d", resp.StatusCode)
	}

	c.logRequest(slog.LevelInfo, reqCtx, "download request finished", url,
		"status_code", resp.StatusCode,
		"duration_ms", time.Since(startedAt).Milliseconds(),
		"response_bytes", len(body),
	)

	return body, nil
}

func (c *HttpClient) DownloadToWriterWithContext(reqCtx RequestLogContext, url string, writer io.Writer) (int64, error) {
	return c.downloadResponseToWriter(reqCtx, url, writer, "")
}

func (c *HttpClient) DownloadFileWithContext(reqCtx RequestLogContext, url, destination string) error {
	out, err := os.CreateTemp(filepath.Dir(destination), filepath.Base(destination)+".*.part")
	if err != nil {
		return fmt.Errorf("error creating file: %w", err)
	}
	tempPath := out.Name()
	cleanupTempFile := true
	defer func() {
		if out != nil {
			_ = out.Close()
		}
		if cleanupTempFile {
			_ = os.Remove(tempPath)
		}
	}()

	if _, err := c.downloadResponseToWriter(reqCtx, url, out, destination); err != nil {
		return err
	}

	if err := out.Close(); err != nil {
		c.logRequest(slog.LevelError, reqCtx, "download file save failed", url,
			"destination", destination,
			"error", err,
		)
		return fmt.Errorf("error closing temp file: %w", err)
	}
	out = nil

	if err := os.Rename(tempPath, destination); err != nil {
		c.logRequest(slog.LevelError, reqCtx, "download file save failed", url,
			"destination", destination,
			"error", err,
		)
		return fmt.Errorf("error renaming temp file: %w", err)
	}

	cleanupTempFile = false
	return nil
}

// prefixDestination puts the destination attribute first when a file target is set.
func prefixDestination(destination string, args []any) []any {
	if destination == "" {
		return args
	}
	return append([]any{"destination", destination}, args...)
}

func (c *HttpClient) downloadResponseToWriter(reqCtx RequestLogContext, url string, writer io.Writer, destination string) (int64, error) {
	ctx, cancel := withOptionalTimeout(c.baseContext(), c.downloadTimeout)
	defer cancel()

	req, err := c.createDownloadRequest(ctx, url)
	if err != nil {
		args := prefixDestination(destination, []any{"error", err})
		c.logRequest(slog.LevelError, reqCtx, "download request create failed", url, args...)
		return 0, err
	}

	startedAt := time.Now()
	startArgs := prefixDestination(destination, []any{"headers", SanitizeHeaders(req.Header)})
	c.logRequest(slog.LevelInfo, reqCtx, "download request started", url, startArgs...)

	resp, _, err := c.do(req)
	if err != nil {
		failArgs := prefixDestination(destination, []any{
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"error", err,
		})
		c.logRequest(slog.LevelError, reqCtx, "download request failed", url, failArgs...)
		return 0, fmt.Errorf("failed to download file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		badArgs := prefixDestination(destination, []any{
			"status_code", resp.StatusCode,
			"duration_ms", time.Since(startedAt).Milliseconds(),
		})
		c.logRequest(slog.LevelError, reqCtx, "download request finished with bad status", url, badArgs...)
		return 0, fmt.Errorf("failed to download file: status code %d", resp.StatusCode)
	}

	buf := make([]byte, 1024*1024)
	written, err := io.CopyBuffer(writer, resp.Body, buf)
	if err != nil {
		err = c.safeRequestError(err)
		copyArgs := prefixDestination(destination, []any{
			"status_code", resp.StatusCode,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"error", err,
		})
		if destination != "" {
			c.logRequest(slog.LevelError, reqCtx, "download file save failed", url, copyArgs...)
		} else {
			c.logRequest(slog.LevelError, reqCtx, "download response copy failed", url, copyArgs...)
		}
		return written, fmt.Errorf("error writing to file: %w", err)
	}

	finishArgs := prefixDestination(destination, []any{
		"status_code", resp.StatusCode,
		"duration_ms", time.Since(startedAt).Milliseconds(),
		"response_bytes", written,
	})
	c.logRequest(slog.LevelInfo, reqCtx, "download request finished", url, finishArgs...)

	return written, nil
}

func (c *HttpClient) createDownloadRequest(ctx context.Context, url string) (*http.Request, error) {
	req, err := c.newGetRequest(ctx, url, nil)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}
	return req, nil
}

func (c *HttpClient) baseContext() context.Context {
	if c == nil {
		return context.Background()
	}

	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.ctx == nil {
		return context.Background()
	}

	return c.ctx
}

func withOptionalTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return ctx, func() {}
	}

	return context.WithTimeout(ctx, timeout)
}

func (c *HttpClient) logRequest(level slog.Level, reqCtx RequestLogContext, msg, rawURL string, args ...any) {
	attrs := []any{
		"method", http.MethodGet,
		"url", SanitizeURL(rawURL),
	}
	attrs = append(attrs, args...)
	c.logger.LogRequest(level, reqCtx, msg, attrs...)
}

// Track the last permitted request locally. A transport may omit Response.Request
// or rewrite the destination internally.
func (c *HttpClient) do(req *http.Request) (*http.Response, *http.Request, error) {
	client := *c.httpClient
	final := req
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if err := c.httpClient.CheckRedirect(next, via); err != nil {
			return err
		}
		final = next
		return nil
	}
	resp, err := client.Do(req)
	if err == nil && resp.StatusCode == http.StatusUnauthorized && apiDestination(final.URL) &&
		strings.HasPrefix(final.Header.Get("Authorization"), "OAuth ") {
		c.apiUnauthorized.Store(true)
	}
	// net/http wraps transport errors with the full request URL, including signatures.
	if e, ok := err.(*url.Error); ok {
		return nil, nil, c.safeRequestError(e.Err)
	}
	return resp, final, err
}

func (c *HttpClient) safeRequestError(err error) error {
	token := strings.TrimSpace(strings.TrimPrefix(c.headers["Authorization"], "OAuth "))
	if sensitiveDiagnostic(err.Error()) || (token != "" && strings.Contains(err.Error(), token)) {
		return errors.New("HTTP request failed")
	}
	return err
}

func isMostlyPrintable(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	printable := 0
	for _, b := range body {
		if b == '\n' || b == '\r' || b == '\t' || (b >= 32 && b < 127) {
			printable++
		}
	}
	return printable*4 >= len(body)*3
}
