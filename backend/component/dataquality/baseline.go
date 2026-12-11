package dataquality

import (
	"math"
	"slices"
	"time"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// A learned baseline replaces the bounds a person typed with bounds derived from
// the observations the check already made. Two facts shape the model.
//
// First, a bound is only meaningful in the unit its type judges in, so the
// baseline reuses the trend's unit (TrendUnit) rather than inventing a second
// normalization: a PERCENT check learns percentages, a COUNT check learns counts.
//
// Second, the arithmetic is robust statistics, not a fitted model. The median and
// the median absolute deviation ignore a single catastrophic observation, where a
// mean and a standard deviation would let it widen the bound for days. No
// distribution is assumed and nothing is persisted for the calculation: a window
// of the check's own executions is enough.

const (
	// BaselineDefaultWindowDays is how far back a learned bound reads when neither
	// the rule nor the workspace narrows the window.
	BaselineDefaultWindowDays = 14
	// BaselineDefaultMinSamples is how many observations a learned bound needs
	// before it judges anything. Seven is one week of a daily check: enough for the
	// median to mean something, short enough that a new check is not silent for
	// long.
	BaselineDefaultMinSamples = 7
	// BaselineMinSamplesFloor is the smallest window a rule may configure. Below
	// three observations the median and the deviations describe the sample rather
	// than the behavior it is supposed to represent.
	BaselineMinSamplesFloor = 3
	// BaselineMaxSamples bounds one baseline read. A check running every 15 minutes
	// across a 90-day window would otherwise pull nearly nine thousand rows.
	BaselineMaxSamples = 500
	// BaselineMaxWindowDays bounds the window at the execution retention: older
	// observations are pruned, so asking for them would silently shorten the window.
	BaselineMaxWindowDays = 90
	// baselineNormalConsistency is the factor that turns a median absolute
	// deviation into the standard deviation of the same normal distribution, so a
	// sensitivity can be stated in the same multiples people already quote.
	baselineNormalConsistency = 1.4826
)

// baselineMultipliers returns the warning and failure multiples of the spread a
// sensitivity means. A larger multiple is a looser bound: it fires less often.
func baselineMultipliers(sensitivity storepb.QualityBaselineSensitivity) (warn, fail float64) {
	switch sensitivity {
	case storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_UNSPECIFIED,
		storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD:
		return 2.0, 3.0
	case storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_LOOSE:
		return 2.5, 3.5
	case storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT:
		return 1.5, 2.0
	default:
		return 2.0, 3.0
	}
}

// BaselineDefaults are the workspace-level settings a rule's own baseline
// settings fall back to, so a rule saved without them still has one definition.
type BaselineDefaults struct {
	WindowDays  int
	MinSamples  int
	Sensitivity storepb.QualityBaselineSensitivity
}

// BaselineOptions is one check's resolved learned-bound policy.
type BaselineOptions struct {
	WindowDays  int
	MinSamples  int
	Sensitivity storepb.QualityBaselineSensitivity
	Direction   storepb.QualityBaselineDirection
	// Now anchors the window. The zero value reads as the current instant.
	Now time.Time
}

// NormalizeBaselineOptions resolves a rule's baseline settings against the
// workspace defaults and clamps them to what the engine supports.
func NormalizeBaselineOptions(config *storepb.QualityRuleConfig, defaults BaselineDefaults) BaselineOptions {
	options := BaselineOptions{
		WindowDays:  defaults.WindowDays,
		MinSamples:  defaults.MinSamples,
		Sensitivity: defaults.Sensitivity,
	}
	if baseline := config.GetBaseline(); baseline != nil {
		if baseline.GetWindowDays() > 0 {
			options.WindowDays = int(baseline.GetWindowDays())
		}
		if baseline.GetMinSamples() > 0 {
			options.MinSamples = int(baseline.GetMinSamples())
		}
		if baseline.GetSensitivity() != storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_UNSPECIFIED {
			options.Sensitivity = baseline.GetSensitivity()
		}
		options.Direction = baseline.GetDirection()
	}
	return options.normalized()
}

// normalized applies the defaults and the bounds. It is idempotent, so a caller
// that built the options by hand gets the same policy as one read from a config.
func (o BaselineOptions) normalized() BaselineOptions {
	if o.WindowDays <= 0 {
		o.WindowDays = BaselineDefaultWindowDays
	}
	if o.WindowDays > BaselineMaxWindowDays {
		o.WindowDays = BaselineMaxWindowDays
	}
	if o.MinSamples <= 0 {
		o.MinSamples = BaselineDefaultMinSamples
	}
	if o.MinSamples < BaselineMinSamplesFloor {
		o.MinSamples = BaselineMinSamplesFloor
	}
	if o.MinSamples > BaselineMaxSamples {
		o.MinSamples = BaselineMaxSamples
	}
	switch o.Sensitivity {
	case storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_LOOSE,
		storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
		storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT:
	default:
		o.Sensitivity = storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD
	}
	if o.Now.IsZero() {
		o.Now = time.Now().UTC()
	}
	return o
}

// Window returns the half-open interval a baseline reads.
func (o BaselineOptions) Window() (start, end time.Time) {
	end = o.Now.UTC()
	return end.Add(-time.Duration(o.WindowDays) * 24 * time.Hour), end
}

// BaselineStats is a learned bound and the evidence behind it. It is recorded on
// the execution, so a historical verdict can be explained after the history moved
// on.
type BaselineStats struct {
	// Median is the center of the window.
	Median float64
	// MAD is the median absolute deviation, before baselineNormalConsistency. It is
	// kept raw so a reader can redo the arithmetic.
	MAD float64
	// SampleSize is how many observations the bounds came from.
	SampleSize int
	// WindowStart and WindowEnd bound the observations.
	WindowStart time.Time
	WindowEnd   time.Time
	Sensitivity storepb.QualityBaselineSensitivity
	// Direction is the direction the bounds were actually placed on, after a
	// one-sided type forced its own.
	Direction storepb.QualityBaselineDirection
	// FailLower and FailUpper are the failure bounds; WarnLower and WarnUpper the
	// warning bounds. A side the direction does not bound is nil.
	FailLower *float64
	FailUpper *float64
	WarnLower *float64
	WarnUpper *float64
}

// ResolveBaseline derives bounds from the values one check has already judged.
//
// The values must already be in the unit the check judges in (see
// judgedQuantity). The second result is false when the history is too short to
// learn from: the caller reports NOT_EVALUATED rather than judging against a bound
// nobody measured.
//
// twoSided reports that the type bounds its quantity on both sides, so the
// configured direction is honored; a one-sided type only ever gets an upper bound.
func ResolveBaseline(values []float64, unit TrendUnit, twoSided bool, options BaselineOptions) (BaselineStats, bool) {
	options = options.normalized()
	if unit == TrendUnitUnspecified || len(values) < options.MinSamples {
		return BaselineStats{}, false
	}

	ordered := slices.Clone(values)
	slices.Sort(ordered)
	median := trendQuantile(ordered, 0.5)
	deviations := make([]float64, len(ordered))
	for i, value := range ordered {
		deviations[i] = math.Abs(value - median)
	}
	slices.Sort(deviations)
	mad := trendQuantile(deviations, 0.5)

	warnMultiplier, failMultiplier := baselineMultipliers(options.Sensitivity)
	// A constant window has a zero deviation, and a zero spread would put the bound
	// exactly on the center, so any noise at all would fail. The floor is the smallest
	// deviation the unit treats as real — one row, a tenth of a percentage point, a
	// minute, one percent of the center — and it is the failure bound's distance from
	// the center, so the bound stays as tight as the documentation says. An all-zero
	// history is the exception: its floor is zero, so the first violation is the
	// signal, exactly as a fixed threshold of zero says.
	spread := math.Max(mad*baselineNormalConsistency, baselineFloor(median, unit)/failMultiplier)

	start, end := options.Window()
	stats := BaselineStats{
		Median:      median,
		MAD:         mad,
		SampleSize:  len(values),
		WindowStart: start,
		WindowEnd:   end,
		Sensitivity: options.Sensitivity,
		Direction:   baselineDirection(options.Direction, twoSided),
	}
	// A failure bound rounds outward, so it is never stricter than the history it came
	// from. A warning bound rounds toward the center, so it lands strictly inside the
	// failure bound: a constant window would otherwise round both to the same value and
	// claim a warning level that can never fire.
	upperFail := func(multiplier float64) *float64 {
		return float64Ptr(baselineRoundUp(unit, median+multiplier*spread))
	}
	upperWarn := func(multiplier float64) *float64 {
		return float64Ptr(baselineRoundDown(unit, median+multiplier*spread))
	}
	lowerFail := func(multiplier float64) *float64 {
		return float64Ptr(baselineClampLower(unit, baselineRoundDown(unit, median-multiplier*spread)))
	}
	lowerWarn := func(multiplier float64) *float64 {
		return float64Ptr(baselineClampLower(unit, baselineRoundUp(unit, median-multiplier*spread)))
	}
	switch stats.Direction {
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_LOWER:
		stats.FailLower = lowerFail(failMultiplier)
		stats.WarnLower = lowerWarn(warnMultiplier)
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH:
		stats.FailLower = lowerFail(failMultiplier)
		stats.FailUpper = upperFail(failMultiplier)
		stats.WarnLower = lowerWarn(warnMultiplier)
		stats.WarnUpper = upperWarn(warnMultiplier)
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER,
		storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UNSPECIFIED:
		stats.FailUpper = upperFail(failMultiplier)
		stats.WarnUpper = upperWarn(warnMultiplier)
	default:
		stats.FailUpper = upperFail(failMultiplier)
		stats.WarnUpper = upperWarn(warnMultiplier)
	}
	return stats, true
}

// baselineDirection settles the direction a bound is placed on. A type that can
// only get worse in one direction has no lower bound to learn, so its configured
// direction is ignored rather than silently honored.
func baselineDirection(requested storepb.QualityBaselineDirection, twoSided bool) storepb.QualityBaselineDirection {
	if !twoSided {
		return storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER
	}
	switch requested {
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER,
		storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_LOWER,
		storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH:
		return requested
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UNSPECIFIED:
		return storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH
	default:
		return storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH
	}
}

// baselineFloor is the smallest deviation from the median a unit treats as a real
// change. It is a fraction of the center, so a large table tolerates more absolute
// movement than a small one, plus an absolute floor for a unit whose center is
// zero.
func baselineFloor(median float64, unit TrendUnit) float64 {
	scale := math.Abs(median)
	switch unit {
	case TrendUnitCount:
		if scale == 0 {
			// A check that has never seen a violation keeps zero tolerance: the first
			// one is the signal, exactly as a static threshold of zero would say.
			return 0
		}
		return math.Max(1, scale*0.01)
	case TrendUnitPercent:
		if scale == 0 {
			return 0
		}
		return math.Max(0.1, scale*0.05)
	case TrendUnitSeconds:
		if scale == 0 {
			return 0
		}
		return math.Max(60, scale*0.10)
	case TrendUnitNumber:
		return math.Max(scale*0.01, 1e-9)
	case TrendUnitUnspecified:
		return 0
	default:
		return 0
	}
}

// baselineClampLower keeps a lower bound from going below zero in a unit that
// cannot be negative.
func baselineClampLower(unit TrendUnit, value float64) float64 {
	switch unit {
	case TrendUnitCount, TrendUnitPercent, TrendUnitSeconds:
		return math.Max(0, value)
	case TrendUnitNumber, TrendUnitUnspecified:
		return value
	default:
		return value
	}
}

// baselineRoundUp rounds an upper bound up to the precision of its unit, so the
// bound is never stricter than the history it came from.
func baselineRoundUp(unit TrendUnit, value float64) float64 {
	return trendRoundUp(unit, value)
}

// baselineRoundDown rounds a lower bound down to the precision of its unit, for
// the same reason on the other side.
func baselineRoundDown(unit TrendUnit, value float64) float64 {
	return -trendRoundUp(unit, -value)
}

// ThresholdMode returns the mode a config reads as: an absent mode is the static
// bounds the config carries, which is what every config written before the mode
// existed means.
func ThresholdMode(config *storepb.QualityRuleConfig) storepb.QualityThresholdMode {
	switch config.GetThresholdMode() {
	case storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE:
		return storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE
	case storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_STATIC,
		storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_UNSPECIFIED:
		return storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_STATIC
	default:
		return storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_STATIC
	}
}

// SupportsBaseline reports whether a type can learn its bounds from history, and
// why not when it cannot.
func SupportsBaseline(ruleType storepb.QualityRuleType) (string, bool) {
	spec, ok := ruleTypeSpecFor(ruleType)
	if !ok {
		return "the rule type is not known to this build", false
	}
	if spec.BaselineRefusal != "" {
		return spec.BaselineRefusal, false
	}
	if spec.Trend == nil {
		return "the rule type has no numeric observation", false
	}
	return "", true
}

// baselineTrendShape returns the shape a baseline reads its unit and side count
// from.
func baselineTrendShape(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig) (trendShape, bool) {
	spec, ok := ruleTypeSpecFor(ruleType)
	if !ok || spec.Trend == nil {
		return trendShape{}, false
	}
	return spec.Trend(config), true
}

// judgedQuantity is the quantity a check's verdict compares, in its trend unit.
// It mirrors trendPointValue for a live observation, so the number the chart plots
// and the number a learned bound judges are the same number.
func judgedQuantity(unit TrendUnit, obs Observation) (float64, bool) {
	switch unit {
	case TrendUnitPercent:
		if obs.TotalRows <= 0 {
			return 0, false
		}
		return float64(obs.FailedRows) / float64(obs.TotalRows) * 100, true
	case TrendUnitCount, TrendUnitSeconds, TrendUnitNumber:
		return obs.Observed, true
	case TrendUnitUnspecified:
		return 0, false
	default:
		return 0, false
	}
}

// thresholds turns the learned bounds into the snapshot a verdict records.
func (s BaselineStats) thresholds(onEmpty storepb.QualityEmptyBehavior) *storepb.QualityThresholds {
	thresholds := &storepb.QualityThresholds{
		OnEmpty:    onEmpty,
		Comparison: baselineComparison(s.Direction),
		Baseline: &storepb.QualityThresholdBaseline{
			Median:            s.Median,
			Mad:               s.MAD,
			SampleSize:        int32(s.SampleSize),
			WindowStartUnixMs: s.WindowStart.UnixMilli(),
			WindowEndUnixMs:   s.WindowEnd.UnixMilli(),
			Sensitivity:       s.Sensitivity,
			Direction:         s.Direction,
			FailLower:         s.FailLower,
			FailUpper:         s.FailUpper,
			WarnLower:         s.WarnLower,
			WarnUpper:         s.WarnUpper,
		},
	}
	switch s.Direction {
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER:
		thresholds.FailValue = s.FailUpper
		thresholds.WarnValue = strictlyBelow(s.WarnUpper, s.FailUpper)
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_LOWER:
		thresholds.FailValue = s.FailLower
		thresholds.WarnValue = strictlyAbove(s.WarnLower, s.FailLower)
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH:
		thresholds.FailValue = s.FailLower
		thresholds.FailValueUpper = s.FailUpper
		thresholds.WarnValue = strictlyAbove(s.WarnLower, s.FailLower)
		thresholds.WarnValueUpper = strictlyBelow(s.WarnUpper, s.FailUpper)
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UNSPECIFIED:
		thresholds.FailValue = s.FailUpper
		thresholds.WarnValue = s.WarnUpper
	default:
		thresholds.FailValue = s.FailUpper
		thresholds.WarnValue = s.WarnUpper
	}
	return thresholds
}

// strictlyBelow returns the warning bound only when it leaves a warning zone. An
// equal bound would make WARN fire at the same value as FAIL, so recording it would
// claim a level the verdict never reports; omitting it is the honest rendering,
// which is what the threshold suggestion does too.
func strictlyBelow(warn, fail *float64) *float64 {
	if warn == nil || fail == nil || *warn >= *fail {
		return nil
	}
	return warn
}

// strictlyAbove is the lower-bound counterpart of strictlyBelow.
func strictlyAbove(warn, fail *float64) *float64 {
	if warn == nil || fail == nil || *warn <= *fail {
		return nil
	}
	return warn
}

// baselineComparison maps the direction onto the comparison the thresholds use.
func baselineComparison(direction storepb.QualityBaselineDirection) storepb.QualityComparison {
	switch direction {
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_LOWER:
		return storepb.QualityComparison_QUALITY_COMPARISON_LESS_THAN
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH:
		return storepb.QualityComparison_QUALITY_COMPARISON_OUTSIDE_RANGE
	case storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER,
		storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UNSPECIFIED:
		return storepb.QualityComparison_QUALITY_COMPARISON_GREATER_THAN
	default:
		return storepb.QualityComparison_QUALITY_COMPARISON_GREATER_THAN
	}
}

// judgeWithBaseline judges one observation against learned bounds. It needs no
// per-type switch: the check's trend shape supplies the unit, judgedQuantity
// normalizes the observation into it, and applyThresholds does the comparison the
// static path does.
func judgeWithBaseline(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig, obs Observation, stats BaselineStats) ResultState {
	onEmpty := emptyBehavior(config)
	spec, known := ruleTypeSpecFor(ruleType)
	if !known || spec.Trend == nil {
		return ResultState{Status: storepb.QualityStatus_QUALITY_STATUS_ERROR, Thresholds: stats.thresholds(onEmpty)}
	}
	shape := spec.Trend(config)
	thresholds := stats.thresholds(onEmpty)
	// An observation that measured nothing is decided by on_empty, never by a bound:
	// a learned bound would read the zero as a measurement and pass a check whose
	// table, filter or timestamp produced no data at all.
	if status, empty := emptyVerdict(ruleType, spec, obs); empty {
		return ResultState{Status: emptyStatus(onEmpty, status), Thresholds: thresholds}
	}
	observed, ok := judgedQuantity(shape.Unit, obs)
	if !ok {
		return ResultState{
			Status:     emptyStatus(onEmpty, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED),
			Thresholds: thresholds,
		}
	}
	return applyThresholds(observed, thresholds)
}

// emptyVerdict reports that an observation measured nothing, and the verdict
// on_empty produces. Each branch mirrors the static judge of the same type, so the
// two modes agree on what "no data" means:
//
//   - a NULL aggregate and a freshness check with no timestamp have nothing to judge;
//   - a null-percent check with no rows has no denominator;
//   - a count-shaped rule with no rows produced no failures, which its own empty-data
//     setting — not a learned bound — decides;
//   - a row count and a custom statement judge their zero, so they are not empty.
//
// TestLearnedAndStaticAgreeOnEmptyObservations pins the equivalence per type.
func emptyVerdict(ruleType storepb.QualityRuleType, spec ruleTypeSpec, obs Observation) (storepb.QualityStatus, bool) {
	switch {
	case obs.ObservedNull:
		return storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, true
	case ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT && obs.TotalRows == 0:
		return storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, true
	case ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS && obs.MaxTimestamp == nil:
		return storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, true
	case spec.CountsTotal && obs.TotalRows == 0 && obs.FailedRows == 0:
		return storepb.QualityStatus_QUALITY_STATUS_PASS, true
	}
	return storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, false
}

// coldStartResult is the verdict of a BASELINE-mode check that has not collected
// enough history. It never passes: a check whose bound has not been learned has
// verified nothing, and reporting PASS would claim the data was checked against a
// criterion that does not exist.
func coldStartResult(config *storepb.QualityRuleConfig) ResultState {
	return ResultState{
		Status:     storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED,
		Thresholds: &storepb.QualityThresholds{OnEmpty: emptyBehavior(config)},
	}
}

// baselineModeActive reports whether a config asks for learned bounds and its
// rule type can supply them. It is the single predicate the evaluator, the
// validators and the runner agree on.
func baselineModeActive(config *storepb.QualityRuleConfig) bool {
	if ThresholdMode(config) != storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE {
		return false
	}
	spec, ok := ruleTypeSpecForConfig(config)
	return ok && spec.BaselineRefusal == "" && spec.Trend != nil
}

// thresholdsRequired reports whether the config must carry the static bounds its
// type judges with. A baseline-mode check learns them at execution time, so
// demanding one would refuse the only config that mode accepts.
//
// It reads the mode alone, without consulting the spec table: the spec table's own
// validators call this function, and reaching back into the table from its
// initializer would be an initialization cycle. Whether the type may use a
// baseline at all is decided by validateBaselineConfig, which runs first.
func thresholdsRequired(config *storepb.QualityRuleConfig) bool {
	return ThresholdMode(config) != storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE
}

// validateBaselineConfig checks the bound policy. A static check must not carry
// settings nothing reads, and a baseline check must only ask for a direction its
// type can honor.
func validateBaselineConfig(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig) error {
	baseline := config.GetBaseline()
	mode := ThresholdMode(config)
	if mode != storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE {
		if baseline.GetWindowDays() != 0 || baseline.GetMinSamples() != 0 ||
			baseline.GetSensitivity() != storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_UNSPECIFIED ||
			baseline.GetDirection() != storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UNSPECIFIED ||
			baseline.GetResetAfterUnixMs() != 0 {
			return invalidConfig("learned-baseline settings need threshold_mode BASELINE; a static check ignores them")
		}
		return nil
	}
	if reason, ok := SupportsBaseline(ruleType); !ok {
		return invalidConfig("%s cannot learn its bounds: %s", ruleType, reason)
	}
	if windowDays := baseline.GetWindowDays(); windowDays < 0 || windowDays > BaselineMaxWindowDays {
		return invalidConfig("baseline window_days %d is outside the accepted 1-%d range", windowDays, BaselineMaxWindowDays)
	}
	if minSamples := baseline.GetMinSamples(); minSamples != 0 &&
		(minSamples < BaselineMinSamplesFloor || minSamples > BaselineMaxSamples) {
		return invalidConfig("baseline min_samples %d is outside the accepted %d-%d range",
			minSamples, BaselineMinSamplesFloor, BaselineMaxSamples)
	}
	if baseline.GetResetAfterUnixMs() < 0 {
		return invalidConfig("baseline reset_after_unix_ms must not be negative")
	}
	direction := baseline.GetDirection()
	if direction == storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UNSPECIFIED {
		return nil
	}
	shape, ok := baselineTrendShape(ruleType, config)
	if !ok {
		return invalidConfig("%s cannot learn its bounds", ruleType)
	}
	if !shape.TwoSided && direction != storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER {
		return invalidConfig("%s can only get worse in one direction, so its baseline must be UPPER", ruleType)
	}
	return nil
}

// BaselineSample is one stored observation offered to a baseline. It carries the
// raw fields the stored row keeps, so the caller does not have to know in which
// unit the check judges today.
type BaselineSample struct {
	// Observed is the stored measurement; nil is a row that recorded none.
	Observed *float64
	// FailedRows and TotalRows are the counts the observation was derived from,
	// the denominator a PERCENT unit re-derives from.
	FailedRows int64
	TotalRows  int64
}

// BaselineFromHistory derives one check's bounds from the observations it already
// made. It is the single entry point for the runner, the walk-forward replay and
// the editor's preview: all three must reach the same bound from the same window.
func BaselineFromHistory(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig, samples []BaselineSample, options BaselineOptions) (BaselineStats, bool) {
	shape, ok := baselineTrendShape(ruleType, config)
	if !ok {
		return BaselineStats{}, false
	}
	values := make([]float64, 0, len(samples))
	for _, sample := range samples {
		if sample.Observed == nil {
			continue
		}
		value, ok := baselineValue(shape.Unit, *sample.Observed, sample.FailedRows, sample.TotalRows)
		if !ok {
			continue
		}
		values = append(values, value)
	}
	return ResolveBaseline(values, shape.Unit, shape.TwoSided, options)
}

// baselineValue maps one stored measurement onto the unit the current definition
// judges in. It mirrors trendPointValue: a PERCENT unit re-derives the percentage
// from the stored counts, because the stored value is the raw failure count.
func baselineValue(unit TrendUnit, observed float64, failedRows, totalRows int64) (float64, bool) {
	switch unit {
	case TrendUnitPercent:
		if totalRows <= 0 {
			return 0, false
		}
		return float64(failedRows) / float64(totalRows) * 100, true
	case TrendUnitCount, TrendUnitSeconds, TrendUnitNumber:
		return observed, true
	case TrendUnitUnspecified:
		return 0, false
	default:
		return 0, false
	}
}
