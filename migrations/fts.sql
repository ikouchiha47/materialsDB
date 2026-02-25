CREATE VIRTUAL TABLE materials_fts USING fts5(
    material_id UNINDEXED, formula, elements,
    content='materials', content_rowid='rowid'
);

-- Populate FTS index from materials table
INSERT INTO materials_fts(rowid, material_id, formula, elements)
SELECT rowid, material_id, formula, elements FROM materials;
