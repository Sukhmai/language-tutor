package db

import (
	"database/sql/driver"
	"fmt"

	"github.com/pgvector/pgvector-go"
)

// NullVector wraps pgvector.Vector to support NULL embedding columns.
// pgvector.Vector's own Scan/DecodeBinary rejects a nil/zero-length source
// ("invalid length"), so any nullable VECTOR column (e.g. user_senses.embedding,
// lemma_frequencies.embedding, both backfilled asynchronously) needs this
// instead -- see sqlc.yaml's column overrides.
type NullVector struct {
	Vector pgvector.Vector
	Valid  bool
}

// Scan implements sql.Scanner. pgx's VectorCodec falls back to this via its
// DecodeDatabaseSQLValue, which already turns a NULL column into a nil src.
func (v *NullVector) Scan(src any) error {
	if src == nil {
		v.Vector, v.Valid = pgvector.Vector{}, false
		return nil
	}

	vec, ok := src.(pgvector.Vector)
	if !ok {
		return fmt.Errorf("NullVector: unsupported source type %T", src)
	}
	v.Vector, v.Valid = vec, true
	return nil
}

// Value implements driver.Valuer.
func (v NullVector) Value() (driver.Value, error) {
	if !v.Valid {
		return nil, nil
	}
	return v.Vector.Value()
}
