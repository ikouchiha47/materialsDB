package structure

import (
	"encoding/json"
	"testing"
)

// samplePymatgenJSON is a minimal but valid pymatgen Structure JSON.
const samplePymatgenJSON = `{
	"lattice": [[0.0,2.73,2.73],[2.73,0.0,2.73],[2.73,2.73,0.0]],
	"sites": [
		{"species":[{"element":"Si","occu":1.0}],"abc":[0.0,0.0,0.0]},
		{"species":[{"element":"Si","occu":1.0}],"abc":[0.25,0.25,0.25]}
	]
}`

func TestV1RoundTrip(t *testing.T) {
	reg := DefaultRegistry()

	encoded, err := reg.Encode([]byte(samplePymatgenJSON), 1)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	// Verify header.
	if encoded[0] != 0x53 {
		t.Errorf("magic byte: got 0x%02x, want 0x53", encoded[0])
	}
	if encoded[1] != 1 {
		t.Errorf("version byte: got %d, want 1", encoded[1])
	}
	if encoded[2] != 0x01 {
		t.Errorf("codec byte: got 0x%02x, want 0x01 (zlib)", encoded[2])
	}

	decoded, err := reg.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}

	// Parse both and compare structurally.
	var orig, result map[string]any
	json.Unmarshal([]byte(samplePymatgenJSON), &orig)
	json.Unmarshal(decoded, &result)

	// Verify lattice preserved.
	origLattice, _ := json.Marshal(orig["lattice"])
	resultLattice, _ := json.Marshal(result["lattice"])
	if string(origLattice) != string(resultLattice) {
		t.Errorf("lattice mismatch:\n  orig:   %s\n  result: %s", origLattice, resultLattice)
	}

	// Verify sites count and content.
	origSites := orig["sites"].([]any)
	resultSites := result["sites"].([]any)
	if len(origSites) != len(resultSites) {
		t.Fatalf("site count: got %d, want %d", len(resultSites), len(origSites))
	}

	for i, rs := range resultSites {
		site := rs.(map[string]any)
		species := site["species"].([]any)
		sp := species[0].(map[string]any)

		os := origSites[i].(map[string]any)
		origSpecies := os["species"].([]any)
		origSp := origSpecies[0].(map[string]any)

		if sp["element"] != origSp["element"] {
			t.Errorf("site %d element: got %v, want %v", i, sp["element"], origSp["element"])
		}
		if sp["occu"] != origSp["occu"] {
			t.Errorf("site %d occu: got %v, want %v", i, sp["occu"], origSp["occu"])
		}
	}
}

func TestLegacyDecodePassthrough(t *testing.T) {
	reg := DefaultRegistry()

	legacy := []byte(`{"lattice":[[1,0,0]],"sites":[]}`)
	decoded, err := reg.Decode(legacy)
	if err != nil {
		t.Fatalf("Decode legacy: %v", err)
	}
	if string(decoded) != string(legacy) {
		t.Errorf("legacy passthrough failed:\n  got:  %s\n  want: %s", decoded, legacy)
	}
}

func TestV1CompressionSmallerThanRaw(t *testing.T) {
	reg := DefaultRegistry()

	raw := []byte(samplePymatgenJSON)
	encoded, err := reg.Encode(raw, 1)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	if len(encoded) >= len(raw) {
		t.Errorf("v1 encoded (%d bytes) should be smaller than raw (%d bytes)", len(encoded), len(raw))
	}
}

func TestDecodeEmptyBlob(t *testing.T) {
	reg := DefaultRegistry()
	_, err := reg.Decode([]byte{})
	if err == nil {
		t.Error("expected error for empty blob")
	}
}

func TestDecodeUnknownVersion(t *testing.T) {
	reg := DefaultRegistry()
	blob := []byte{0x53, 99, 0x00, 0x00, 0x01} // version 99
	_, err := reg.Decode(blob)
	if err == nil {
		t.Error("expected error for unknown version")
	}
}

func TestMigrateV0ToV1(t *testing.T) {
	reg := DefaultRegistry()

	legacy := []byte(samplePymatgenJSON)
	migrated, err := reg.Migrate(legacy, 1)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	// Should have v1 header now.
	if migrated[0] != 0x53 || migrated[1] != 1 {
		t.Errorf("migrated header: got [0x%02x, %d], want [0x53, 1]", migrated[0], migrated[1])
	}

	// Should decode back to equivalent JSON.
	decoded, err := reg.Decode(migrated)
	if err != nil {
		t.Fatalf("Decode migrated: %v", err)
	}

	var orig, result map[string]any
	json.Unmarshal(legacy, &orig)
	json.Unmarshal(decoded, &result)

	origSites := orig["sites"].([]any)
	resultSites := result["sites"].([]any)
	if len(origSites) != len(resultSites) {
		t.Fatalf("site count after migration: got %d, want %d", len(resultSites), len(origSites))
	}
}
