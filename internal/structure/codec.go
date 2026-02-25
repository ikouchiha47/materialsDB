package structure

import (
	"errors"
	"fmt"
)

const magic = 0x53 // 'S' — sentinel for versioned blobs

// Codec encodes/decodes structure JSON for a specific version.
type Codec interface {
	Version() byte
	// Encode converts full pymatgen JSON to the version's storage format (without header).
	Encode(fullJSON []byte) ([]byte, error)
	// Decode converts the version's storage payload back to full pymatgen JSON.
	Decode(payload []byte) ([]byte, error)
}

// MigrateFunc transforms raw JSON from one version's schema to another's.
type MigrateFunc func(jsonBytes []byte) ([]byte, error)

// Registry maps version numbers to codecs and migration functions.
type Registry struct {
	codecs     map[byte]Codec
	migrations map[[2]byte]MigrateFunc
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		codecs:     make(map[byte]Codec),
		migrations: make(map[[2]byte]MigrateFunc),
	}
}

// Register adds a codec for its declared version.
func (r *Registry) Register(c Codec) {
	r.codecs[c.Version()] = c
}

// RegisterMigration registers a direct JSON-schema transform between versions.
func (r *Registry) RegisterMigration(from, to byte, fn MigrateFunc) {
	r.migrations[[2]byte{from, to}] = fn
}

// Decode reads the header, dispatches to the correct codec, and returns API-ready
// full pymatgen JSON. Legacy TEXT rows (no header) are returned as-is.
func (r *Registry) Decode(blob []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, errors.New("empty structure blob")
	}

	// Legacy detection: if first byte isn't magic, treat as raw JSON (v0).
	if blob[0] != magic {
		return blob, nil
	}

	if len(blob) < 4 {
		return nil, errors.New("structure blob too short for header")
	}

	version := blob[1]
	// blob[2] = codec hint (informational; each version knows its own codec)
	// blob[3] = reserved
	payload := blob[4:]

	c, ok := r.codecs[version]
	if !ok {
		return nil, fmt.Errorf("unknown structure version: %d", version)
	}

	return c.Decode(payload)
}

// Encode encodes full pymatgen JSON using the specified version's codec
// and prepends the 4-byte header.
func (r *Registry) Encode(fullJSON []byte, version byte) ([]byte, error) {
	c, ok := r.codecs[version]
	if !ok {
		return nil, fmt.Errorf("unknown structure version: %d", version)
	}

	payload, err := c.Encode(fullJSON)
	if err != nil {
		return nil, err
	}

	// Determine codec byte from version.
	var codecByte byte
	switch version {
	case 1:
		codecByte = 0x01 // zlib
	default:
		codecByte = 0x00 // raw
	}

	header := [4]byte{magic, version, codecByte, 0x00}
	result := make([]byte, 4+len(payload))
	copy(result[:4], header[:])
	copy(result[4:], payload)
	return result, nil
}

// Migrate decodes a blob from its current version, applies the migration
// function, and re-encodes at the target version.
func (r *Registry) Migrate(blob []byte, targetVersion byte) ([]byte, error) {
	// Determine source version.
	var sourceVersion byte
	if len(blob) == 0 {
		return nil, errors.New("empty blob")
	}
	if blob[0] != magic {
		sourceVersion = 0 // legacy raw JSON
	} else {
		if len(blob) < 4 {
			return nil, errors.New("blob too short for header")
		}
		sourceVersion = blob[1]
	}

	if sourceVersion == targetVersion {
		return blob, nil // already at target
	}

	// Decode to full JSON first.
	fullJSON, err := r.Decode(blob)
	if err != nil {
		return nil, fmt.Errorf("decode v%d: %w", sourceVersion, err)
	}

	// Apply migration if registered.
	key := [2]byte{sourceVersion, targetVersion}
	if fn, ok := r.migrations[key]; ok {
		fullJSON, err = fn(fullJSON)
		if err != nil {
			return nil, fmt.Errorf("migrate v%d→v%d: %w", sourceVersion, targetVersion, err)
		}
	}

	// Re-encode at target version.
	return r.Encode(fullJSON, targetVersion)
}
