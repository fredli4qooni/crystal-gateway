package migrations

import _ "embed"

// InitSchemaSQL contains the initial PostgreSQL schema for CRYSTAL.AI Gateway.
//
//go:embed 001_init_schema.sql
var InitSchemaSQL string
