package middleware

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"golang.org/x/sync/singleflight"
)

// SingleFlight deduplicates concurrent identical requests.
type SingleFlight struct {
	group singleflight.Group
}

// NewSingleFlight creates a new singleflight middleware.
func NewSingleFlight() *SingleFlight {
	return &SingleFlight{}
}

// capturedResponse holds a serialized HTTP response for replay.
type capturedResponse struct {
	status  int
	headers http.Header
	body    []byte
}

// Middleware returns an HTTP middleware that deduplicates concurrent identical requests.
func (sf *SingleFlight) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := requestKey(r)

		val, err, _ := sf.group.Do(key, func() (any, error) {
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			result := rec.Result()
			body, _ := io.ReadAll(result.Body)
			result.Body.Close()
			return &capturedResponse{
				status:  result.StatusCode,
				headers: rec.Header().Clone(),
				body:    body,
			}, nil
		})

		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		resp := val.(*capturedResponse)
		for k, vals := range resp.headers {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.status)
		w.Write(resp.body)
	})
}

// requestKey computes a dedup key from the request.
// GET: method + path + query. POST: method + path + SHA256(body).
func requestKey(r *http.Request) string {
	if r.Method == http.MethodGet || r.Body == nil {
		return r.Method + ":" + r.URL.Path + "?" + r.URL.RawQuery
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return r.Method + ":" + r.URL.Path + ":err"
	}
	// Replace body so handler can still read it
	r.Body = io.NopCloser(bytes.NewReader(body))

	hash := sha256.Sum256(body)
	return fmt.Sprintf("%s:%s:%x", r.Method, r.URL.Path, hash[:8])
}
