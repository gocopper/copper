package chttp_test

import (
	"github.com/gocopper/copper/cmetrics"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gocopper/copper/chttp"
	"github.com/gocopper/copper/chttp/chttptest"
	"github.com/gocopper/copper/clogger"
	"github.com/stretchr/testify/assert"
)

func TestNewRequestLoggerMiddleware(t *testing.T) {
	t.Parallel()

	var (
		logs    = make([]clogger.RecordedLog, 0)
		logger  = clogger.NewRecorder(&logs)
		metrics = cmetrics.NewNoopMetrics()
		router  = chttptest.NewRouter([]chttp.Route{
			{
				Middlewares: []chttp.Middleware{
					chttp.NewRequestLoggerMiddleware(metrics, logger),
				},
				Path:    "/test",
				Methods: []string{http.MethodGet},
				Handler: func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(201)

					_, err := w.Write([]byte("OK"))
					assert.NoError(t, err)
				},
			},
		})
		handler = chttp.NewHandler(chttp.NewHandlerParams{
			Routers:           []chttp.Router{router},
			GlobalMiddlewares: nil,
			Logger:            clogger.NewNoop(),
		})
	)

	server := httptest.NewServer(handler)
	defer server.Close()

	resp, err := http.Get(server.URL + "/test") //nolint:noctx
	assert.NoError(t, err)

	body, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.NoError(t, resp.Body.Close())

	assert.Equal(t, "OK", string(body))
	assert.Equal(t, clogger.LevelInfo, logs[0].Level)
	assert.Equal(t, "GET /test 201", logs[0].Msg)
}

func TestRequestLoggerMiddleware_Flush(t *testing.T) {
	t.Parallel()

	var (
		logs    = make([]clogger.RecordedLog, 0)
		logger  = clogger.NewRecorder(&logs)
		metrics = cmetrics.NewNoopMetrics()
		router  = chttptest.NewRouter([]chttp.Route{
			{
				Middlewares: []chttp.Middleware{
					chttp.NewRequestLoggerMiddleware(metrics, logger),
				},
				Path:    "/stream",
				Methods: []string{http.MethodGet},
				Handler: func(w http.ResponseWriter, r *http.Request) {
					_, err := w.Write([]byte("chunk"))
					assert.NoError(t, err)

					assert.NoError(t, http.NewResponseController(w).Flush())
				},
			},
		})
		handler = chttp.NewHandler(chttp.NewHandlerParams{
			Routers:           []chttp.Router{router},
			GlobalMiddlewares: nil,
			Logger:            clogger.NewNoop(),
		})
	)

	server := httptest.NewServer(handler)
	defer server.Close()

	resp, err := http.Get(server.URL + "/stream") //nolint:noctx
	assert.NoError(t, err)

	body, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.NoError(t, resp.Body.Close())

	assert.Equal(t, "chunk", string(body))
	assert.Equal(t, "GET /stream 200", logs[0].Msg)
}
