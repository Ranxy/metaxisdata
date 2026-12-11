package dataquality

import (
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// SameMeasurement reports whether two definitions of one check observe the same
// quantity.
//
// A learned baseline is only comparable with an observation made the same way: a
// check that starts filtering its rows or watching another column measures
// something else, and a bound learned from the old measurement would be a false
// alarm until the window rolled over. Renaming a check, editing its bound or
// switching where the bound comes from measures nothing new, so it must not drop
// the history the baseline needs.
//
// The comparison is the two configs with every field that is not a measurement
// input masked out: the bounds a spec declares in ThresholdPaths, the empty-result
// behavior, the query timeout, and the bound policy itself.
func SameMeasurement(a, b *storepb.QualityRuleConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return proto.Equal(maskMeasurement(a), maskMeasurement(b))
}

// maskMeasurement returns a copy of the config holding only what identifies the
// measurement.
func maskMeasurement(config *storepb.QualityRuleConfig) *storepb.QualityRuleConfig {
	masked, ok := proto.Clone(config).(*storepb.QualityRuleConfig)
	if !ok {
		return config
	}
	masked.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_UNSPECIFIED
	masked.TimeoutSeconds = 0
	masked.ThresholdMode = storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_UNSPECIFIED
	masked.Baseline = nil
	spec, ok := ruleTypeSpecForConfig(masked)
	if !ok {
		return masked
	}
	for _, path := range spec.ThresholdPaths {
		clearConfigPath(masked, strings.Split(path, "."))
	}
	return masked
}

// clearConfigPath clears one dotted path of a rule config. A path this build does
// not know is ignored: the mask exists to hide a field, so failing to find one
// must not turn a comparison into a panic or an unconditional mismatch.
func clearConfigPath(config *storepb.QualityRuleConfig, path []string) {
	if len(path) == 0 {
		return
	}
	message := config.ProtoReflect()
	field := message.Descriptor().Fields().ByName(protoreflect.Name(path[0]))
	if field == nil {
		return
	}
	clearMessagePath(message, field, path[1:])
}

// clearMessagePath descends one field and clears it, following the rest of a path
// into the nested message.
func clearMessagePath(message protoreflect.Message, field protoreflect.FieldDescriptor, rest []string) {
	if len(rest) == 0 {
		message.Clear(field)
		return
	}
	if field.Message() == nil || !message.Has(field) {
		return
	}
	nested := message.Get(field).Message()
	next := nested.Descriptor().Fields().ByName(protoreflect.Name(rest[0]))
	if next == nil {
		return
	}
	clearMessagePath(nested, next, rest[1:])
}
