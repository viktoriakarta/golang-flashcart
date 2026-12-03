package httpapi

import (
	"net/http"
	"time"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
	"github.com/viktoriakarta/golang-flashcart/internal/core/logger"
)

type responseStatus struct {
	http.ResponseWriter
	status int
}

func (w *responseStatus) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseStatus) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *responseStatus) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := shop.ID()
		if err != nil {
			respond(w, 500, map[string]string{"error": "internal error"})
			return
		}
		w.Header().Set("X-Request-ID", id)
		rw := &responseStatus{ResponseWriter: w}
		start := time.Now()
		defer func() {
			if v := recover(); v != nil {
				logger.Error("request panic", "request_id", id)
				if rw.status == 0 {
					respond(rw, 500, map[string]string{"error": "internal error"})
				}
			}
			status := rw.status
			if status == 0 {
				status = 200
			}
			logger.Info(
				"http request",
				"request_id",
				id,
				"method",
				r.Method,
				"route",
				r.Pattern,
				"status",
				status,
				"duration_ms",
				time.Since(start).Milliseconds(),
			)
		}()
		next.ServeHTTP(rw, r)
	})
}
