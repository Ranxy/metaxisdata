package store

import storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"

// UniqueKeyIndexType is the synthetic index type the shared StarRocks/Doris driver
// records for a UNIQUE KEY table. The key model is not a SQL PRIMARY KEY
// constraint, but it is the table's enforced row key for data-quality samples and
// the structure fingerprint.
const UniqueKeyIndexType = "UNIQUE KEY"

// IsEnforcedKeyIndex reports whether an index is the table's enforced row key: a
// primary key, or the StarRocks/Doris UNIQUE KEY model. A generic unique secondary
// index is not the row key and returns false.
func IsEnforcedKeyIndex(index *storepb.IndexMetadata) bool {
	if index == nil {
		return false
	}
	return index.GetPrimary() || (index.GetUnique() && index.GetType() == UniqueKeyIndexType)
}
