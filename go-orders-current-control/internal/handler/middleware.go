package handler

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync/atomic"
	"time"
)

var requestCounter atomic.Uint64

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func requestLoggingMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			id := fmt.Sprintf("%d-%d", start.UnixNano(), requestCounter.Add(1))
			w.Header().Set("X-Request-ID", id)
			wrapped := &statusWriter{ResponseWriter: w}
			defer func() {
				status := wrapped.status
				if status == 0 {
					status = http.StatusOK
				}
				logger.Info("request", "method", r.Method, "path", r.URL.Path, "status", status, "duration", time.Since(start), "request_id", id)
			}()
			next.ServeHTTP(wrapped, r)
		})
	}
}

func recoveryMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrapped, ok := w.(*statusWriter)
			if !ok {
				wrapped = &statusWriter{ResponseWriter: w}
			}
			defer func() {
				if recovered := recover(); recovered != nil {
					if recovered == http.ErrAbortHandler {
						panic(recovered)
					}
					id := wrapped.Header().Get("X-Request-ID")
					logger.Error("panic recovered", "panic", recovered, "request_id", id, "stack", string(debug.Stack()))
					if wrapped.status != 0 {
						panic(http.ErrAbortHandler)
					}
					clear(wrapped.Header())
					if id != "" {
						wrapped.Header().Set("X-Request-ID", id)
					}
					writeJSON(wrapped, http.StatusInternalServerError, errorResponse{Error: "internal server error", Code: "INTERNAL_ERROR"})
				}
			}()
			next.ServeHTTP(wrapped, r)
		})
	}
}
