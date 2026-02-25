package handler_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scalarity/materials-db/internal/cache"
	"github.com/scalarity/materials-db/internal/handler"
	"github.com/scalarity/materials-db/internal/db"
)

// testServer creates a handler backed by the real SQLite DB.
// Set DB_PATH env or defaults to ../../materials.db.
func testServer(t *testing.T) *handler.Handler {
	t.Helper()
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		// Resolve relative to this test file → repo root
		dbPath = filepath.Join("..", "..", "materials.db")
	}
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		t.Skipf("DB not found at %s — set DB_PATH", dbPath)
	}

	pool, err := db.NewPool(dbPath, 0)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)

	lru, err := cache.New(100, 1*time.Hour, true) // cache disabled for test purity
	if err != nil {
		t.Fatalf("cache.New: %v", err)
	}

	templateDir := filepath.Join("..", "..", "web", "templates")
	h, err := handler.New(pool, lru, templateDir)
	if err != nil {
		t.Fatalf("handler.New: %v", err)
	}
	return h
}

// loadGolden reads a testdata JSON fixture.
func loadGolden(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("testdata", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return data
}

// normalizeJSON re-marshals JSON to remove formatting differences.
func normalizeJSON(t *testing.T, data []byte) []byte {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("normalizeJSON unmarshal: %v", err)
	}
	// Recursively normalize: float 1.0 and int 1 both become json number "1"
	// Go's json.Marshal writes float64(1.0) as "1" so this normalizes naturally.
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("normalizeJSON marshal: %v", err)
	}
	return out
}

// assertJSONEqual compares two JSON blobs structurally.
func assertJSONEqual(t *testing.T, label string, want, got []byte) {
	t.Helper()
	wn := normalizeJSON(t, want)
	gn := normalizeJSON(t, got)
	if string(wn) != string(gn) {
		// Find first difference for debugging
		ws, gs := string(wn), string(gn)
		diffPos := 0
		for diffPos < len(ws) && diffPos < len(gs) && ws[diffPos] == gs[diffPos] {
			diffPos++
		}
		start := diffPos - 40
		if start < 0 {
			start = 0
		}
		end := diffPos + 40
		if end > len(ws) {
			end = len(ws)
		}
		endG := diffPos + 40
		if endG > len(gs) {
			endG = len(gs)
		}
		t.Errorf("%s: JSON mismatch at byte %d\n  want[%d:%d]: ...%s...\n  got [%d:%d]: ...%s...",
			label, diffPos, start, end, ws[start:end], start, endG, gs[start:endG])
	}
}

// --- E2E Tests: golden fixture comparison ---

func TestE2E_GetMaterial_WithStructure(t *testing.T) {
	h := testServer(t)

	tests := []struct {
		materialID string
		golden     string
	}{
		{"mp-149", "get_mp149_structure.json"},
		{"mp-10000", "get_mp10000_structure.json"},
	}

	for _, tc := range tests {
		t.Run(tc.materialID, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/material/"+tc.materialID+"?include=structure", nil)
			req.SetPathValue("id", tc.materialID)
			w := httptest.NewRecorder()

			h.GetMaterial(w, req)

			resp := w.Result()
			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}

			body, _ := io.ReadAll(resp.Body)
			want := loadGolden(t, tc.golden)
			assertJSONEqual(t, tc.materialID, want, body)
		})
	}
}

func TestE2E_GetMaterial_NoStructure(t *testing.T) {
	h := testServer(t)

	req := httptest.NewRequest("GET", "/api/material/mp-1", nil)
	req.SetPathValue("id", "mp-1")
	w := httptest.NewRecorder()

	h.GetMaterial(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	body, _ := io.ReadAll(resp.Body)
	want := loadGolden(t, "get_mp1_no_structure.json")
	assertJSONEqual(t, "mp-1 no structure", want, body)
}

func TestE2E_Search_Formula(t *testing.T) {
	h := testServer(t)

	reqBody := `{"formula":"Si","limit":3}`
	req := httptest.NewRequest("POST", "/api/search", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	h.Search(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	body, _ := io.ReadAll(resp.Body)
	want := loadGolden(t, "search_formula_si.json")
	assertJSONEqual(t, "search formula Si", want, body)
}

func TestE2E_Search_Elements(t *testing.T) {
	h := testServer(t)

	reqBody := `{"elements":["Li","O"],"limit":3}`
	req := httptest.NewRequest("POST", "/api/search", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	h.Search(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	body, _ := io.ReadAll(resp.Body)
	want := loadGolden(t, "search_elements_li_o.json")
	assertJSONEqual(t, "search elements Li O", want, body)
}

func TestE2E_Search_Bandgap(t *testing.T) {
	h := testServer(t)

	reqBody := `{"bandgap_min":1.0,"bandgap_max":1.5,"limit":3}`
	req := httptest.NewRequest("POST", "/api/search", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	h.Search(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	body, _ := io.ReadAll(resp.Body)
	want := loadGolden(t, "search_bandgap.json")
	assertJSONEqual(t, "search bandgap 1.0-1.5", want, body)
}

func TestE2E_Stats(t *testing.T) {
	h := testServer(t)

	req := httptest.NewRequest("GET", "/api/stats", nil)
	w := httptest.NewRecorder()

	h.Stats(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	body, _ := io.ReadAll(resp.Body)
	want := loadGolden(t, "stats.json")
	assertJSONEqual(t, "stats", want, body)
}
