package store

import (
	"context"
	_ "embed"

	"go.laravel.com/db"
)

// schemaSQL is the complete schema of the letsreview database: the tables,
// indexes and constraints that the former migrations 0001-0011 produced.
//
//go:embed schema.sql
var schemaSQL string

// migrations is the ordered list Laravel's migrator applies. The schema is a
// single script, so a new database gets the final layout in one step.
var migrations = []db.Migration{
	{Name: "0001_init", Run: createSchema},
}

// createSchema runs schema.sql on the migration's transaction, so a failure
// leaves no partial schema behind.
func createSchema(ctx context.Context) error {
	_, err := db.Unprepared(ctx, schemaSQL)
	return err
}
