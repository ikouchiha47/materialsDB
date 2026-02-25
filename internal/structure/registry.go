package structure

// DefaultRegistry returns a registry with all known versions and migrations.
func DefaultRegistry() *Registry {
	r := NewRegistry()
	r.Register(V1Codec{})
	// Future: r.Register(V2Codec{})
	// Future: r.RegisterMigration(1, 2, migrateV1toV2)
	return r
}
