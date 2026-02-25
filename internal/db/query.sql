-- name: GetMaterial :one
SELECT * FROM materials WHERE material_id = ? LIMIT 1;

-- name: GetMaterialTasks :many
SELECT * FROM material_tasks WHERE material_id = ? ORDER BY energy_per_atom ASC;

-- name: SearchByFormulaExact :many
SELECT * FROM materials WHERE formula = ? COLLATE NOCASE AND id > ? ORDER BY id LIMIT ?;

-- name: SearchByFormulaPrefix :many
SELECT * FROM materials WHERE formula LIKE ? COLLATE NOCASE AND id > ? ORDER BY id LIMIT ?;

-- name: SearchByBandgapRange :many
SELECT * FROM materials
WHERE bandgap >= ? AND bandgap <= ? AND id > ?
ORDER BY id LIMIT ?;

-- name: SearchByBandgapAndFormula :many
SELECT * FROM materials
WHERE bandgap >= ? AND bandgap <= ?
  AND formula LIKE ? COLLATE NOCASE
  AND id > ?
ORDER BY id LIMIT ?;

-- name: CountMaterials :one
SELECT COUNT(*) FROM materials;

-- name: CountTasks :one
SELECT COUNT(*) FROM material_tasks;

-- name: GetPropertyRanges :one
SELECT
    CAST(MIN(energy_per_atom) AS REAL) AS min_energy,
    CAST(MAX(energy_per_atom) AS REAL) AS max_energy,
    CAST(MIN(bandgap) AS REAL) AS min_bandgap,
    CAST(MAX(bandgap) AS REAL) AS max_bandgap
FROM materials;
