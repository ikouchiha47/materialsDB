-- Migration: Add integer PK to materials and material_tasks
-- Run on existing DB: sqlite3 /data/materials.db < migrate_add_id.sql

BEGIN TRANSACTION;

-- 1. Rebuild materials with integer PK
CREATE TABLE materials_new (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    material_id          TEXT NOT NULL UNIQUE,
    best_task_id         TEXT NOT NULL,
    formula              TEXT NOT NULL,
    nsites               INTEGER NOT NULL,
    structure_json       TEXT,
    energy_per_atom      REAL,
    bandgap              REAL,
    max_force            REAL,
    hydrostatic_pressure REAL,
    total_magmom         REAL,
    elements             TEXT NOT NULL,
    element_count        INTEGER NOT NULL
);

INSERT INTO materials_new (material_id, best_task_id, formula, nsites, structure_json,
    energy_per_atom, bandgap, max_force, hydrostatic_pressure, total_magmom, elements, element_count)
SELECT material_id, best_task_id, formula, nsites, structure_json,
    energy_per_atom, bandgap, max_force, hydrostatic_pressure, total_magmom, elements, element_count
FROM materials ORDER BY material_id;

DROP TABLE materials;
ALTER TABLE materials_new RENAME TO materials;

CREATE INDEX idx_materials_material_id ON materials(material_id);
CREATE INDEX idx_materials_formula ON materials(formula);
CREATE INDEX idx_materials_bandgap ON materials(bandgap) WHERE bandgap IS NOT NULL;
CREATE INDEX idx_materials_energy ON materials(energy_per_atom) WHERE energy_per_atom IS NOT NULL;

-- 2. Rebuild material_tasks with integer PK
CREATE TABLE material_tasks_new (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id              TEXT NOT NULL UNIQUE,
    material_id          TEXT NOT NULL,
    formula              TEXT NOT NULL,
    nsites               INTEGER NOT NULL,
    energy_per_atom      REAL,
    bandgap              REAL,
    max_force            REAL,
    hydrostatic_pressure REAL,
    total_magmom         REAL
);

INSERT INTO material_tasks_new (task_id, material_id, formula, nsites,
    energy_per_atom, bandgap, max_force, hydrostatic_pressure, total_magmom)
SELECT task_id, material_id, formula, nsites,
    energy_per_atom, bandgap, max_force, hydrostatic_pressure, total_magmom
FROM material_tasks ORDER BY task_id;

DROP TABLE material_tasks;
ALTER TABLE material_tasks_new RENAME TO material_tasks;

CREATE INDEX idx_tasks_material_id ON material_tasks(material_id);

-- 3. Rebuild FTS5 (content table changed)
DROP TABLE IF EXISTS materials_fts;
CREATE VIRTUAL TABLE materials_fts USING fts5(
    material_id UNINDEXED, formula, elements,
    content='materials', content_rowid='id'
);
INSERT INTO materials_fts(rowid, material_id, formula, elements)
SELECT id, material_id, formula, elements FROM materials;

COMMIT;

ANALYZE;
