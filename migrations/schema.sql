CREATE TABLE materials (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    material_id          TEXT NOT NULL UNIQUE,
    best_task_id         TEXT NOT NULL,
    formula              TEXT NOT NULL,
    nsites               INTEGER NOT NULL,
    structure_json       BLOB,
    energy_per_atom      REAL,
    bandgap              REAL,
    max_force            REAL,
    hydrostatic_pressure REAL,
    total_magmom         REAL,
    elements             TEXT NOT NULL,   -- space-separated sorted: "Co Li O"
    element_count        INTEGER NOT NULL
);

CREATE INDEX idx_materials_material_id ON materials(material_id);
CREATE INDEX idx_materials_formula ON materials(formula);
CREATE INDEX idx_materials_bandgap ON materials(bandgap) WHERE bandgap IS NOT NULL;
CREATE INDEX idx_materials_energy ON materials(energy_per_atom) WHERE energy_per_atom IS NOT NULL;

CREATE TABLE material_tasks (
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

CREATE INDEX idx_tasks_material_id ON material_tasks(material_id);
