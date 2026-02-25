package model

// SearchRequest is the JSON body for POST /api/search.
type SearchRequest struct {
	Formula        string   `json:"formula,omitempty"`
	Elements       []string `json:"elements,omitempty"`
	ChemicalSystem []string `json:"chemical_system,omitempty"`
	BandgapMin     *float64 `json:"bandgap_min,omitempty"`
	BandgapMax     *float64 `json:"bandgap_max,omitempty"`
	Limit          int      `json:"limit,omitempty"`
	Cursor         string   `json:"cursor,omitempty"` // integer ID cursor for pagination
}

// MaterialResponse is the API response for a single material.
type MaterialResponse struct {
	MaterialID          string          `json:"material_id"`
	BestTaskID          string          `json:"best_task_id"`
	Formula             string          `json:"formula"`
	NSites              int64           `json:"nsites"`
	EnergyPerAtom       *float64        `json:"energy_per_atom,omitempty"`
	Bandgap             *float64        `json:"bandgap,omitempty"`
	MaxForce            *float64        `json:"max_force,omitempty"`
	HydrostaticPressure *float64        `json:"hydrostatic_pressure,omitempty"`
	TotalMagmom         *float64        `json:"total_magmom,omitempty"`
	Elements            string          `json:"elements"`
	ElementCount        int64           `json:"element_count"`
	StructureJSON       any             `json:"structure_json,omitempty"`
	Tasks               []TaskResponse  `json:"tasks,omitempty"`
}

// TaskResponse is a single task within a material response.
type TaskResponse struct {
	TaskID              string   `json:"task_id"`
	MaterialID          string   `json:"material_id"`
	Formula             string   `json:"formula"`
	NSites              int64    `json:"nsites"`
	EnergyPerAtom       *float64 `json:"energy_per_atom,omitempty"`
	Bandgap             *float64 `json:"bandgap,omitempty"`
	MaxForce            *float64 `json:"max_force,omitempty"`
	HydrostaticPressure *float64 `json:"hydrostatic_pressure,omitempty"`
	TotalMagmom         *float64 `json:"total_magmom,omitempty"`
}

// SearchResponse wraps a list of materials for search results.
type SearchResponse struct {
	Results    []MaterialResponse `json:"results"`
	Count      int                `json:"count"`
	Limit      int                `json:"limit"`
	NextCursor string             `json:"next_cursor,omitempty"`
}

// StatsResponse contains database statistics.
type StatsResponse struct {
	MaterialCount int64    `json:"material_count"`
	TaskCount     int64    `json:"task_count"`
	MinEnergy     *float64 `json:"min_energy,omitempty"`
	MaxEnergy     *float64 `json:"max_energy,omitempty"`
	MinBandgap    *float64 `json:"min_bandgap,omitempty"`
	MaxBandgap    *float64 `json:"max_bandgap,omitempty"`
}

// ErrorResponse is returned on error.
type ErrorResponse struct {
	Error string `json:"error"`
}
