package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/scalarity/materials-db/internal/cache"
	"github.com/scalarity/materials-db/internal/db"
	"github.com/scalarity/materials-db/internal/model"
	"github.com/scalarity/materials-db/internal/structure"
)

const maxLimit = 50

// Handler holds all HTTP handler dependencies.
type Handler struct {
	pool              *db.Pool
	cache             *cache.LRU
	tmpl              *template.Template
	structureRegistry *structure.Registry
}

// New creates a Handler with the given pool, cache, and template directory.
func New(pool *db.Pool, c *cache.LRU, templateDir string) (*Handler, error) {
	tmpl, err := template.ParseGlob(filepath.Join(templateDir, "*.html"))
	if err != nil {
		return nil, err
	}
	return &Handler{
		pool:              pool,
		cache:             c,
		tmpl:              tmpl,
		structureRegistry: structure.DefaultRegistry(),
	}, nil
}

// Index renders the HTML search form.
func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "index.html", nil); err != nil {
		log.Printf("template error: %v", err)
	}
}

// GetMaterial handles GET /api/material/{id}.
func (h *Handler) GetMaterial(w http.ResponseWriter, r *http.Request) {
	materialID := r.PathValue("id")
	if materialID == "" {
		writeJSON(w, http.StatusBadRequest, model.ErrorResponse{Error: "missing material_id"})
		return
	}

	includeStructure := r.URL.Query().Get("include") == "structure"
	cacheKey := "material:" + materialID
	if includeStructure {
		cacheKey += ":struct"
	}

	if data := h.cache.Get(cacheKey); data != nil {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Cache", "HIT")
		w.Write(data)
		return
	}

	conn := h.pool.Get()
	defer h.pool.Put(conn)
	q := db.New(conn)

	mat, err := q.GetMaterial(r.Context(), materialID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, model.ErrorResponse{Error: "material not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "database error"})
		return
	}

	tasks, err := q.GetMaterialTasks(r.Context(), materialID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "database error"})
		return
	}

	resp := h.materialToResponse(mat, tasks, includeStructure)
	h.writeJSONCached(w, cacheKey, resp)
}

// parseCursor converts the cursor string to an int64 ID. Empty string → 0.
func parseCursor(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}

// searchCacheKey builds a deterministic cache key from the search request.
func searchCacheKey(req model.SearchRequest) string {
	b, err := json.Marshal(req)
	if err != nil {
		log.Printf("searchCacheKey marshal error: %v, req: %+v", err, req)
		return fmt.Sprintf("search:%+v", req)
	}
	return "search:" + string(b)
}

// Search handles POST /api/search.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	var req model.SearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.ErrorResponse{Error: "invalid JSON body"})
		return
	}

	if req.Limit <= 0 || req.Limit > maxLimit {
		req.Limit = 20
	}

	cursor, err := parseCursor(req.Cursor)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, model.ErrorResponse{Error: "invalid cursor"})
		return
	}

	// Check cache
	cacheKey := searchCacheKey(req)
	if data := h.cache.Get(cacheKey); data != nil {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Cache", "HIT")
		w.Write(data)
		return
	}

	// Fetch limit+1 to detect if there's a next page
	fetchLimit := int64(req.Limit + 1)

	conn := h.pool.Get()
	defer h.pool.Put(conn)
	q := db.New(conn)

	var materials []db.Material

	switch {
	case len(req.Elements) > 0:
		materials, err = h.searchByElements(r, conn, req, cursor, fetchLimit)
	case len(req.ChemicalSystem) > 0:
		materials, err = h.searchByChemicalSystem(r, conn, req, cursor, fetchLimit)
	case req.Formula != "" && req.BandgapMin != nil && req.BandgapMax != nil:
		pattern := req.Formula + "%"
		materials, err = q.SearchByBandgapAndFormula(r.Context(), db.SearchByBandgapAndFormulaParams{
			Bandgap:   req.BandgapMin,
			Bandgap_2: req.BandgapMax,
			Formula:   pattern,
			ID:        cursor,
			Limit:     fetchLimit,
		})
	case req.BandgapMin != nil && req.BandgapMax != nil:
		materials, err = q.SearchByBandgapRange(r.Context(), db.SearchByBandgapRangeParams{
			Bandgap:   req.BandgapMin,
			Bandgap_2: req.BandgapMax,
			ID:        cursor,
			Limit:     fetchLimit,
		})
	case req.Formula != "":
		materials, err = q.SearchByFormulaExact(r.Context(), db.SearchByFormulaExactParams{
			Formula: req.Formula,
			ID:      cursor,
			Limit:   fetchLimit,
		})
		if err == nil && len(materials) == 0 {
			materials, err = q.SearchByFormulaPrefix(r.Context(), db.SearchByFormulaPrefixParams{
				Formula: req.Formula + "%",
				ID:      cursor,
				Limit:   fetchLimit,
			})
		}
	default:
		writeJSON(w, http.StatusBadRequest, model.ErrorResponse{Error: "provide formula, elements, chemical_system, or bandgap range"})
		return
	}

	if err != nil {
		log.Printf("search error: %v", err)
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "database error"})
		return
	}

	// Determine next cursor: if we got limit+1 rows, there's more
	var nextCursor string
	if len(materials) > req.Limit {
		materials = materials[:req.Limit]
		nextCursor = fmt.Sprintf("%d", materials[req.Limit-1].ID)
	}

	results := make([]model.MaterialResponse, 0, len(materials))
	for _, m := range materials {
		results = append(results, h.materialToResponse(m, nil, false))
	}

	resp := model.SearchResponse{
		Results:    results,
		Count:      len(results),
		Limit:      req.Limit,
		NextCursor: nextCursor,
	}

	h.writeJSONCached(w, cacheKey, resp)
}

// Stats handles GET /api/stats.
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	cacheKey := "stats"
	if data := h.cache.Get(cacheKey); data != nil {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Cache", "HIT")
		w.Write(data)
		return
	}

	conn := h.pool.Get()
	defer h.pool.Put(conn)
	q := db.New(conn)

	matCount, err := q.CountMaterials(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "database error"})
		return
	}
	taskCount, err := q.CountTasks(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "database error"})
		return
	}
	ranges, err := q.GetPropertyRanges(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "database error"})
		return
	}

	resp := model.StatsResponse{
		MaterialCount: matCount,
		TaskCount:     taskCount,
		MinEnergy:     &ranges.MinEnergy,
		MaxEnergy:     &ranges.MaxEnergy,
		MinBandgap:    &ranges.MinBandgap,
		MaxBandgap:    &ranges.MaxBandgap,
	}

	h.writeJSONCached(w, cacheKey, resp)
}

// Health handles GET /health.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

// --- FTS5 raw queries (not supported by sqlc) ---

func (h *Handler) searchByElements(r *http.Request, conn *sql.DB, req model.SearchRequest, cursor, limit int64) ([]db.Material, error) {
	match := strings.Join(req.Elements, " AND ")
	query := `SELECT m.id, m.material_id, m.best_task_id, m.formula, m.nsites,
		m.structure_json, m.energy_per_atom, m.bandgap, m.max_force,
		m.hydrostatic_pressure, m.total_magmom, m.elements, m.element_count
		FROM materials_fts f JOIN materials m ON f.rowid = m.id
		WHERE f.elements MATCH ? AND m.id > ?
		ORDER BY m.id LIMIT ?`

	rows, err := conn.QueryContext(r.Context(), query, match, cursor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMaterials(rows)
}

func (h *Handler) searchByChemicalSystem(r *http.Request, conn *sql.DB, req model.SearchRequest, cursor, limit int64) ([]db.Material, error) {
	match := strings.Join(req.ChemicalSystem, " OR ")
	maxElements := len(req.ChemicalSystem)

	query := `SELECT m.id, m.material_id, m.best_task_id, m.formula, m.nsites,
		m.structure_json, m.energy_per_atom, m.bandgap, m.max_force,
		m.hydrostatic_pressure, m.total_magmom, m.elements, m.element_count
		FROM materials_fts f JOIN materials m ON f.rowid = m.id
		WHERE f.elements MATCH ? AND m.element_count <= ? AND m.id > ?
		ORDER BY m.id LIMIT 500`

	rows, err := conn.QueryContext(r.Context(), query, match, maxElements, cursor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates, err := scanMaterials(rows)
	if err != nil {
		return nil, err
	}

	systemSet := make(map[string]struct{}, len(req.ChemicalSystem))
	for _, el := range req.ChemicalSystem {
		systemSet[el] = struct{}{}
	}

	var filtered []db.Material
	for _, m := range candidates {
		if isSubset(m.Elements, systemSet) {
			filtered = append(filtered, m)
			if int64(len(filtered)) >= limit {
				break
			}
		}
	}

	return filtered, nil
}

func isSubset(elementsStr string, system map[string]struct{}) bool {
	for _, el := range strings.Fields(elementsStr) {
		if _, ok := system[el]; !ok {
			return false
		}
	}
	return true
}

func scanMaterials(rows *sql.Rows) ([]db.Material, error) {
	var materials []db.Material
	for rows.Next() {
		var m db.Material
		if err := rows.Scan(
			&m.ID, &m.MaterialID, &m.BestTaskID, &m.Formula, &m.Nsites,
			&m.StructureJson, &m.EnergyPerAtom, &m.Bandgap, &m.MaxForce,
			&m.HydrostaticPressure, &m.TotalMagmom, &m.Elements, &m.ElementCount,
		); err != nil {
			return nil, err
		}
		materials = append(materials, m)
	}
	return materials, rows.Err()
}

// --- Conversion helpers ---

func (h *Handler) materialToResponse(m db.Material, tasks []db.MaterialTask, includeStructure bool) model.MaterialResponse {
	resp := model.MaterialResponse{
		MaterialID:          m.MaterialID,
		BestTaskID:          m.BestTaskID,
		Formula:             m.Formula,
		NSites:              m.Nsites,
		EnergyPerAtom:       m.EnergyPerAtom,
		Bandgap:             m.Bandgap,
		MaxForce:            m.MaxForce,
		HydrostaticPressure: m.HydrostaticPressure,
		TotalMagmom:         m.TotalMagmom,
		Elements:            m.Elements,
		ElementCount:        m.ElementCount,
	}

	if includeStructure && len(m.StructureJson) > 0 {
		jsonBytes, err := h.structureRegistry.Decode(m.StructureJson)
		if err != nil {
			log.Printf("structure decode error for %s: %v", m.MaterialID, err)
		} else {
			resp.StructureJSON = json.RawMessage(jsonBytes)
		}
	}

	if len(tasks) > 0 {
		resp.Tasks = make([]model.TaskResponse, 0, len(tasks))
		for _, t := range tasks {
			resp.Tasks = append(resp.Tasks, model.TaskResponse{
				TaskID:              t.TaskID,
				MaterialID:          t.MaterialID,
				Formula:             t.Formula,
				NSites:              t.Nsites,
				EnergyPerAtom:       t.EnergyPerAtom,
				Bandgap:             t.Bandgap,
				MaxForce:            t.MaxForce,
				HydrostaticPressure: t.HydrostaticPressure,
				TotalMagmom:         t.TotalMagmom,
			})
		}
	}

	return resp
}

// writeJSON marshals v to JSON and writes it to w. Logs on marshal failure.
func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("json marshal error: %v", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"internal server error"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(data)
}

// writeJSONCached marshals v, writes it, and stores in cache. Logs on marshal failure.
func (h *Handler) writeJSONCached(w http.ResponseWriter, cacheKey string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("json marshal error: %v", err)
		writeJSON(w, http.StatusInternalServerError, model.ErrorResponse{Error: "internal server error"})
		return
	}
	h.cache.Set(cacheKey, data)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Cache", "MISS")
	w.Write(data)
}
