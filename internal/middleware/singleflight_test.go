package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleFlight_DeduplicatesConcurrentGET(t *testing.T) {
	var callCount atomic.Int64

	sf := NewSingleFlight()
	handler := sf.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		// Simulate some work
		time.Sleep(50 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"material_id":"mp-149"}`))
	}))

	// Fire 20 concurrent identical GET requests
	var wg sync.WaitGroup
	responses := make([]*httptest.ResponseRecorder, 20)

	for i := 0; i < 20; i++ {
		wg.Add(1)
		responses[i] = httptest.NewRecorder()
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest("GET", "/api/material/mp-149", nil)
			handler.ServeHTTP(responses[idx], req)
		}(i)
	}
	wg.Wait()

	// Handler should have been called exactly once
	count := callCount.Load()
	if count != 1 {
		t.Errorf("handler called %d times, want 1 (singleflight failed to dedup)", count)
	}

	// All responses should be identical
	for i, rec := range responses {
		if rec.Code != http.StatusOK {
			t.Errorf("response %d: got status %d, want 200", i, rec.Code)
		}
		body := rec.Body.String()
		if body != `{"material_id":"mp-149"}` {
			t.Errorf("response %d: unexpected body %q", i, body)
		}
	}
}

func TestSingleFlight_DifferentPathsAreIndependent(t *testing.T) {
	var callCount atomic.Int64

	sf := NewSingleFlight()
	handler := sf.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte(r.URL.Path))
	}))

	var wg sync.WaitGroup
	for _, path := range []string{"/api/material/mp-149", "/api/material/mp-150", "/api/material/mp-151"} {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			req := httptest.NewRequest("GET", p, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
		}(path)
	}
	wg.Wait()

	// Three different paths → three handler invocations
	count := callCount.Load()
	if count != 3 {
		t.Errorf("handler called %d times, want 3 (different paths should not dedup)", count)
	}
}

func TestSingleFlight_DeduplicatesConcurrentPOST(t *testing.T) {
	var callCount atomic.Int64

	sf := NewSingleFlight()
	handler := sf.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		body, _ := io.ReadAll(r.Body)
		time.Sleep(50 * time.Millisecond)
		w.Write(body)
	}))

	bodyStr := `{"formula":"LiCoO2"}`

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/search", strings.NewReader(bodyStr))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
		}()
	}
	wg.Wait()

	count := callCount.Load()
	if count != 1 {
		t.Errorf("handler called %d times, want 1 (POST singleflight failed)", count)
	}
}

func TestSingleFlight_DifferentBodiesAreIndependent(t *testing.T) {
	var callCount atomic.Int64

	sf := NewSingleFlight()
	handler := sf.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))

	bodies := []string{
		`{"formula":"Si"}`,
		`{"formula":"Fe2O3"}`,
		`{"formula":"LiCoO2"}`,
	}

	var wg sync.WaitGroup
	for _, body := range bodies {
		wg.Add(1)
		go func(b string) {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/search", strings.NewReader(b))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
		}(body)
	}
	wg.Wait()

	count := callCount.Load()
	if count != 3 {
		t.Errorf("handler called %d times, want 3 (different POST bodies should not dedup)", count)
	}
}

func TestSingleFlight_SequentialRequestsBothExecute(t *testing.T) {
	var callCount atomic.Int64

	sf := NewSingleFlight()
	handler := sf.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		w.WriteHeader(http.StatusOK)
	}))

	// First request completes
	req := httptest.NewRequest("GET", "/api/material/mp-149", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Second request (after first completes) should also execute
	req = httptest.NewRequest("GET", "/api/material/mp-149", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	count := callCount.Load()
	if count != 2 {
		t.Errorf("handler called %d times, want 2 (sequential requests should both execute)", count)
	}
}

func TestSingleFlight_PreservesStatusAndHeaders(t *testing.T) {
	sf := NewSingleFlight()
	handler := sf.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		w.Header().Set("X-Custom", "test-value")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"ok":true}`))
	}))

	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, 5)
	for i := 0; i < 5; i++ {
		recs[i] = httptest.NewRecorder()
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest("GET", "/test", nil)
			handler.ServeHTTP(recs[idx], req)
		}(i)
	}
	wg.Wait()

	for i, rec := range recs {
		if rec.Code != http.StatusCreated {
			t.Errorf("response %d: got status %d, want 201", i, rec.Code)
		}
		if got := rec.Header().Get("X-Custom"); got != "test-value" {
			t.Errorf("response %d: X-Custom = %q, want test-value", i, got)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/json" {
			t.Errorf("response %d: Content-Type = %q, want application/json", i, got)
		}
	}
}
