package utils

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"ya-music/ya/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

// respondWith serves a constant response; method, when set, is asserted.
func respondWith(t *testing.T, method string, status int, contentType, body string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if method != "" {
			assert.Equal(t, method, r.Method)
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(body))
	}
}

// serveHangingStream writes a partial response, signals started, and holds the
// connection open until the client cancels the request.
func serveHangingStream(started chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}

		close(started)
		<-r.Context().Done()
		_, _ = w.Write([]byte(" content"))
	}
}

// newLoggingClient returns an HttpClient that logs requests to logs, with the
// optional token set.
func newLoggingClient(logs *bytes.Buffer, token string) *HttpClient {
	client := NewHttpClientWithLogger(NewDownloadLoggerForWriter(logs))
	if token != "" {
		client.SetToken(token)
	}
	return client
}

func TestNewHttpClient(t *testing.T) {
	client := NewHttpClient()

	assert.NotNil(t, client.httpClient)
	assert.Zero(t, client.httpClient.Timeout)
	assert.Equal(t, DefaultRequestTimeout, client.requestTimeout)
	assert.Zero(t, client.downloadTimeout)
	assert.Equal(t, UserAgent, client.headers["User-Agent"])
	assert.Equal(t, "application/json", client.headers["Content-Type"])
}

func TestAuthorizationOnlySentToHTTPSAPI(t *testing.T) {
	server := startServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" {
			assert.Equal(t, "OAuth TOKEN", r.Header.Get("Authorization"))
			http.Redirect(w, r, "https://cdn.api.music.yandex.net/cover", http.StatusFound)
			return
		}
		assert.Empty(t, r.Header.Get("Authorization"))
		assert.Empty(t, r.Referer())
	})
	client := NewHttpClient()
	client.SetTransport(&hostRewriteTransport{targetHost: server.Listener.Addr().String()})
	client.SetToken("TOKEN")
	_, err := client.Get("https://api.music.yandex.net/api")
	require.NoError(t, err)
	for _, target := range []string{"http://api.music.yandex.net", "https://api.music.yandex.net:8443", "https://cover.invalid"} {
		_, err := client.DownloadBytesWithContext(RequestLogContext{}, target)
		require.NoError(t, err)
	}
	client.SetToken("")
	_, err = client.Get("https://api.music.yandex.net/cleared")
	require.NoError(t, err)
}

func TestSignedURLsStayOutOfDiagnostics(t *testing.T) {
	var logs bytes.Buffer
	client := newLoggingClient(&logs, "")
	server := startServer(t, respondWith(t, "", 200, "application/json", `{"downloadInfoUrl":"https://cdn.invalid/?sig=PRIVATE"}`))
	_, err := client.Get(server.URL)
	require.NoError(t, err)
	assert.NotContains(t, logs.String(), "PRIVATE")

	for _, body := range []string{
		`{"error":{"name":"expired","message":"https://cdn.invalid/?sig=PRIVATE"}}`,
		"Expired link https://cdn.invalid/?sig=PRIVATE",
	} {
		failed := startServer(t, respondWith(t, "", http.StatusServiceUnavailable, "", body))
		_, err = client.Get(failed.URL)
		require.Error(t, err)
		assert.True(t, IsRetryableHTTPError(err))
		assert.NotContains(t, err.Error(), "PRIVATE")
	}
	client.Cancel()
	_, err = client.Get(server.URL + "/PRIVATE?sig=PRIVATE")
	require.ErrorIs(t, err, context.Canceled)
	assert.NotContains(t, err.Error(), "PRIVATE")
	assert.NotContains(t, logs.String(), "PRIVATE")
}

func TestSetDownloadTimeout(t *testing.T) {
	client := NewHttpClient()

	client.SetDownloadTimeout(42 * time.Second)
	assert.Equal(t, 42*time.Second, client.downloadTimeout)

	client.SetDownloadTimeout(-1 * time.Second)
	assert.Zero(t, client.downloadTimeout)
}

func TestSetTransport(t *testing.T) {
	server := startServer(t, respondWith(t, "", 0, "", `{"result":"ok"}`))

	client := NewHttpClient()
	client.SetTransport(&hostRewriteTransport{
		targetHost: server.Listener.Addr().String(),
		base:       http.DefaultTransport,
	})

	body, err := client.Get("https://api.music.yandex.net/test")
	require.NoError(t, err)
	assert.Contains(t, string(body), "ok")
}

type hostRewriteTransport struct {
	targetHost string
	base       http.RoundTripper
}

func (t *hostRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.URL.Scheme = "http"
	cloned.URL.Host = t.targetHost
	cloned.Host = t.targetHost

	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(cloned)
}

func TestGet(t *testing.T) {
	server := startServer(t, respondWith(t, http.MethodGet, 0, "", `{"result": "success"}`))

	resp, err := NewHttpClient().Get(server.URL)

	assert.NoError(t, err)
	assert.Equal(t, `{"result": "success"}`, string(resp))
}

func TestGetWithContextAndHeadersScopesOverridesToOneRequest(t *testing.T) {
	server := startServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, int64(0), r.ContentLength)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		_, _ = w.Write([]byte(r.UserAgent()))
	})
	client := NewHttpClient()
	headers := map[string]string{"User-Agent": "custom"}
	body, err := client.GetWithContextAndHeaders(RequestLogContext{}, server.URL, headers)
	require.NoError(t, err)
	assert.Equal(t, "custom", string(body))

	body, err = client.Get(server.URL)
	require.NoError(t, err)
	assert.Equal(t, UserAgent, string(body))
}

func TestGetUsesConfiguredRequestTimeout(t *testing.T) {
	server := startServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result":"success"}`))
	})

	client := NewHttpClient()
	client.requestTimeout = 50 * time.Millisecond

	_, err := client.Get(server.URL)

	assert.Error(t, err)
	assert.ErrorContains(t, err, "context deadline exceeded")
}

func TestGetRecognizesResultWrappedAPIErrorPayload(t *testing.T) {
	server := startServer(t, respondWith(t, "", http.StatusForbidden, "", `{"result":{"name":"track-download-info-error","message":"not-allowed"}}`))

	_, err := NewHttpClient().Get(server.URL)

	assert.Error(t, err)
	assert.ErrorContains(t, err, "not-allowed")
}

func TestGetReturnsHTTPStatusErrorForNonJSONRateLimit(t *testing.T) {
	server := startServer(t, respondWith(t, "", http.StatusTooManyRequests, "application/octet-stream", "Captcha required"))

	client := NewHttpClient()
	body, err := client.Get(server.URL)

	assert.Empty(t, body)
	require.Error(t, err)
	assert.ErrorContains(t, err, "HTTP 429")
	assert.ErrorContains(t, err, "Captcha required")
	assert.True(t, IsRetryableHTTPError(err))
}

type failingGetTransport struct {
	err  error
	body bool
}

func (tr failingGetTransport) RoundTrip(*http.Request) (*http.Response, error) {
	if !tr.body {
		return nil, tr.err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(iotest.ErrReader(tr.err))}, nil
}

func TestGetCancellationLog(t *testing.T) {
	for _, tr := range []failingGetTransport{
		{err: context.Canceled}, {err: context.Canceled, body: true}, {err: context.DeadlineExceeded},
	} {
		var logs bytes.Buffer
		client := newLoggingClient(&logs, "")
		client.SetTransport(tr)
		_, err := client.Get("https://example.invalid")
		require.ErrorIs(t, err, tr.err)
		if tr.err == context.Canceled {
			assert.Contains(t, logs.String(), "http request canceled")
			assert.NotContains(t, logs.String(), "level=ERROR")
		} else {
			assert.Contains(t, logs.String(), "level=ERROR")
		}
	}
}

func TestGetWithContextLogsRequestAndRedactsAuthorization(t *testing.T) {
	var logs bytes.Buffer
	server := startServer(t, respondWith(t, http.MethodGet, 0, "", `{"result": "success"}`))

	client := newLoggingClient(&logs, "secret-token")
	client.SetTransport(&hostRewriteTransport{targetHost: server.Listener.Addr().String()})

	trackCtx := TrackLogContext{
		ID:    "123",
		Title: "Test Track",
		URL:   "https://music.yandex.ru/track/123",
	}

	resp, err := client.GetWithContext(RequestLogContext{
		Track:     trackCtx,
		Stage:     "download_info",
		Operation: "fetch_download_info",
	}, "https://api.music.yandex.net/test")

	assert.NoError(t, err)
	assert.Equal(t, `{"result": "success"}`, string(resp))
	assert.Contains(t, logs.String(), "http request started")
	assert.Contains(t, logs.String(), "http request finished")
	assert.Contains(t, logs.String(), "track_title=\"Test Track\"")
	assert.Contains(t, logs.String(), "stage=download_info")
	assert.NotContains(t, logs.String(), "secret-token")
	assert.Contains(t, logs.String(), "***")
}

type trackingWriter struct {
	bytes.Buffer
	closed bool
}

func (w *trackingWriter) Close() error {
	w.closed = true
	return nil
}

func TestDownloadToWriterWithContext(t *testing.T) {
	for _, tt := range []struct {
		name      string
		handler   http.HandlerFunc
		wantBody  string
		wantErrOn string
	}{
		{"writes bytes without closing the writer", respondWith(t, http.MethodGet, 0, "", "audio-data"), "audio-data", ""},
		{"rejects bad status", respondWith(t, "", http.StatusServiceUnavailable, "", "unavailable"), "", "status code 503"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := startServer(t, tt.handler)
			client := NewHttpClient()
			writer := &trackingWriter{}

			written, err := client.DownloadToWriterWithContext(
				RequestLogContext{Stage: "download_file", Operation: "download_mp3"},
				server.URL,
				writer,
			)

			if tt.wantErrOn != "" {
				assert.Error(t, err)
				assert.ErrorContains(t, err, tt.wantErrOn)
				assert.Zero(t, written)
				assert.Empty(t, writer.Bytes())
			} else {
				assert.NoError(t, err)
				assert.Equal(t, int64(len(tt.wantBody)), written)
				assert.Equal(t, []byte(tt.wantBody), writer.Bytes())
			}
			assert.False(t, writer.closed)
		})
	}
}

func TestDownloadToWriterWithContextStopsOnCancel(t *testing.T) {
	serverStarted := make(chan struct{})
	server := startServer(t, serveHangingStream(serverStarted))

	client := NewHttpClient()
	writer := &trackingWriter{}

	errCh := make(chan error, 1)
	go func() {
		_, err := client.DownloadToWriterWithContext(
			RequestLogContext{Stage: "download_file", Operation: "download_mp3"},
			server.URL,
			writer,
		)
		errCh <- err
	}()

	<-serverStarted
	client.Cancel()

	err := <-errCh
	assert.Error(t, err)
	assert.False(t, writer.closed)
}

func TestDownloadFile(t *testing.T) {
	const content = "test file content"
	for _, tt := range []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{"writes the response body to the target file", respondWith(t, http.MethodGet, 0, "", content), false},
		{"propagates download errors", respondWith(t, "", http.StatusNotFound, "", ""), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := startServer(t, tt.handler)
			tempFile := filepath.Join(t.TempDir(), "test_download.tmp")

			err := NewHttpClient().DownloadFileWithContext(RequestLogContext{}, server.URL, tempFile)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}

			assert.NoError(t, err)
			data, readErr := os.ReadFile(tempFile)
			assert.NoError(t, readErr)
			assert.Equal(t, content, string(data))
		})
	}
}

func TestDownloadFileWithContextLogsBadStatus(t *testing.T) {
	var logs bytes.Buffer
	server := startServer(t, respondWith(t, "", http.StatusNotFound, "", `{"error":"missing"}`))

	client := newLoggingClient(&logs, "")
	tempFile := filepath.Join(t.TempDir(), "test_download_error_with_logs.tmp")

	err := client.DownloadFileWithContext(RequestLogContext{
		Track: TrackLogContext{
			ID:    "123",
			Title: "Test Track",
			URL:   "https://music.yandex.ru/track/123",
		},
		Stage:     "download_file",
		Operation: "download_mp3",
	}, server.URL, tempFile)

	assert.Error(t, err)
	assert.Contains(t, logs.String(), "download request finished with bad status")
	assert.Contains(t, logs.String(), "status_code=404")
	assert.Contains(t, logs.String(), "track_url=https://music.yandex.ru/track/123")
}

func TestDownloadFileCancelRemovesTempFile(t *testing.T) {
	serverStarted := make(chan struct{})
	server := startServer(t, serveHangingStream(serverStarted))

	client := NewHttpClient()
	targetFile := filepath.Join(t.TempDir(), "track.mp3")

	errCh := make(chan error, 1)
	go func() {
		errCh <- client.DownloadFileWithContext(RequestLogContext{}, server.URL, targetFile)
	}()

	<-serverStarted
	client.Cancel()

	err := <-errCh
	assert.Error(t, err)
	_, statErr := os.Stat(targetFile)
	assert.True(t, os.IsNotExist(statErr))

	tempFiles, globErr := filepath.Glob(targetFile + ".*.part")
	assert.NoError(t, globErr)
	assert.Empty(t, tempFiles)
}

func TestDownloadFileWithConfiguredTimeout(t *testing.T) {
	server := startServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}

		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(" content"))
	})

	client := NewHttpClient()
	client.SetDownloadTimeout(50 * time.Millisecond)
	targetFile := filepath.Join(t.TempDir(), "track.mp3")

	err := client.DownloadFileWithContext(RequestLogContext{}, server.URL, targetFile)

	assert.Error(t, err)
	assert.ErrorContains(t, err, "context deadline exceeded")

	_, statErr := os.Stat(targetFile)
	assert.True(t, os.IsNotExist(statErr))
}

func TestDownloadFileDoesNotUseRequestTimeout(t *testing.T) {
	server := startServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		time.Sleep(75 * time.Millisecond)
		_, _ = w.Write([]byte("full content"))
	})

	client := NewHttpClient()
	client.requestTimeout = 25 * time.Millisecond
	targetFile := filepath.Join(t.TempDir(), "track.mp3")

	err := client.DownloadFileWithContext(RequestLogContext{}, server.URL, targetFile)

	assert.NoError(t, err)

	data, readErr := os.ReadFile(targetFile)
	assert.NoError(t, readErr)
	assert.Equal(t, "full content", string(data))
}

func TestDownloadFileWithContextRedactsSignedURL(t *testing.T) {
	var logs bytes.Buffer
	server := startServer(t, respondWith(t, "", 0, "", "ok"))

	client := newLoggingClient(&logs, "")
	tempFile := filepath.Join(t.TempDir(), "test_download_url_redaction.tmp")

	signedURL := server.URL + "/get-mp3/signed-part/ts-value/path/to/file.mp3?token=secret"
	err := client.DownloadFileWithContext(RequestLogContext{}, signedURL, tempFile)

	assert.NoError(t, err)
	assert.Contains(t, logs.String(), "url="+SanitizeURL(signedURL))
	assert.NotContains(t, logs.String(), "token=secret")
	assert.NotContains(t, logs.String(), "/signed-part/ts-value/path/to/file.mp3")
}

func TestGetKeepsStatusForJSONAPIErrors(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := startServer(t, respondWith(t, "", status, "application/json", `{"error":{"name":"temporary-error","message":"Try again later"}}`))

			_, err := NewHttpClient().Get(server.URL)

			require.Error(t, err)
			assert.True(t, IsRetryableHTTPError(err))
			assert.EqualError(t, err, "Try again later")
			var httpErr *HTTPStatusError
			require.ErrorAs(t, err, &httpErr)
			assert.Equal(t, status, httpErr.StatusCode)
			var apiErr *model.ErrorResponse
			require.ErrorAs(t, err, &apiErr)
			assert.Equal(t, "temporary-error", apiErr.APIError.Name)
		})
	}
}

func TestGetDoesNotRetryJSONClientErrors(t *testing.T) {
	server := startServer(t, respondWith(t, "", http.StatusNotFound, "application/json", `{"error":{"name":"not-found","message":"Album not found"}}`))

	_, err := NewHttpClient().Get(server.URL)

	require.Error(t, err)
	assert.False(t, IsRetryableHTTPError(err))
	assert.EqualError(t, err, "Album not found")
}

func TestHTTPStatusErrorEscapesTerminalControlSequences(t *testing.T) {
	server := startServer(t, respondWith(t, "", http.StatusTooManyRequests, "text/plain", "Captcha required \x1b[2J\x1b[HInjected screen"))

	_, err := NewHttpClient().Get(server.URL)

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "\x1b")
	assert.Equal(t, `HTTP 429: Captcha required \x1b[2J\x1b[HInjected screen`, err.Error())
}

func TestHTTPStatusErrorEscapesControlSequencesInAPIErrors(t *testing.T) {
	err := &HTTPStatusError{
		StatusCode: http.StatusServiceUnavailable,
		APIError: &model.ErrorResponse{APIError: struct {
			Name    string `json:"name"`
			Message string `json:"message"`
		}{Name: "unavailable", Message: "Down\x1b[31m for\nmaintenance"}},
	}

	assert.Equal(t, `Down\x1b[31m for maintenance`, err.Error())
}

func TestHTTPStatusErrorKeepsOrdinaryMessagesReadable(t *testing.T) {
	err := newHTTPStatusError(http.StatusBadGateway, []byte("  Bad gateway: upstream is down  "))

	assert.Equal(t, "HTTP 502: Bad gateway: upstream is down", err.Error())
}

func TestPrivateFormDoesNotForwardOrEchoData(t *testing.T) {
	var logs bytes.Buffer
	client := newLoggingClient(&logs, "TOKEN")
	defer client.Cancel()
	server := startServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "https://cdn.api.music.yandex.net/leak", http.StatusTemporaryRedirect)
		case "/error":
			http.Error(w, "OAuth TOKEN track-ids=PRIVATE", http.StatusTooManyRequests)
		default:
			t.Error("unexpected private request")
		}
	})
	client.SetTransport(&hostRewriteTransport{targetHost: server.Listener.Addr().String()})
	for _, endpoint := range []string{
		"https://api.music.yandex.net/redirect",
		"https://api.music.yandex.net/error",
		"http://api.music.yandex.net",
		"https://api.music.yandex.net:8443",
		"https://cdn.api.music.yandex.net",
	} {
		_, err := client.PostAPIForm(endpoint, map[string][]string{"track-ids": {"PRIVATE"}})
		require.Error(t, err)
		if strings.HasSuffix(endpoint, "/error") {
			require.True(t, IsRetryableHTTPError(err))
		}
		require.NotContains(t, err.Error()+logs.String(), "PRIVATE")
		require.NotContains(t, err.Error()+logs.String(), "TOKEN")
	}
}

func TestProviderErrorDoesNotEchoPayload(t *testing.T) {
	for _, body := range []string{
		`{"detail":"OAuth TOKEN_FIXTURE"}`,
		`{"error":{"name":"temporary-error","message":"TOKEN_FIXTURE"}}`,
		`{"result":{"name":"TOKEN_FIXTURE","message":"Try again later"}}`,
		"private TOKEN_FIXTURE",
	} {
		server := startServer(t, respondWith(t, "", 429, "", body))
		const apiURL = "https://api.music.yandex.net/test"
		for _, tc := range []struct{ target, token string }{
			{apiURL, ""},
			{apiURL, "TOKEN_FIXTURE"},
			{"https://cdn.invalid/file", "TOKEN_FIXTURE"},
		} {
			var logs bytes.Buffer
			client := newLoggingClient(&logs, tc.token)
			client.SetTransport(&hostRewriteTransport{targetHost: server.Listener.Addr().String()})
			_, err := client.Get(tc.target)
			client.Cancel()
			require.True(t, IsRetryableHTTPError(err))
			assert.NotContains(t, err.Error()+logs.String(), "TOKEN_FIXTURE")
			var provider *model.ErrorResponse
			if errors.As(err, &provider) {
				assert.NotContains(t, provider.APIError.Name+provider.ResultError.Name+provider.Error(), "TOKEN_FIXTURE")
			}
		}
	}
}

type redirectToAPITransport struct{}

func (redirectToAPITransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/redirect" {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://api.music.yandex.net/final"}}, Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
}

func TestUnauthorizedRequiresOAuthOnFinalRequest(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = redirectToAPITransport{}
	for _, host := range []string{"cdn.invalid", "api.music.yandex.net"} {
		client := NewHttpClient()
		client.SetToken("TOKEN")
		_, err := client.Get("https://" + host + "/redirect")
		client.Cancel()
		require.ErrorContains(t, err, "HTTP 401")
		assert.Equal(t, host == "api.music.yandex.net", client.APIUnauthorized())
	}
}

func TestTransportErrorsDoNotEchoToken(t *testing.T) {
	for _, body := range []bool{false, true} {
		var logs bytes.Buffer
		client := newLoggingClient(&logs, "TOKEN_FIXTURE")
		client.SetTransport(failingGetTransport{body: body, err: errors.New("unexpected TOKEN_FIXTURE")})
		_, err := client.Get("https://api.music.yandex.net/test")
		client.Cancel()
		require.Error(t, err)
		assert.NotContains(t, err.Error()+logs.String(), "TOKEN_FIXTURE")
	}
}
