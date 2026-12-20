package v1

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dbfactory"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestQualityOwnerID(t *testing.T) {
	t.Parallel()

	ownerID, err := qualityOwnerID("users/7")
	require.NoError(t, err)
	require.NotNil(t, ownerID)
	require.Equal(t, int32(7), *ownerID)

	ownerID, err = qualityOwnerID("")
	require.NoError(t, err)
	require.Nil(t, ownerID, "an empty owner is unassigned, not principal 0")

	_, err = qualityOwnerID("groups/team@example.com")
	require.Error(t, err)

	require.Equal(t, "users/7", formatQualityOwner(qualityTestPtr(int32(7))))
	require.Empty(t, formatQualityOwner(nil))
	require.Empty(t, formatQualityOwner(qualityTestPtr(int32(0))))
}

func TestParseQualityRuleUpdateFieldMapping(t *testing.T) {
	t.Parallel()

	mutedUntil := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	rule := &v1pb.QualityRule{
		Title:         "new title",
		Description:   "new description",
		Dimension:     v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		RuleType:      v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		Target:        &v1pb.QualityTarget{MetaGuid: "instance_1;shop;public;orders", MetaType: v1pb.MetaType_TABLE},
		Config:        &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{Column: "email", MaxNullPct: qualityTestPtr(0.5)}}},
		Severity:      v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		State:         v1pb.QualityRuleState_QUALITY_RULE_STATE_PAUSED,
		FrequencyTier: v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_DAILY,
		Owner:         "users/7",
		Tags:          []string{"pii"},
		MuteUntil:     timestamppb.New(mutedUntil),
	}

	update, err := parseQualityRuleUpdate(rule, []string{
		"title", "description", "dimension", "rule_type", "target", "config",
		"severity", "state", "frequency_tier", "owner", "tags", "mute_until",
	})
	require.NoError(t, err)
	require.True(t, update.DefinitionChanged)
	require.True(t, update.StateChanged)
	require.True(t, update.TargetMoved, "the target mask names a new target")

	require.Equal(t, "new title", *update.Patch.Title)
	require.Equal(t, "new description", *update.Patch.Description)
	require.Equal(t, storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, *update.Patch.Dimension)
	require.Equal(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, *update.Patch.RuleType)
	require.Equal(t, "instance_1;shop;public;orders", *update.Patch.TargetGUID)
	require.Equal(t, storepb.MetaType_TABLE, *update.Patch.TargetType)
	require.NotNil(t, update.Patch.Config)
	require.Equal(t, "email", update.Patch.Config.GetNullPercent().GetColumn())
	require.Equal(t, storepb.QualitySeverity_QUALITY_SEVERITY_ERROR, *update.Patch.Severity)
	require.Equal(t, storepb.QualityRuleState_QUALITY_RULE_STATE_PAUSED, *update.Patch.State)
	require.Equal(t, storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_DAILY, *update.Patch.FrequencyTier)
	require.Equal(t, int32(7), *update.Patch.OwnerID)
	require.Equal(t, []string{"pii"}, *update.Patch.Tags)
	require.Equal(t, mutedUntil, *update.Patch.MuteUntil)
}

// A run-cadence edit is head-only scheduling metadata: it patches the tier without
// flagging a definition change, so the store does not append a rule revision.
func TestParseQualityRuleUpdateFrequencyTierIsHeadOnly(t *testing.T) {
	t.Parallel()

	update, err := parseQualityRuleUpdate(&v1pb.QualityRule{
		FrequencyTier: v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY,
	}, []string{"frequency_tier"})
	require.NoError(t, err)
	require.NotNil(t, update.Patch.FrequencyTier)
	require.Equal(t, storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY, *update.Patch.FrequencyTier)
	require.False(t, update.DefinitionChanged, "the tier is not part of the definition")
	require.False(t, update.StateChanged)
	require.False(t, update.TargetMoved)

	// UNSPECIFIED is valid: it returns the check to the target's own schedule.
	update, err = parseQualityRuleUpdate(&v1pb.QualityRule{}, []string{"frequency_tier"})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_UNSPECIFIED, *update.Patch.FrequencyTier)

	_, err = parseQualityRuleUpdate(&v1pb.QualityRule{
		FrequencyTier: v1pb.QualityFrequencyTier(99),
	}, []string{"frequency_tier"})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestParseQualityRuleUpdateEmptyMaskChangesNothing(t *testing.T) {
	t.Parallel()

	update, err := parseQualityRuleUpdate(&v1pb.QualityRule{Name: "workspaces/ws1/qualityRules/rule1"}, nil)
	require.NoError(t, err)
	require.False(t, update.DefinitionChanged)
	require.False(t, update.StateChanged)
	require.Nil(t, update.Patch.Title)
	require.Nil(t, update.Patch.Config)
}

func TestParseQualityRuleUpdateRejectsUnusableValues(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		rule  *v1pb.QualityRule
		paths []string
	}{
		{
			name:  "archiving is not an update",
			rule:  &v1pb.QualityRule{State: v1pb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED},
			paths: []string{"state"},
		},
		{
			name:  "unspecified state",
			rule:  &v1pb.QualityRule{State: v1pb.QualityRuleState_QUALITY_RULE_STATE_UNSPECIFIED},
			paths: []string{"state"},
		},
		{
			name:  "unspecified severity",
			rule:  &v1pb.QualityRule{Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_UNSPECIFIED},
			paths: []string{"severity"},
		},
		{
			name:  "unspecified dimension",
			rule:  &v1pb.QualityRule{Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED},
			paths: []string{"dimension"},
		},
		{
			name:  "missing target",
			rule:  &v1pb.QualityRule{},
			paths: []string{"target"},
		},
		{
			name:  "missing config",
			rule:  &v1pb.QualityRule{},
			paths: []string{"config"},
		},
		{
			name:  "invalid owner",
			rule:  &v1pb.QualityRule{Owner: "nobody"},
			paths: []string{"owner"},
		},
		{
			name:  "unknown update path",
			rule:  &v1pb.QualityRule{},
			paths: []string{"revision"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseQualityRuleUpdate(testCase.rule, testCase.paths)
			require.Error(t, err)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

func TestParseQualityRuleUpdateClearsOwnerAndMute(t *testing.T) {
	t.Parallel()

	update, err := parseQualityRuleUpdate(&v1pb.QualityRule{}, []string{"owner", "mute_until"})
	require.NoError(t, err)
	require.NotNil(t, update.Patch.OwnerID)
	require.Equal(t, int32(0), *update.Patch.OwnerID, "an empty owner clears the column")
	require.NotNil(t, update.Patch.MuteUntil)
	require.True(t, update.Patch.MuteUntil.IsZero(), "an unset mute clears the column")
}

// An update probes the dry run only when its definition changes: title,
// description, severity, enforcement, state, owner, tags, mute, frequency tier and
// pins are head-only edits and must not flag DefinitionChanged.
func TestParseQualityRuleUpdateDefinitionFlag(t *testing.T) {
	t.Parallel()

	mutedUntil := timestamppb.New(time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC))
	headOnly := []struct {
		name  string
		rule  *v1pb.QualityRule
		paths []string
	}{
		{name: "title", rule: &v1pb.QualityRule{Title: "renamed"}, paths: []string{"title"}},
		{name: "description", rule: &v1pb.QualityRule{Description: "why"}, paths: []string{"description"}},
		{name: "severity", rule: &v1pb.QualityRule{Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR}, paths: []string{"severity"}},
		{name: "enforcement", rule: &v1pb.QualityRule{Enforcement: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK}, paths: []string{"enforcement"}},
		{name: "state", rule: &v1pb.QualityRule{State: v1pb.QualityRuleState_QUALITY_RULE_STATE_PAUSED}, paths: []string{"state"}},
		{name: "owner", rule: &v1pb.QualityRule{Owner: "users/7"}, paths: []string{"owner"}},
		{name: "tags", rule: &v1pb.QualityRule{Tags: []string{"pii"}}, paths: []string{"tags"}},
		{name: "mute_until", rule: &v1pb.QualityRule{MuteUntil: mutedUntil}, paths: []string{"mute_until"}},
		{name: "frequency_tier", rule: &v1pb.QualityRule{FrequencyTier: v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY}, paths: []string{"frequency_tier"}},
		{name: "manual_lock", rule: &v1pb.QualityRule{ManualLock: true}, paths: []string{"manual_lock"}},
		{name: "pinned_fields", rule: &v1pb.QualityRule{PinnedFields: []string{"config"}}, paths: []string{"pinned_fields"}},
	}
	for _, testCase := range headOnly {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			update, err := parseQualityRuleUpdate(testCase.rule, testCase.paths)
			require.NoError(t, err)
			require.False(t, update.DefinitionChanged, "a %s edit is head-only and must not probe", testCase.name)
		})
	}

	definition := []struct {
		name  string
		rule  *v1pb.QualityRule
		paths []string
	}{
		{
			name:  "config",
			rule:  &v1pb.QualityRule{Config: &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCount{RowCount: &v1pb.RowCountConfig{MinRows: qualityTestPtr(int64(1))}}}},
			paths: []string{"config"},
		},
		{name: "rule_type", rule: &v1pb.QualityRule{RuleType: v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT}, paths: []string{"rule_type"}},
		{
			name:  "target",
			rule:  &v1pb.QualityRule{Target: &v1pb.QualityTarget{MetaGuid: "instance_1;shop;public;orders", MetaType: v1pb.MetaType_TABLE}},
			paths: []string{"target"},
		},
		{name: "dimension", rule: &v1pb.QualityRule{Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS}, paths: []string{"dimension"}},
	}
	for _, testCase := range definition {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			update, err := parseQualityRuleUpdate(testCase.rule, testCase.paths)
			require.NoError(t, err)
			require.True(t, update.DefinitionChanged, "a %s edit changes the definition and must probe", testCase.name)
		})
	}
}

func TestMergedQualityRuleDefinition(t *testing.T) {
	t.Parallel()

	current := &store.QualityRuleMessage{
		RuleType:   storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		TargetGUID: "instance_1;shop;public;orders",
		TargetType: storepb.MetaType_TABLE,
		Config:     &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{MinRows: qualityTestPtr(int64(1))}}},
	}
	ruleType, guid, metaType, config := mergedQualityRuleDefinition(current, &store.UpdateQualityRuleMessage{})
	require.Equal(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, ruleType)
	require.Equal(t, current.TargetGUID, guid)
	require.Equal(t, storepb.MetaType_TABLE, metaType)
	require.Equal(t, current.Config, config)

	newType := storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS
	newGUID := "instance_2;shop;public;events"
	newMetaType := storepb.MetaType_MATERIALIZED_VIEW
	newConfig := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Freshness{Freshness: &storepb.FreshnessConfig{TimestampColumn: "updated_at", MaxLagSeconds: 60}}}
	ruleType, guid, metaType, config = mergedQualityRuleDefinition(current, &store.UpdateQualityRuleMessage{
		RuleType:   &newType,
		TargetGUID: &newGUID,
		TargetType: &newMetaType,
		Config:     newConfig,
	})
	require.Equal(t, newType, ruleType)
	require.Equal(t, newGUID, guid)
	require.Equal(t, newMetaType, metaType)
	require.Equal(t, newConfig, config)
}

func TestGroupQualityRulesForManualRun(t *testing.T) {
	t.Parallel()

	rules := []*store.QualityRuleMessage{
		{ID: 1, TargetGUID: "instance_2;shop;public;orders", TargetType: storepb.MetaType_TABLE},
		{ID: 2, TargetGUID: "instance_1;shop;public;orders", TargetType: storepb.MetaType_TABLE},
		{ID: 3, TargetGUID: "instance_2;shop;public;customers", TargetType: storepb.MetaType_TABLE},
		{ID: 4, TargetGUID: "no-instance-segment"},
	}
	groups := groupQualityRulesForManualRun(rules)
	require.Len(t, groups, 3, "the malformed GUID is dropped")
	require.Equal(t, "instance_1", groups[0].instance)
	require.Equal(t, "instance_2", groups[1].instance)
	require.Equal(t, "instance_2;shop;public;customers", groups[1].targetGUID)
	require.Equal(t, "instance_2;shop;public;orders", groups[2].targetGUID)
	require.Len(t, groups[2].rules, 1)
	require.Equal(t, int64(1), groups[2].rules[0].ID)

	require.Empty(t, groupQualityRulesForManualRun(nil))
}

// A manual batch belongs to one target and executes its tasks in order, so all of
// a target's selected checks share one batch, ordered by rule id.
func TestGroupQualityRulesForManualRunKeepsOneBatchPerTarget(t *testing.T) {
	t.Parallel()

	rules := []*store.QualityRuleMessage{
		{ID: 3, TargetGUID: "instance_1;shop;public;orders", TargetType: storepb.MetaType_TABLE},
		{ID: 1, TargetGUID: "instance_1;shop;public;orders", TargetType: storepb.MetaType_TABLE},
		{ID: 2, TargetGUID: "instance_1;shop;public;customers", TargetType: storepb.MetaType_TABLE},
	}
	groups := groupQualityRulesForManualRun(rules)
	require.Len(t, groups, 2)
	require.Equal(t, "instance_1;shop;public;customers", groups[0].targetGUID)
	require.Equal(t, int64(2), groups[0].rules[0].ID)
	require.Equal(t, "instance_1;shop;public;orders", groups[1].targetGUID)
	require.Equal(t, []int64{1, 3}, []int64{groups[1].rules[0].ID, groups[1].rules[1].ID})

	// Same GUID, different object type: the type is part of the target identity,
	// so these are two batches even though the GUID matches.
	typed := []*store.QualityRuleMessage{
		{ID: 1, TargetGUID: "instance_1;shop;public;orders", TargetType: storepb.MetaType_VIEW},
		{ID: 2, TargetGUID: "instance_1;shop;public;orders", TargetType: storepb.MetaType_TABLE},
	}
	groups = groupQualityRulesForManualRun(typed)
	require.Len(t, groups, 2)
	require.Equal(t, storepb.MetaType_TABLE, groups[0].targetType)
	require.Equal(t, storepb.MetaType_VIEW, groups[1].targetType)
}

func TestApplyQualityRuleListFilters(t *testing.T) {
	t.Parallel()

	find := &store.FindQualityRuleMessage{}
	err := applyQualityRuleListFilters(find, &v1pb.ListQualityRulesRequest{
		Parent:     "workspaces/ws1",
		Instance:   "instances/instance_1",
		Database:   "shop",
		Schema:     "public",
		Table:      "orders",
		TargetGuid: "instance_1;shop;public;orders",
		Dimension:  v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
		RuleType:   v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		Severity:   v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		State:      v1pb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED,
		Owner:      "users/7",
		Search:     "orders",
	})
	require.NoError(t, err)
	require.Equal(t, "instance_1", find.Instance)
	require.Equal(t, "shop", find.Database)
	require.Equal(t, "public", find.Schema)
	require.Equal(t, "orders", find.TablePrefix)
	require.Equal(t, "instance_1;shop;public;orders", *find.TargetGUID)
	require.Equal(t, storepb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS, find.Dimension)
	require.Equal(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, find.RuleType)
	require.Equal(t, storepb.QualitySeverity_QUALITY_SEVERITY_ERROR, find.Severity)
	require.Equal(t, storepb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED, find.State)
	require.True(t, find.IncludeArchived, "asking for archived rules must include them")
	require.True(t, find.IncludeDeleted, "archived rules are soft-deleted rows")
	require.Equal(t, int32(7), *find.OwnerID)
	require.False(t, find.OwnerUnassigned, "an owner filter never sets the unassigned flag")
	require.Equal(t, "orders", *find.Search)

	err = applyQualityRuleListFilters(&store.FindQualityRuleMessage{}, &v1pb.ListQualityRulesRequest{Owner: "nobody"})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// A raw instance id is accepted too: the filter is a GUID prefix, and the
	// instance name is merely a convenience spelling of it.
	raw := &store.FindQualityRuleMessage{}
	require.NoError(t, applyQualityRuleListFilters(raw, &v1pb.ListQualityRulesRequest{Instance: "instance_1"}))
	require.Equal(t, "instance_1", raw.Instance)

	// owner_unassigned selects only rules with no owner: the complement of an
	// owner filter, never a second condition.
	unassigned := &store.FindQualityRuleMessage{}
	require.NoError(t, applyQualityRuleListFilters(unassigned, &v1pb.ListQualityRulesRequest{OwnerUnassigned: true}))
	require.True(t, unassigned.OwnerUnassigned)
	require.Nil(t, unassigned.OwnerID)

	// A whitespace-only owner is no owner, so it may accompany the flag.
	blank := &store.FindQualityRuleMessage{}
	require.NoError(t, applyQualityRuleListFilters(blank, &v1pb.ListQualityRulesRequest{Owner: "  ", OwnerUnassigned: true}))
	require.True(t, blank.OwnerUnassigned)
	require.Nil(t, blank.OwnerID)

	err = applyQualityRuleListFilters(&store.FindQualityRuleMessage{}, &v1pb.ListQualityRulesRequest{
		Owner:           "users/7",
		OwnerUnassigned: true,
	})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestApplyQualityExecutionListFilters(t *testing.T) {
	t.Parallel()

	service := &DataQualityService{}
	startAt := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	endAt := startAt.Add(24 * time.Hour)
	find := &store.FindQualityExecutionMessage{}
	err := service.applyQualityExecutionListFilters(t.Context(), find, &v1pb.ListQualityExecutionsRequest{
		Parent:     "workspaces/ws1",
		State:      v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING,
		Outcome:    v1pb.QualityStatus_QUALITY_STATUS_FAIL,
		Trigger:    v1pb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL,
		TargetGuid: "instance_1;shop;public;orders",
		Instance:   "instances/instance_1",
		Run:        "workspaces/ws1/qualityRuns/42",
		StartTime:  timestamppb.New(startAt),
		EndTime:    timestamppb.New(endAt),
		Initiator:  "users/7",
	})
	require.NoError(t, err)
	require.Equal(t, []storepb.QualityExecutionState{storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING}, find.States)
	require.Equal(t, []storepb.QualityStatus{storepb.QualityStatus_QUALITY_STATUS_FAIL}, find.Statuses)
	require.Equal(t, storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL, *find.Trigger)
	require.Equal(t, "instance_1;shop;public;orders", *find.TargetGUID)
	require.Equal(t, "instance_1", *find.InstanceResourceID)
	require.NotNil(t, find.RunID)
	require.Equal(t, int64(42), *find.RunID)
	require.Equal(t, startAt, *find.StartAt)
	require.Equal(t, endAt, *find.EndAt)
	require.Equal(t, int32(7), *find.InitiatorID)

	empty := &store.FindQualityExecutionMessage{}
	require.NoError(t, service.applyQualityExecutionListFilters(t.Context(), empty, &v1pb.ListQualityExecutionsRequest{}))
	require.Empty(t, empty.States)
	require.Empty(t, empty.Statuses)
	require.Nil(t, empty.Trigger)
	require.Nil(t, empty.TargetGUID)
	require.Nil(t, empty.RunID)
	require.Nil(t, empty.InstanceResourceID)
	require.Nil(t, empty.StartAt)
	require.Nil(t, empty.EndAt)
	require.Nil(t, empty.InitiatorID)

	for _, request := range []*v1pb.ListQualityExecutionsRequest{
		{Instance: "not-an-instance-name"},
		{Initiator: "nobody"},
		{State: v1pb.QualityExecutionState(99)},
		{Outcome: v1pb.QualityStatus(99)},
		{Trigger: v1pb.QualityExecutionTrigger(99)},
		{Run: "workspaces/ws1/qualityRuns/not-a-number"},
		{Run: "workspaces/ws1/qualityExecutions/42"},
	} {
		err := service.applyQualityExecutionListFilters(t.Context(), &store.FindQualityExecutionMessage{}, request)
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
}

func TestQualityExecutionIDCollections(t *testing.T) {
	t.Parallel()

	executions := []*store.QualityExecutionMessage{
		{ID: 1, RuleID: 7},
		{ID: 2, RuleID: 7},
		{ID: 3, RuleID: 9},
	}
	require.Equal(t, []int64{7, 9}, qualityExecutionRuleIDs(executions))
	require.Equal(t, []int64{1, 2, 3}, qualityExecutionIDs(executions))
	require.Empty(t, qualityExecutionRuleIDs(nil))
	require.Empty(t, qualityExecutionIDs(nil))
}

func TestQualityRuleProbeSQL(t *testing.T) {
	t.Parallel()

	compiled := dataquality.CompiledQuery{SQL: "SELECT COUNT(*) AS total_rows FROM orders"}
	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_STARROCKS} {
		probe := qualityRuleProbeSQL(&dataquality.ValidatedRule{
			Target:   dataquality.ResolvedTarget{Engine: engine},
			Compiled: compiled,
		})
		require.Contains(t, probe, compiled.SQL)
		require.Contains(t, probe, "LIMIT 0")
	}
	mssqlProbe := qualityRuleProbeSQL(&dataquality.ValidatedRule{
		Target:   dataquality.ResolvedTarget{Engine: storepb.Engine_MSSQL},
		Compiled: compiled,
	})
	require.Contains(t, mssqlProbe, "SELECT TOP 0")
	require.NotContains(t, mssqlProbe, "LIMIT")

	// A CEL rule probes without its locator columns, so the probe SQL is the
	// fallback statement rather than the execution sample.
	probeFallback := dataquality.CompiledQuery{SQL: "SELECT `amount` FROM `shop`.`orders` LIMIT 10"}
	celProbe := qualityRuleProbeSQL(&dataquality.ValidatedRule{
		Target:        dataquality.ResolvedTarget{Engine: storepb.Engine_MYSQL},
		Compiled:      dataquality.CompiledQuery{SQL: "SELECT `id`, `amount` FROM `shop`.`orders` LIMIT 10"},
		ProbeCompiled: &probeFallback,
	})
	require.Contains(t, celProbe, probeFallback.SQL)
	require.NotContains(t, celProbe, "`id`")
	require.Equal(t, probeFallback, qualityRuleProbeQuery(&dataquality.ValidatedRule{
		Compiled:      dataquality.CompiledQuery{SQL: "SELECT `id`, `amount` FROM `shop`.`orders` LIMIT 10"},
		ProbeCompiled: &probeFallback,
	}))
	require.Equal(t, compiled, qualityRuleProbeQuery(&dataquality.ValidatedRule{Compiled: compiled}))
}

func TestPreviewQualityRuleResponse(t *testing.T) {
	t.Parallel()

	validated := &dataquality.ValidatedRule{
		Compiled: dataquality.CompiledQuery{
			SQL:  "SELECT COUNT(*) AS total_rows FROM orders WHERE dt >= $1",
			Args: []any{"2026-01-01"},
		},
	}
	config := &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{Column: "email"}},
		Filter: &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
			{Column: "dt", Op: storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_GTE, Values: []string{"2026-01-01"}},
		}},
	}
	response := previewQualityRuleResponse(config, validated)
	require.Equal(t, validated.Compiled.SQL, response.GetCompiledSql())
	require.Equal(t, []string{"email", "dt"}, response.GetReferencedColumns())
	require.Equal(t, []string{"2026-01-01"}, response.GetParameters())
	require.Empty(t, response.GetReferenceSql(),
		"a rule whose reference shares the target's connection has only one statement")
	require.Empty(t, response.GetReferenceParameters())

	shared := &dataquality.ValidatedRule{
		Compiled: validated.Compiled,
		// A reference that shares the target's connection is folded into the rule's
		// statement, so there is nothing separate to preview.
		Reference: &dataquality.ValidatedReference{Separate: false},
	}
	sharedResponse := previewQualityRuleResponse(config, shared)
	require.Empty(t, sharedResponse.GetReferenceSql())
	require.Empty(t, sharedResponse.GetReferenceParameters())
}

// A reconciliation whose reference needs its own connection previews two
// statements, each with its own bound values.
func TestPreviewQualityRuleResponseReportsTheReferenceStatement(t *testing.T) {
	t.Parallel()

	validated := &dataquality.ValidatedRule{
		Compiled: dataquality.CompiledQuery{
			SQL:  "SELECT COUNT(*) AS left_value FROM orders WHERE dt >= $1",
			Args: []any{"2026-01-01"},
		},
		Reference: &dataquality.ValidatedReference{
			Separate: true,
			Compiled: dataquality.CompiledQuery{
				SQL:  "SELECT SUM(total) AS right_value FROM invoices WHERE status = $1",
				Args: []any{"paid"},
			},
		},
	}
	response := previewQualityRuleResponse(nil, validated)
	require.Equal(t, validated.Compiled.SQL, response.GetCompiledSql())
	require.Equal(t, []string{"2026-01-01"}, response.GetParameters())
	require.Equal(t, validated.Reference.Compiled.SQL, response.GetReferenceSql())
	require.Equal(t, []string{"paid"}, response.GetReferenceParameters())
}

// A reconciliation's reference side is probed with its own engine's LIMIT 0
// wrapper, and there is no second probe when both sides share a connection.
func TestQualityRuleReferenceProbeSQL(t *testing.T) {
	t.Parallel()

	validated := &dataquality.ValidatedRule{
		Reference: &dataquality.ValidatedReference{
			Separate: true,
			Resolution: &dataquality.Resolution{
				Target: dataquality.ResolvedTarget{Engine: storepb.Engine_POSTGRES},
			},
			Compiled: dataquality.CompiledQuery{SQL: "SELECT SUM(total) FROM invoices"},
		},
	}
	probe := qualityRuleReferenceProbeSQL(validated)
	require.Contains(t, probe, "SELECT SUM(total) FROM invoices")
	require.Contains(t, probe, "LIMIT 0")

	require.Empty(t, qualityRuleReferenceProbeSQL(&dataquality.ValidatedRule{
		Reference: &dataquality.ValidatedReference{Separate: false},
	}), "a shared connection has no reference-side statement to probe")
	require.Empty(t, qualityRuleReferenceProbeSQL(&dataquality.ValidatedRule{}))
	require.Empty(t, qualityRuleReferenceProbeSQL(nil))
}

func TestQualityProbeError(t *testing.T) {
	t.Parallel()

	// A dead data source is a configuration problem, not an invalid rule.
	validated := &dataquality.ValidatedRule{Compiled: dataquality.CompiledQuery{
		SQL:  "SELECT COUNT(*) AS total_rows FROM orders WHERE dt >= $1",
		Args: []any{"2026-01-01"},
	}}
	unreachable := qualityProbeError(errors.New("dial tcp 127.0.0.1:3306: connect: connection refused"), validated)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(unreachable))
	require.Contains(t, unreachable.Error(), "unreachable")

	// The SQL text a user wrote is theirs to fix.
	invalid := qualityProbeError(errors.New("the server rejected the statement"), validated)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(invalid))
	// The message names the statement and its bound values so the author can see
	// which parameter the database refused.
	require.Contains(t, invalid.Error(), "SELECT COUNT(*) AS total_rows FROM orders")
	require.Contains(t, invalid.Error(), "2026-01-01")

	// When the probe ran the CEL fallback statement, the error names that statement
	// rather than the execution sample.
	probeFallback := dataquality.CompiledQuery{SQL: "SELECT `amount` FROM `shop`.`orders`"}
	validated.ProbeCompiled = &probeFallback
	invalid = qualityProbeError(errors.New("the server rejected the statement"), validated)
	require.Contains(t, invalid.Error(), "SELECT `amount` FROM `shop`.`orders`")
	require.NotContains(t, invalid.Error(), "COUNT(*)")
}

func TestApplyQualityIssueListFilters(t *testing.T) {
	t.Parallel()

	startAt := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	endAt := startAt.Add(7 * 24 * time.Hour)
	find := &store.FindQualityIssueMessage{}
	err := applyQualityIssueListFilters(find, &v1pb.ListQualityIssuesRequest{
		Parent:     "workspaces/ws1",
		Status:     v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN,
		Severity:   v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL,
		TargetGuid: "instance_1;shop;public;orders",
		StartTime:  timestamppb.New(startAt),
		EndTime:    timestamppb.New(endAt),
	})
	require.NoError(t, err)
	require.Equal(t, []storepb.QualityIssueStatus{storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN}, find.Statuses)
	require.Equal(t, []storepb.QualitySeverity{storepb.QualitySeverity_QUALITY_SEVERITY_CRITICAL}, find.Severities)
	require.Equal(t, "instance_1;shop;public;orders", *find.TargetGUID)
	require.Equal(t, startAt, *find.StartAt)
	require.Equal(t, endAt, *find.EndAt)

	empty := &store.FindQualityIssueMessage{}
	require.NoError(t, applyQualityIssueListFilters(empty, &v1pb.ListQualityIssuesRequest{Parent: "workspaces/ws1"}))
	require.Empty(t, empty.Statuses)
	require.Empty(t, empty.Severities)
	require.Nil(t, empty.TargetGUID)
	require.Nil(t, empty.StartAt)

	err = applyQualityIssueListFilters(&store.FindQualityIssueMessage{}, &v1pb.ListQualityIssuesRequest{
		Status: v1pb.QualityIssueStatus(99),
	})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	err = applyQualityIssueListFilters(&store.FindQualityIssueMessage{}, &v1pb.ListQualityIssuesRequest{
		Severity: v1pb.QualitySeverity(99),
	})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestParseQualityIssueUpdate(t *testing.T) {
	t.Parallel()

	t.Run("resolve via status", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityIssueUpdate(&v1pb.QualityIssue{
			Status: v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED,
		}, false, []string{"status"})
		require.NoError(t, err)
		require.True(t, update.resolve)
		require.False(t, update.acknowledge)
	})

	t.Run("resolve via reason and note", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityIssueUpdate(&v1pb.QualityIssue{
			ResolutionReason: v1pb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_EXPECTED,
			ResolutionNote:   "load test window",
		}, false, []string{"resolution_reason", "resolution_note"})
		require.NoError(t, err)
		require.True(t, update.resolve)
		require.Equal(t, storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_EXPECTED, update.reason)
		require.Equal(t, "load test window", update.note)
	})

	t.Run("acknowledge", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityIssueUpdate(&v1pb.QualityIssue{}, true, []string{"acknowledged"})
		require.NoError(t, err)
		require.True(t, update.acknowledge)
	})

	t.Run("mute and clear mute", func(t *testing.T) {
		t.Parallel()
		mutedUntil := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
		update, err := parseQualityIssueUpdate(&v1pb.QualityIssue{
			MutedUntil: timestamppb.New(mutedUntil),
		}, false, []string{"muted_until"})
		require.NoError(t, err)
		require.NotNil(t, update.mutedUntil)
		require.Equal(t, mutedUntil, *update.mutedUntil)

		update, err = parseQualityIssueUpdate(&v1pb.QualityIssue{}, false, []string{"muted_until"})
		require.NoError(t, err)
		require.NotNil(t, update.mutedUntil)
		require.True(t, update.mutedUntil.IsZero(), "an unset mute clears the column")
	})

	t.Run("empty mask is a no-op", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityIssueUpdate(&v1pb.QualityIssue{}, false, nil)
		require.NoError(t, err)
		require.False(t, update.resolve)
		require.False(t, update.acknowledge)
		require.Nil(t, update.mutedUntil)
	})
}

func TestParseQualityIssueUpdateRejectsIllegalMasks(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		issue        *v1pb.QualityIssue
		acknowledged bool
		paths        []string
	}{
		{
			name:  "status must be RESOLVED",
			issue: &v1pb.QualityIssue{Status: v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN},
			paths: []string{"status"},
		},
		{
			name:  "unknown status",
			issue: &v1pb.QualityIssue{Status: v1pb.QualityIssueStatus(99)},
			paths: []string{"status"},
		},
		{
			name:         "acknowledged=false cannot clear an acknowledgement",
			issue:        &v1pb.QualityIssue{},
			acknowledged: false,
			paths:        []string{"acknowledged"},
		},
		{
			name:  "note requires resolve",
			issue: &v1pb.QualityIssue{ResolutionNote: "note"},
			paths: []string{"resolution_note"},
		},
		{
			name:         "resolve and acknowledge cannot be combined",
			issue:        &v1pb.QualityIssue{Status: v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED},
			acknowledged: true,
			paths:        []string{"status", "acknowledged"},
		},
		{
			name:  "unknown reason",
			issue: &v1pb.QualityIssue{ResolutionReason: v1pb.QualityResolutionReason(99)},
			paths: []string{"resolution_reason"},
		},
		{
			name:  "unknown path",
			issue: &v1pb.QualityIssue{},
			paths: []string{"occurrence_count"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseQualityIssueUpdate(testCase.issue, testCase.acknowledged, testCase.paths)
			require.Error(t, err)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}

	_, err := parseQualityIssueUpdate(nil, false, []string{"status"})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestQualityIssueRuleIDs(t *testing.T) {
	t.Parallel()

	issues := []*store.QualityIssueMessage{
		{RuleID: 7, FirstSeenExecutionID: qualityTestPtr(int64(11)), LastSeenExecutionID: qualityTestPtr(int64(12))},
		{RuleID: 7, FirstSeenExecutionID: qualityTestPtr(int64(12)), LastSeenExecutionID: nil},
		{RuleID: 9, FirstSeenExecutionID: nil, LastSeenExecutionID: qualityTestPtr(int64(11))},
	}
	require.Equal(t, []int64{7, 9}, qualityIssueRuleIDs(issues))
	require.Empty(t, qualityIssueRuleIDs(nil))
}

func TestCheckQualityIssueAcknowledgeable(t *testing.T) {
	t.Parallel()

	require.NoError(t, checkQualityIssueAcknowledgeable(storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN))
	require.NoError(t, checkQualityIssueAcknowledgeable(storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_ACKNOWLEDGED))
	err := checkQualityIssueAcknowledgeable(storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED)
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func TestQualitySuggestionDecision(t *testing.T) {
	t.Parallel()

	accepted, err := qualitySuggestionDecision(v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED)
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, accepted)

	rejected, err := qualitySuggestionDecision(v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED)
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED, rejected)

	for _, decision := range []v1pb.QualitySuggestionStatus{
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		v1pb.QualitySuggestionStatus(99),
	} {
		_, err := qualitySuggestionDecision(decision)
		require.Error(t, err, "decision %v", decision)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
}

func TestApplyQualitySuggestionListFilters(t *testing.T) {
	t.Parallel()

	find := &store.FindQualitySuggestionMessage{}
	err := applyQualitySuggestionListFilters(find, &v1pb.ListQualitySuggestionsRequest{
		Status:     v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Kind:       v1pb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     v1pb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		TargetGuid: "instance_1;shop;public;orders",
		Instance:   "instances/instance_1",
		Database:   " shop ",
		Schema:     "public",
		Table:      " orders ",
	})
	require.NoError(t, err)
	require.Equal(t, []storepb.QualitySuggestionStatus{storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING}, find.Statuses)
	require.Equal(t, []storepb.QualitySuggestionKind{storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT}, find.Kinds)
	require.Equal(t, []storepb.QualitySuggestionSource{storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE}, find.Sources)
	require.Equal(t, "instance_1;shop;public;orders", *find.TargetGUID)
	require.Equal(t, "instance_1", find.Instance, "an instance resource name is accepted as its GUID segment")
	require.Equal(t, "shop", find.Database)
	require.Equal(t, "public", find.Schema)
	require.Equal(t, "orders", find.TablePrefix)

	// A raw instance id is accepted too: the filter is a GUID prefix, and the
	// instance name is merely a convenience spelling of it.
	raw := &store.FindQualitySuggestionMessage{}
	require.NoError(t, applyQualitySuggestionListFilters(raw, &v1pb.ListQualitySuggestionsRequest{Instance: "instance_1"}))
	require.Equal(t, "instance_1", raw.Instance)

	// Every status the queue renders is a filter the list accepts; a value the UI
	// offers but the switch forgets turns the filter into InvalidArgument.
	for _, status := range []v1pb.QualitySuggestionStatus{
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_SUPERSEDED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_WITHDRAWN,
	} {
		scoped := &store.FindQualitySuggestionMessage{}
		require.NoError(t, applyQualitySuggestionListFilters(scoped, &v1pb.ListQualitySuggestionsRequest{Status: status}))
		require.Equal(t, []storepb.QualitySuggestionStatus{storepb.QualitySuggestionStatus(status)}, scoped.Statuses)
	}

	empty := &store.FindQualitySuggestionMessage{}
	require.NoError(t, applyQualitySuggestionListFilters(empty, &v1pb.ListQualitySuggestionsRequest{}))
	require.Empty(t, empty.Statuses)
	require.Empty(t, empty.Kinds)
	require.Empty(t, empty.Sources)
	require.Nil(t, empty.TargetGUID)
	require.Empty(t, empty.Instance)
	require.Empty(t, empty.Database)
	require.Empty(t, empty.Schema)
	require.Empty(t, empty.TablePrefix)

	for name, request := range map[string]*v1pb.ListQualitySuggestionsRequest{
		"status": {Status: v1pb.QualitySuggestionStatus(99)},
		"kind":   {Kind: v1pb.QualitySuggestionKind(99)},
		"source": {Source: v1pb.QualitySuggestionSource(99)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := applyQualitySuggestionListFilters(&store.FindQualitySuggestionMessage{}, request)
			require.Error(t, err)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

// A batch is bounded: an empty one is a mistake and an oversized one would hold
// the request open for too long. Both are refused before any item is attempted.
func TestValidateQualityBatchSize(t *testing.T) {
	t.Parallel()

	require.NoError(t, validateQualityBatchSize(1))
	require.NoError(t, validateQualityBatchSize(qualityBatchRequestLimit))

	for _, count := range []int{0, qualityBatchRequestLimit + 1} {
		err := validateQualityBatchSize(count)
		require.Error(t, err, "count %d", count)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
}

// A batch item either inherits the batch parent (empty) or repeats it exactly;
// anything else would create the rule in a workspace the parent does not name.
func TestQualityBatchItemParentAcceptable(t *testing.T) {
	t.Parallel()

	require.True(t, qualityBatchItemParentAcceptable("workspaces/-", ""))
	require.True(t, qualityBatchItemParentAcceptable("workspaces/-", " workspaces/- "))
	require.True(t, qualityBatchItemParentAcceptable("workspaces/ws1", "workspaces/ws1"))
	require.False(t, qualityBatchItemParentAcceptable("workspaces/-", "workspaces/other"))
	require.False(t, qualityBatchItemParentAcceptable("workspaces/ws1", "workspaces/-"))
}

// A rule created from a suggestion takes the draft's target. The request target
// may be omitted or repeat it; a differing target is refused before the rule is
// built, so the helper is never the thing that silently rewrites a mismatch.
func TestRuleTargetForSuggestionTakesTheDraftsTarget(t *testing.T) {
	t.Parallel()

	rule := &v1pb.QualityRule{
		Title:  "orders row count",
		Target: &v1pb.QualityTarget{MetaGuid: "stale;target", MetaType: v1pb.MetaType_VIEW},
	}
	suggestion := &store.QualitySuggestionMessage{
		TargetGUID: "instance_1;shop;public;orders",
		TargetType: storepb.MetaType_TABLE,
	}
	target := ruleTargetForSuggestion(rule, suggestion)
	require.Equal(t, "instance_1;shop;public;orders", target.GetMetaGuid())
	require.Equal(t, v1pb.MetaType_TABLE, target.GetMetaType())

	// Without a suggestion the request's target is the rule's target.
	require.Same(t, rule.GetTarget(), ruleTargetForSuggestion(rule, nil))

	var missing *v1pb.QualityRule
	require.Nil(t, ruleTargetForSuggestion(missing, nil), "a rule without a target has none to create")
}

// A create-from-suggestion may omit the target (the server fills it from the
// draft) or repeat it, but naming a different target is refused: the editor's
// "change target" must detach the draft instead of silently creating the rule
// elsewhere while accepting it.
func TestValidateRuleTargetAgainstSuggestion(t *testing.T) {
	t.Parallel()

	suggestion := &store.QualitySuggestionMessage{
		TargetGUID: "instance_1;shop;public;orders",
		TargetType: storepb.MetaType_TABLE,
	}
	require.NoError(t, validateRuleTargetAgainstSuggestion(nil, suggestion))
	require.NoError(t, validateRuleTargetAgainstSuggestion(&v1pb.QualityTarget{}, suggestion))
	require.NoError(t, validateRuleTargetAgainstSuggestion(&v1pb.QualityTarget{
		MetaGuid: " instance_1;shop;public;orders ",
		MetaType: v1pb.MetaType_TABLE,
	}, suggestion))
	require.NoError(t, validateRuleTargetAgainstSuggestion(&v1pb.QualityTarget{
		MetaGuid: "instance_1;shop;public;orders",
	}, suggestion), "an omitted meta type is filled from the draft")

	for name, target := range map[string]*v1pb.QualityTarget{
		"other table": {MetaGuid: "instance_1;shop;public;users", MetaType: v1pb.MetaType_TABLE},
		"other type":  {MetaGuid: "instance_1;shop;public;orders", MetaType: v1pb.MetaType_VIEW},
	} {
		err := validateRuleTargetAgainstSuggestion(target, suggestion)
		require.Error(t, err, name)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), name)
	}

	require.NoError(t, validateRuleTargetAgainstSuggestion(
		&v1pb.QualityTarget{MetaGuid: "anything"}, nil),
		"without a suggestion the request target is not compared")
}

// The batch handlers validate the request envelope themselves, so a nil request is
// refused before any store read.
func TestBatchQualityHandlersRequireARequest(t *testing.T) {
	t.Parallel()

	service := &DataQualityService{}
	_, err := service.BatchCreateQualityRules(t.Context(), nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = service.BatchUpdateQualityRules(t.Context(), nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = service.BatchUpdateQualitySuggestions(t.Context(), nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestApplyColumnProfileAndLabelListFilters(t *testing.T) {
	t.Parallel()

	profileFind := &store.FindColumnProfileMessage{}
	applyColumnProfileListFilters(profileFind, &v1pb.ListColumnProfilesRequest{
		TableGuid: "instance_1;shop;public;orders",
		MetaType:  v1pb.MetaType_TABLE,
		Columns:   []string{" email ", "", " id "},
	})
	require.Equal(t, "instance_1;shop;public;orders", *profileFind.TableGUID)
	require.Equal(t, storepb.MetaType_TABLE, *profileFind.TableType)
	require.Equal(t, []string{"email", "id"}, profileFind.ColumnNames)

	labelFind := &store.FindColumnSemanticLabelMessage{}
	applyColumnLabelListFilters(labelFind, &v1pb.ListColumnLabelsRequest{})
	require.Nil(t, labelFind.TableGUID)
	require.Nil(t, labelFind.TableType)
	require.Empty(t, labelFind.ColumnNames)
}

func TestParseUpdateColumnLabel(t *testing.T) {
	t.Parallel()

	accepted, err := parseUpdateColumnLabel(&v1pb.UpdateColumnLabelRequest{
		Parent:    "workspaces/ws1",
		TableGuid: " instance_1;shop;public;orders ",
		MetaType:  v1pb.MetaType_TABLE,
		Column:    " email ",
		Label:     v1pb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_EMAIL,
		Action:    v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT,
	})
	require.NoError(t, err)
	require.Equal(t, "instance_1;shop;public;orders", accepted.tableGUID)
	require.Equal(t, storepb.MetaType_TABLE, accepted.metaType)
	require.Equal(t, "email", accepted.column)
	require.Equal(t, storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_EMAIL, accepted.label)
	require.Equal(t, v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT, accepted.action)

	// CLEAR does not need a label.
	cleared, err := parseUpdateColumnLabel(&v1pb.UpdateColumnLabelRequest{
		TableGuid: "guid",
		MetaType:  v1pb.MetaType_TABLE,
		Column:    "email",
		Action:    v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR,
	})
	require.NoError(t, err)
	require.Equal(t, v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR, cleared.action)

	invalid := []struct {
		name    string
		request *v1pb.UpdateColumnLabelRequest
	}{
		{name: "missing table guid", request: &v1pb.UpdateColumnLabelRequest{MetaType: v1pb.MetaType_TABLE, Column: "c", Action: v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR}},
		{name: "missing meta type", request: &v1pb.UpdateColumnLabelRequest{TableGuid: "guid", Column: "c", Action: v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR}},
		{name: "missing column", request: &v1pb.UpdateColumnLabelRequest{TableGuid: "guid", MetaType: v1pb.MetaType_TABLE, Action: v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR}},
		{name: "unknown action", request: &v1pb.UpdateColumnLabelRequest{TableGuid: "guid", MetaType: v1pb.MetaType_TABLE, Column: "c", Action: v1pb.ColumnLabelAction(99)}},
		{name: "accept without label", request: &v1pb.UpdateColumnLabelRequest{TableGuid: "guid", MetaType: v1pb.MetaType_TABLE, Column: "c", Action: v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT}},
	}
	for _, testCase := range invalid {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseUpdateColumnLabel(testCase.request)
			require.Error(t, err)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

func TestUpdateQualitySuggestionRejectsInvalidName(t *testing.T) {
	t.Parallel()

	// The name is parsed before any store read, so a malformed name is refused
	// without touching the database.
	service := &DataQualityService{}
	_, err := service.UpdateQualitySuggestion(t.Context(), connect.NewRequest(&v1pb.UpdateQualitySuggestionRequest{
		Name:     "qualitySuggestions/suggestion123",
		Decision: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestQualityLLMHandlersRequireARequest(t *testing.T) {
	t.Parallel()

	service := &DataQualityService{}

	_, err := service.SuggestQualityRule(t.Context(), nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = service.SuggestColumnLabels(t.Context(), nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	err = service.ExplainQualityExecution(t.Context(), nil, nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestTrimmedQualityColumns pins the column list normalization the profile request
// applies: blank entries disappear, duplicates collapse, and the input order is
// preserved so the response order matches the request.
func TestTrimmedQualityColumns(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{"a", "b", "c"}, trimmedQualityColumns([]string{" a ", "", "b", "a", " c "}))
	require.Empty(t, trimmedQualityColumns(nil))
}

func TestDryRunNeedsProbe(t *testing.T) {
	t.Parallel()

	require.False(t, dryRunNeedsProbe(storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT),
		"a metadata rule has no SQL to probe and must not open the target database")
	require.True(t, dryRunNeedsProbe(storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK),
		"a group check compiles to SQL and must be probed")
	require.True(t, dryRunNeedsProbe(storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL))
	require.True(t, dryRunNeedsProbe(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT))
}

// TestProbeSavedQualityRule pins the save-time probe contract shared by create and
// a definition-changing update: a metadata rule never opens the data source, a
// missing factory skips the probe, a failed probe is returned, and a saturated
// connection budget is contention rather than a bad rule.
func TestProbeSavedQualityRule(t *testing.T) {
	t.Parallel()

	instance := &store.InstanceMessage{
		ResourceID: "inst-1",
		Metadata: &storepb.Instance{
			MaximumConnections: 1,
			DataSources:        []*storepb.DataSource{{Type: storepb.DataSourceType_ADMIN}},
		},
	}
	validated := &dataquality.ValidatedRule{
		Resolution: &dataquality.Resolution{
			Instance: instance,
			Target:   dataquality.ResolvedTarget{Engine: storepb.Engine_MYSQL},
		},
		Compiled: dataquality.CompiledQuery{SQL: "SELECT COUNT(*) AS failed_rows FROM users"},
	}
	queryRule := storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT

	// Without a factory a focused caller skips the probe; a nil validated rule and
	// a metadata rule compile to nothing to run.
	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	require.NoError(t, (&DataQualityService{stateCfg: stateCfg}).probeSavedQualityRule(t.Context(), queryRule, validated))
	service := &DataQualityService{stateCfg: stateCfg, dbFactory: dbfactory.New(nil)}
	require.NoError(t, service.probeSavedQualityRule(t.Context(), queryRule, nil))
	require.NoError(t, service.probeSavedQualityRule(t.Context(), storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT, validated))

	// A query rule whose instance has no READ_ONLY source fails the probe, and that
	// failure reaches the caller instead of being swallowed.
	err = service.probeSavedQualityRule(t.Context(), queryRule, validated)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// A saturated connection budget skips the probe: contention on the instance is
	// not a defect in the rule being saved.
	hold, ok := stateCfg.TryAcquireInstanceConnection(state.InstanceConnectionRequest{
		InstanceID:         instance.ResourceID,
		MaximumConnections: 1,
		Priority:           state.ConnectionPriorityBackground,
	})
	require.True(t, ok)
	defer hold()
	waitCtx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	require.NoError(t, service.probeSavedQualityRule(waitCtx, queryRule, validated))
}

// TestRequireReadOnlySourceForNewRule pins the create-time configuration check: a
// query rule needs a READ_ONLY source, while a metadata rule needs none; a
// reconciliation needs one on its reference instance too.
func TestRequireReadOnlySourceForNewRule(t *testing.T) {
	t.Parallel()

	withReadOnly := &dataquality.Resolution{Instance: &store.InstanceMessage{
		ResourceID: "instances/ins1",
		Metadata: &storepb.Instance{DataSources: []*storepb.DataSource{
			{Type: storepb.DataSourceType_ADMIN},
			{Type: storepb.DataSourceType_READ_ONLY},
		}},
	}}
	adminOnly := &dataquality.Resolution{Instance: &store.InstanceMessage{
		ResourceID: "instances/ins1",
		Metadata: &storepb.Instance{DataSources: []*storepb.DataSource{
			{Type: storepb.DataSourceType_ADMIN},
		}},
	}}
	rowCount := storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT

	require.NoError(t, requireReadOnlySourceForNewRule(rowCount, &dataquality.ValidatedRule{Resolution: withReadOnly}))

	err := requireReadOnlySourceForNewRule(rowCount, &dataquality.ValidatedRule{Resolution: adminOnly})
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "READ_ONLY")
	require.Contains(t, err.Error(), "rule target")

	// A metadata rule reads no target database, so it needs no data source at all.
	require.NoError(t, requireReadOnlySourceForNewRule(storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		&dataquality.ValidatedRule{Resolution: adminOnly}))

	// A reconciliation needs a READ_ONLY source on the reference instance as well,
	// and the refusal names that instance rather than the target.
	crossTable := storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE
	require.NoError(t, requireReadOnlySourceForNewRule(crossTable, &dataquality.ValidatedRule{
		Resolution: withReadOnly,
		Reference:  &dataquality.ValidatedReference{Resolution: withReadOnly},
	}))
	err = requireReadOnlySourceForNewRule(crossTable, &dataquality.ValidatedRule{
		Resolution: withReadOnly,
		Reference:  &dataquality.ValidatedReference{Resolution: adminOnly},
	})
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "READ_ONLY")
	require.Contains(t, err.Error(), "reference instance")

	// The target is checked first, so a target without a source is still reported
	// as the target's problem.
	err = requireReadOnlySourceForNewRule(crossTable, &dataquality.ValidatedRule{
		Resolution: adminOnly,
		Reference:  &dataquality.ValidatedReference{Resolution: withReadOnly},
	})
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "rule target")
}

// A reconciliation whose reference needs a second connection on the target's own
// instance cannot run when that instance allows only one connection: the batch holds
// the only slot for its whole query phase. It is refused at save time instead of being
// skipped forever.
func TestRequireReferenceConnectionBudget(t *testing.T) {
	t.Parallel()

	single := &dataquality.Resolution{Instance: &store.InstanceMessage{
		ResourceID: "instances/ins1",
		Metadata:   &storepb.Instance{MaximumConnections: 1},
	}}
	roomy := &dataquality.Resolution{Instance: &store.InstanceMessage{
		ResourceID: "instances/ins1",
		Metadata:   &storepb.Instance{MaximumConnections: 2},
	}}
	otherInstance := &dataquality.Resolution{Instance: &store.InstanceMessage{
		ResourceID: "instances/ins2",
		Metadata:   &storepb.Instance{MaximumConnections: 1},
	}}

	require.NoError(t, requireReferenceConnectionBudget(&dataquality.ValidatedRule{
		Resolution: roomy,
		Reference:  &dataquality.ValidatedReference{Separate: true, Resolution: roomy},
	}))
	require.NoError(t, requireReferenceConnectionBudget(&dataquality.ValidatedRule{
		Resolution: single,
		Reference:  &dataquality.ValidatedReference{Separate: true, Resolution: otherInstance},
	}), "another instance has its own connection budget")
	require.NoError(t, requireReferenceConnectionBudget(&dataquality.ValidatedRule{
		Resolution: single,
		Reference:  &dataquality.ValidatedReference{Separate: false, Resolution: single},
	}), "a shared connection needs no second slot")
	require.NoError(t, requireReferenceConnectionBudget(&dataquality.ValidatedRule{Resolution: single}),
		"a rule that is not a reconciliation has no reference")

	err := requireReferenceConnectionBudget(&dataquality.ValidatedRule{
		Resolution: single,
		Reference:  &dataquality.ValidatedReference{Separate: true, Resolution: single},
	})
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "at least 2")
}

// The reference's display path is a snapshot the service owns: a caller that omits it
// (an API client) gets the resolved path written back so the editor can show where the
// reference lives.
func TestNormalizeReconciliationReferencePath(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_CrossTable{
		CrossTable: &storepb.CrossTableConfig{
			Reference: &storepb.CrossTableReference{
				MetaGuid: "instances/ins2;warehouse;public;customers",
				MetaType: storepb.MetaType_TABLE,
			},
		},
	}}
	path := &storepb.QualityTargetPath{
		Instance: "instances/ins2", Database: "warehouse", Schema: "public", Object: "customers",
	}
	validated := &dataquality.ValidatedRule{Reference: &dataquality.ValidatedReference{
		Resolution: &dataquality.Resolution{Target: dataquality.ResolvedTarget{
			Target: dataquality.Target{Path: path},
		}},
	}}
	require.True(t, normalizeReconciliationReferencePath(config, validated))
	require.Equal(t, path, config.GetCrossTable().GetReference().GetPath())
	require.False(t, normalizeReconciliationReferencePath(config, validated), "a normalized path is not a change")

	// A different resolved place replaces the stale snapshot.
	moved := &storepb.QualityTargetPath{
		Instance: "instances/ins2", Database: "warehouse", Schema: "public", Object: "customers_v2",
	}
	validated.Reference.Resolution.Target.Path = moved
	require.True(t, normalizeReconciliationReferencePath(config, validated))
	require.Equal(t, moved, config.GetCrossTable().GetReference().GetPath())

	require.False(t, normalizeReconciliationReferencePath(&storepb.QualityRuleConfig{}, validated))
}

// A preview's reference-side probe opens the reference instance's READ_ONLY source
// and reports a missing one as a configuration mistake that names the reference,
// not as an invalid rule.
func TestProbeQualityStatementReferenceNeedsReadOnlySource(t *testing.T) {
	t.Parallel()

	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	service := &DataQualityService{stateCfg: stateCfg, dbFactory: dbfactory.New(nil)}
	adminOnly := &store.InstanceMessage{
		ResourceID: "instances/ins2",
		Metadata: &storepb.Instance{DataSources: []*storepb.DataSource{
			{Type: storepb.DataSourceType_ADMIN},
		}},
	}
	validated := &dataquality.ValidatedRule{
		Resolution: &dataquality.Resolution{
			Instance: adminOnly,
			Target:   dataquality.ResolvedTarget{Engine: storepb.Engine_POSTGRES},
		},
		Reference: &dataquality.ValidatedReference{
			Separate:   true,
			Resolution: &dataquality.Resolution{Instance: adminOnly, Target: dataquality.ResolvedTarget{Engine: storepb.Engine_POSTGRES}},
			Compiled:   dataquality.CompiledQuery{SQL: "SELECT SUM(total) FROM billing.invoices"},
		},
	}
	err = service.probeQualityStatement(t.Context(), validated, true)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "reference")
	require.Contains(t, err.Error(), "READ_ONLY")
}

// A dry run and a profile open a target driver on the user's behalf, so they wait
// for one of the instance's connection slots instead of bypassing the budget the
// runners share.
func TestAcquireQualityConnectionSharesTheInstanceBudget(t *testing.T) {
	t.Parallel()

	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	service := &DataQualityService{stateCfg: stateCfg}
	instance := &store.InstanceMessage{
		ResourceID: "inst-1",
		Metadata:   &storepb.Instance{MaximumConnections: 1},
	}
	request := state.InstanceConnectionRequest{
		InstanceID:         instance.ResourceID,
		MaximumConnections: 1,
		Priority:           state.ConnectionPriorityBackground,
	}
	hold, ok := stateCfg.TryAcquireInstanceConnection(request)
	require.True(t, ok)

	_, err = service.acquireQualityConnection(context.Background(), instance, "the dry run", 10*time.Millisecond)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	hold()
	release, err := service.acquireQualityConnection(context.Background(), instance, "the dry run", time.Second)
	require.NoError(t, err)
	release()

	_, err = service.acquireQualityConnection(context.Background(), nil, "the dry run", time.Second)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

// Enforcement is behavior, not definition: it has to reach the store patch without
// bumping the revision, and an explicit mask path cannot mean "leave it alone".
func TestParseQualityRuleUpdateEnforcementIsHeadOnly(t *testing.T) {
	t.Parallel()

	update, err := parseQualityRuleUpdate(&v1pb.QualityRule{
		Enforcement: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK,
	}, []string{"enforcement"})
	require.NoError(t, err)
	require.NotNil(t, update.Patch.Enforcement)
	require.Equal(t, storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK, *update.Patch.Enforcement)
	require.False(t, update.DefinitionChanged, "enforcement is not part of the definition")

	_, err = parseQualityRuleUpdate(&v1pb.QualityRule{}, []string{"enforcement"})
	require.Error(t, err, "an explicit enforcement mask path needs a value")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = parseQualityRuleUpdate(&v1pb.QualityRule{
		Enforcement: v1pb.QualityRuleEnforcement(99),
	}, []string{"enforcement"})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// A rule created without an opinion about enforcement must not be able to block a
// pipeline, which is also what keeps every pre-existing rule harmless on upgrade.
func TestCreateEnforcementDefaultsToWarnOnly(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		requested v1pb.QualityRuleEnforcement
		want      storepb.QualityRuleEnforcement
	}{
		{
			name:      "unspecified reads as warn only",
			requested: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_UNSPECIFIED,
			want:      storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY,
		},
		{
			name:      "warn only stays warn only",
			requested: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY,
			want:      storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY,
		},
		{
			name:      "block stays block",
			requested: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK,
			want:      storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			enforcement, err := qualityEnforcementFromV1(testCase.requested)
			require.NoError(t, err)
			require.Equal(t, testCase.want, enforcement)
		})
	}
}
