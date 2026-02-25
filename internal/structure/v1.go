package structure

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"io"
)

// V1Codec stores structures as zlib-compressed stripped JSON.
//
// Storage format: zlib({"l":[[...]],"s":[["Si",0.0,0.0,0.0,1.0],...]})
//   - "l" = lattice 3x3 matrix (unchanged from pymatgen)
//   - "s" = sites, each: [element, frac_a, frac_b, frac_c, occupancy]
type V1Codec struct{}

func (V1Codec) Version() byte { return 1 }

// --- Encode: full pymatgen JSON → zlib(stripped) ---

// pymatgenStructure is the subset of pymatgen's Structure JSON we parse.
type pymatgenStructure struct {
	Lattice json.RawMessage `json:"lattice"`
	Sites   []pymatgenSite  `json:"sites"`
}

type pymatgenSite struct {
	Species []pymatgenSpecies `json:"species"`
	ABC     [3]float64        `json:"abc"`
}

type pymatgenSpecies struct {
	Element string  `json:"element"`
	Occu    float64 `json:"occu"`
}

// strippedStructure is the compact on-disk format.
type strippedStructure struct {
	L json.RawMessage `json:"l"`
	S [][]any         `json:"s"` // [element, a, b, c, occu]
}

func (V1Codec) Encode(fullJSON []byte) ([]byte, error) {
	var full pymatgenStructure
	if err := json.Unmarshal(fullJSON, &full); err != nil {
		return nil, fmt.Errorf("v1 encode: parse pymatgen JSON: %w", err)
	}

	stripped := strippedStructure{
		L: full.Lattice,
		S: make([][]any, len(full.Sites)),
	}
	for i, site := range full.Sites {
		if len(site.Species) == 0 {
			return nil, fmt.Errorf("v1 encode: site %d has no species", i)
		}
		sp := site.Species[0]
		occu := sp.Occu
		if occu == 0 {
			occu = 1.0
		}
		stripped.S[i] = []any{sp.Element, site.ABC[0], site.ABC[1], site.ABC[2], occu}
	}

	jb, err := json.Marshal(stripped)
	if err != nil {
		return nil, fmt.Errorf("v1 encode: marshal stripped: %w", err)
	}

	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, 6)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(jb); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// --- Decode: zlib(stripped) → full pymatgen JSON ---

func (V1Codec) Decode(payload []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("v1 decode: zlib open: %w", err)
	}
	defer r.Close()

	stripped, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("v1 decode: zlib read: %w", err)
	}

	// Parse stripped format.
	var s struct {
		L json.RawMessage `json:"l"`
		S [][]json.RawMessage `json:"s"`
	}
	if err := json.Unmarshal(stripped, &s); err != nil {
		return nil, fmt.Errorf("v1 decode: parse stripped: %w", err)
	}

	// Rebuild full pymatgen JSON.
	sites := make([]map[string]any, len(s.S))
	for i, arr := range s.S {
		if len(arr) < 4 {
			return nil, fmt.Errorf("v1 decode: site %d has %d fields, need >=4", i, len(arr))
		}

		var element string
		if err := json.Unmarshal(arr[0], &element); err != nil {
			return nil, fmt.Errorf("v1 decode: site %d element: %w", i, err)
		}

		var a, b, c float64
		if err := json.Unmarshal(arr[1], &a); err != nil {
			return nil, fmt.Errorf("v1 decode: site %d frac_a: %w", i, err)
		}
		if err := json.Unmarshal(arr[2], &b); err != nil {
			return nil, fmt.Errorf("v1 decode: site %d frac_b: %w", i, err)
		}
		if err := json.Unmarshal(arr[3], &c); err != nil {
			return nil, fmt.Errorf("v1 decode: site %d frac_c: %w", i, err)
		}

		occu := 1.0
		if len(arr) >= 5 {
			if err := json.Unmarshal(arr[4], &occu); err != nil {
				return nil, fmt.Errorf("v1 decode: site %d occu: %w", i, err)
			}
		}

		sites[i] = map[string]any{
			"species": []map[string]any{
				{"element": element, "occu": occu},
			},
			"abc": [3]float64{a, b, c},
		}
	}

	full := map[string]any{
		"lattice": s.L,
		"sites":   sites,
	}

	result, err := json.Marshal(full)
	if err != nil {
		return nil, fmt.Errorf("v1 decode: marshal full: %w", err)
	}
	return result, nil
}
