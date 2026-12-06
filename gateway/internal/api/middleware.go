package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

func Logging(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			defer func() {
				logger.Info("HTTP request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(started))
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func WithRequestTimeout(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			if ctx.Err() != nil {
				writeRequestTimeout(w)
				return
			}
			if r.Body != nil && r.Body != http.NoBody {
				// A socket read does not observe a canceled context on its own.
				controller := http.NewResponseController(w)
				readStopped := make(chan struct{})
				stop := context.AfterFunc(ctx, func() {
					_ = controller.SetReadDeadline(time.Now())
					close(readStopped)
				})
				defer func() {
					if !stop() {
						<-readStopped
					}
				}()
			}
			response := &timeoutWriter{ResponseWriter: w, ctx: ctx}
			next.ServeHTTP(response, r.WithContext(ctx))
			if !response.started && ctx.Err() != nil {
				response.WriteHeader(http.StatusGatewayTimeout)
			}
		})
	}
}

// Gateway handlers produce a single response. The first write decides its
// status, while all writes stay in the handler goroutine.
type timeoutWriter struct {
	http.ResponseWriter
	ctx      context.Context
	started  bool
	timedOut bool
}

func (w *timeoutWriter) WriteHeader(status int) {
	if w.started {
		return
	}
	w.started = true
	if w.ctx.Err() != nil {
		w.timedOut = true
		w.Header().Del("Content-Length")
		w.Header().Del("Allow")
		writeRequestTimeout(w.ResponseWriter)
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *timeoutWriter) Write(body []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.timedOut {
		return 0, http.ErrHandlerTimeout
	}
	return w.ResponseWriter.Write(body)
}

func writeRequestTimeout(w http.ResponseWriter) {
	writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "request canceled or timed out"})
}
