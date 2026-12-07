package v1

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// convertSemanticLabelSuggestionToV1 converts one model-proposed label.
func convertSemanticLabelSuggestionToV1(suggestion *storepb.SemanticLabelSuggestion) *v1pb.SemanticLabelSuggestion {
	if suggestion == nil {
		return nil
	}
	converted := &v1pb.SemanticLabelSuggestion{
		Column:     suggestion.GetColumn(),
		Label:      v1pb.QualitySemanticType(suggestion.GetLabel()),
		Confidence: suggestion.GetConfidence(),
		Evidence:   convertSemanticLabelEvidenceToV1(suggestion.GetEvidence()),
	}
	for _, ruleType := range suggestion.GetSuggestedRuleTypes() {
		converted.SuggestedRuleTypes = append(converted.SuggestedRuleTypes, v1pb.QualityRuleType(ruleType))
	}
	return converted
}

// convertSemanticLabelSuggestionFromV1 converts one model-proposed label back
// into the stored shape.
func convertSemanticLabelSuggestionFromV1(suggestion *v1pb.SemanticLabelSuggestion) *storepb.SemanticLabelSuggestion {
	if suggestion == nil {
		return nil
	}
	converted := &storepb.SemanticLabelSuggestion{
		Column:     suggestion.GetColumn(),
		Label:      storepb.QualitySemanticType(suggestion.GetLabel()),
		Confidence: suggestion.GetConfidence(),
		Evidence:   convertSemanticLabelEvidenceFromV1(suggestion.GetEvidence()),
	}
	for _, ruleType := range suggestion.GetSuggestedRuleTypes() {
		converted.SuggestedRuleTypes = append(converted.SuggestedRuleTypes, storepb.QualityRuleType(ruleType))
	}
	return converted
}

// convertSemanticLabelEvidenceToV1 converts the evidence behind a label.
func convertSemanticLabelEvidenceToV1(evidence *storepb.SemanticLabelEvidence) *v1pb.SemanticLabelEvidence {
	if evidence == nil {
		return nil
	}
	return &v1pb.SemanticLabelEvidence{
		Columns:   append([]string(nil), evidence.GetColumns()...),
		Metrics:   append([]string(nil), evidence.GetMetrics()...),
		Lineage:   append([]string(nil), evidence.GetLineage()...),
		Rationale: evidence.GetRationale(),
	}
}

// convertSemanticLabelEvidenceFromV1 converts the evidence back into the stored
// shape.
func convertSemanticLabelEvidenceFromV1(evidence *v1pb.SemanticLabelEvidence) *storepb.SemanticLabelEvidence {
	if evidence == nil {
		return nil
	}
	return &storepb.SemanticLabelEvidence{
		Columns:   append([]string(nil), evidence.GetColumns()...),
		Metrics:   append([]string(nil), evidence.GetMetrics()...),
		Lineage:   append([]string(nil), evidence.GetLineage()...),
		Rationale: evidence.GetRationale(),
	}
}

// convertColumnProfileToV1 converts one cached column profile.
func convertColumnProfileToV1(profile *store.ColumnProfileMessage) *v1pb.ColumnProfile {
	if profile == nil {
		return nil
	}
	return &v1pb.ColumnProfile{
		TableGuid:     profile.TableGUID,
		MetaType:      v1pb.MetaType(profile.TableType),
		Column:        profile.ColumnName,
		Profile:       convertColumnProfileStatsToV1(profile.Profile),
		SampleMethod:  profile.SampleMethod,
		SampleRows:    profile.SampleRows,
		Truncated:     profile.Truncated,
		EngineVersion: profile.EngineVersion,
		ProfiledAt:    timestamppb.New(profile.ProfiledAt),
	}
}

// convertColumnProfileStatsToV1 converts the measured statistics.
func convertColumnProfileStatsToV1(stats *storepb.ColumnProfile) *v1pb.ColumnProfileStats {
	if stats == nil {
		return nil
	}
	converted := &v1pb.ColumnProfileStats{
		TotalRows:         stats.GetTotalRows(),
		NullCount:         stats.GetNullCount(),
		DistinctCount:     stats.GetDistinctCount(),
		DistinctEstimated: stats.GetDistinctEstimated(),
		MinValue:          stats.GetMinValue(),
		MaxValue:          stats.GetMaxValue(),
		MinLength:         copyPtr(stats.MinLength),
		MaxLength:         copyPtr(stats.MaxLength),
		Patterns:          append([]string(nil), stats.GetPatterns()...),
	}
	for _, value := range stats.GetTopValues() {
		if value == nil {
			continue
		}
		converted.TopValues = append(converted.TopValues, &v1pb.ProfileValue{
			Value: value.GetValue(),
			Count: value.GetCount(),
		})
	}
	return converted
}

// convertColumnProfileStatsFromV1 converts the measured statistics back into the
// stored shape.
func convertColumnProfileStatsFromV1(stats *v1pb.ColumnProfileStats) *storepb.ColumnProfile {
	if stats == nil {
		return nil
	}
	converted := &storepb.ColumnProfile{
		TotalRows:         stats.GetTotalRows(),
		NullCount:         stats.GetNullCount(),
		DistinctCount:     stats.GetDistinctCount(),
		DistinctEstimated: stats.GetDistinctEstimated(),
		MinValue:          stats.GetMinValue(),
		MaxValue:          stats.GetMaxValue(),
		MinLength:         copyPtr(stats.MinLength),
		MaxLength:         copyPtr(stats.MaxLength),
		Patterns:          append([]string(nil), stats.GetPatterns()...),
	}
	for _, value := range stats.GetTopValues() {
		if value == nil {
			continue
		}
		converted.TopValues = append(converted.TopValues, &storepb.ProfileValue{
			Value: value.GetValue(),
			Count: value.GetCount(),
		})
	}
	return converted
}

// convertColumnSemanticLabelToV1 converts one asserted semantic label.
func convertColumnSemanticLabelToV1(label *store.ColumnSemanticLabelMessage) *v1pb.ColumnSemanticLabel {
	if label == nil {
		return nil
	}
	return &v1pb.ColumnSemanticLabel{
		TableGuid:    label.TableGUID,
		MetaType:     v1pb.MetaType(label.TableType),
		Column:       label.ColumnName,
		Label:        v1pb.QualitySemanticType(label.Label),
		Source:       v1pb.QualityLabelSource(label.Source),
		Status:       v1pb.QualityLabelStatus(label.Status),
		Confidence:   label.Confidence,
		Evidence:     convertSemanticLabelEvidenceToV1(label.Evidence),
		AcceptedBy:   formatQualityOwner(label.AcceptedBy),
		AcceptedTime: timestampOrNil(label.AcceptedAt),
		UpdateTime:   timestamppb.New(label.UpdatedAt),
	}
}

// convertSchemaDriftColumnsToV1 converts the expected-column snapshot. Nullability
// keeps its presence: an unset field means the rule does not judge it, and
// materializing a false there would let older snapshots drift on every nullable
// column.
func convertSchemaDriftColumnsToV1(columns []*storepb.SchemaDriftColumn) []*v1pb.SchemaDriftColumn {
	if columns == nil {
		return nil
	}
	converted := make([]*v1pb.SchemaDriftColumn, 0, len(columns))
	for _, column := range columns {
		if column == nil {
			continue
		}
		converted = append(converted, &v1pb.SchemaDriftColumn{
			Name:     column.GetName(),
			Type:     column.GetType(),
			Nullable: column.Nullable,
		})
	}
	return converted
}

// convertSchemaDriftColumnsFromV1 converts the expected-column snapshot back into
// the stored shape, preserving whether the nullable field was present.
func convertSchemaDriftColumnsFromV1(columns []*v1pb.SchemaDriftColumn) []*storepb.SchemaDriftColumn {
	if columns == nil {
		return nil
	}
	converted := make([]*storepb.SchemaDriftColumn, 0, len(columns))
	for _, column := range columns {
		if column == nil {
			continue
		}
		converted = append(converted, &storepb.SchemaDriftColumn{
			Name:     column.GetName(),
			Type:     column.GetType(),
			Nullable: column.Nullable,
		})
	}
	return converted
}

// fillSchemaDriftSnapshot fills a schema_drift rule's expected-column snapshot
// from the target's current columns when the request did not carry one. It
// reports whether it wrote anything, so a caller that has to persist the snapshot
// knows whether the config changed. The snapshot keeps the registry's column
// order, which is what check_order compares against, and records nullability
// explicitly: a snapshot this API wrote is a complete column contract.
func fillSchemaDriftSnapshot(config *storepb.QualityRuleConfig, columns []dataquality.ColumnInfo) bool {
	return setSchemaDriftSnapshot(config, columns, false)
}

// alignSchemaDriftSnapshot overwrites a schema_drift rule's snapshot with the registry's current
// columns. It is the repair counterpart of fillSchemaDriftSnapshot: a check that drifted already
// has a snapshot, and replacing the stale one is the whole change. A registry read that returned no
// columns writes nothing, so a failed resolution cannot empty the snapshot and turn the check into
// one that compares a table against itself.
func alignSchemaDriftSnapshot(config *storepb.QualityRuleConfig, columns []dataquality.ColumnInfo) bool {
	return setSchemaDriftSnapshot(config, columns, true)
}

// setSchemaDriftSnapshot writes the column snapshot a schema_drift check compares against.
func setSchemaDriftSnapshot(config *storepb.QualityRuleConfig, columns []dataquality.ColumnInfo, overwrite bool) bool {
	drift := config.GetSchemaDrift()
	if drift == nil || len(columns) == 0 || (!overwrite && len(drift.GetExpectedColumns()) > 0) {
		return false
	}
	expected := make([]*storepb.SchemaDriftColumn, 0, len(columns))
	for _, column := range columns {
		expected = append(expected, &storepb.SchemaDriftColumn{
			Name:     column.Name,
			Type:     column.Type,
			Nullable: proto.Bool(column.Nullable),
		})
	}
	drift.ExpectedColumns = expected
	return true
}

// convertSegmentObservationToV1 copies a segment check's evidence. Nil stays nil,
// so every other check type carries no segment evidence.
func convertSegmentObservationToV1(observation *storepb.SegmentObservation) *v1pb.SegmentObservation {
	if observation == nil {
		return nil
	}
	return &v1pb.SegmentObservation{
		Observed:      convertSegmentRecordsToV1(observation.GetObserved()),
		NewSegments:   convertSegmentRecordsToV1(observation.GetNewSegments()),
		Disappeared:   convertSegmentRecordsToV1(observation.GetDisappeared()),
		Truncated:     observation.GetTruncated(),
		BaselineRuns:  observation.GetBaselineRuns(),
		ExpectedCount: observation.GetExpectedCount(),
	}
}

// convertSegmentRecordsToV1 copies one segment record list.
func convertSegmentRecordsToV1(records []*storepb.SegmentRecord) []*v1pb.SegmentRecord {
	if len(records) == 0 {
		return nil
	}
	converted := make([]*v1pb.SegmentRecord, 0, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		convertedRecord := &v1pb.SegmentRecord{
			Values:       append([]string(nil), record.GetValues()...),
			RowCount:     record.GetRowCount(),
			IsNull:       append([]bool(nil), record.GetIsNull()...),
			Masked:       append([]bool(nil), record.GetMasked()...),
			ValueDigests: append([]string(nil), record.GetValueDigests()...),
		}
		if lastSeen := record.GetLastSeen(); lastSeen != nil {
			convertedRecord.LastSeen = &timestamppb.Timestamp{Seconds: lastSeen.GetSeconds(), Nanos: lastSeen.GetNanos()}
		}
		converted = append(converted, convertedRecord)
	}
	return converted
}
