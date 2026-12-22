package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestDefaultSettings(t *testing.T) {
	t.Parallel()

	settings := DefaultSettings()
	require.False(t, settings.EnableLLMAnalysis)
	require.Empty(t, settings.LLMProviderProfile)
	require.Empty(t, settings.LLMProviderModel)
	require.True(t, settings.StoreFailureSamples, "failure samples are kept by default")
	require.Equal(t, 20, settings.FailureSampleLimit)
	require.Equal(t, time.Hour, settings.DefaultScheduleInterval)
	require.Equal(t, 10000, settings.DailyExecutionLimit)
	require.Equal(t, 50, settings.DailyColumnAnalysisLimit)
	require.Equal(t, 10000, settings.DailyLLMAnalysisLimit)
	require.Equal(t, 8, settings.LLMConcurrencyLimit)
	require.Equal(t, 50, settings.MaxColumnsPerAnalysis)
	require.False(t, settings.SendSampleValuesToLLM)
	require.Equal(t, DefaultTimeZone, settings.TimeZone, "check time variables default to UTC")
}

func TestSettingsFromProfileDefaultsWhenUnset(t *testing.T) {
	t.Parallel()

	require.Equal(t, DefaultSettings(), SettingsFromProfile(nil))
	require.Equal(t, DefaultSettings(), SettingsFromProfile(&storepb.WorkspaceProfileSetting{}))
}

func TestSettingsFromProfileResolvesExplicitValues(t *testing.T) {
	t.Parallel()

	profile := &storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			EnableLlmAnalysis:        true,
			LlmProviderProfile:       "llm-provider-profiles/fast",
			LlmProviderModel:         "fast-model",
			StoreFailureSamples:      true,
			FailureSampleLimit:       30,
			DefaultScheduleInterval:  durationpb.New(45 * time.Minute),
			DailyExecutionLimit:      500,
			DailyColumnAnalysisLimit: 80,
			DailyLlmAnalysisLimit:    20000,
			LlmConcurrencyLimit:      16,
			MaxColumnsPerAnalysis:    120,
			SendSampleValuesToLlm:    true,
			WeeklyDigest: &storepb.QualityDigestSetting{
				Enabled:   true,
				DayOfWeek: storepb.DayOfWeek_DAY_OF_WEEK_SATURDAY,
				Time:      "07:45",
				Timezone:  "Asia/Shanghai",
			},
			TimeZone: "Asia/Shanghai",
		},
	}

	require.Equal(t, Settings{
		EnableLLMAnalysis:        true,
		LLMProviderProfile:       "llm-provider-profiles/fast",
		LLMProviderModel:         "fast-model",
		StoreFailureSamples:      true,
		FailureSampleLimit:       30,
		DefaultScheduleInterval:  45 * time.Minute,
		DailyExecutionLimit:      500,
		DailyColumnAnalysisLimit: 80,
		DailyLLMAnalysisLimit:    20000,
		LLMConcurrencyLimit:      16,
		MaxColumnsPerAnalysis:    120,
		SendSampleValuesToLLM:    true,
		Digest: DigestSchedule{
			Enabled:  true,
			Day:      time.Saturday,
			Hour:     7,
			Minute:   45,
			Timezone: "Asia/Shanghai",
		},
		TimeZone:                          "Asia/Shanghai",
		QualityAgentRoomRetentionDays:     DefaultQualityAgentRoomRetentionDays,
		QualityAgentEventRetentionDays:    DefaultQualityAgentEventRetentionDays,
		QualityAgentOutboundRetentionDays: DefaultQualityAgentOutboundRetentionDays,
		FileLimits:                        DefaultAgentFileLimits(),
		BaselineDefaults:                  DefaultBaselineDefaults(),
		ReportLimits:                      DefaultAgentReportLimits(),
	}, SettingsFromProfile(profile))
}

// The two LLM limits accept zero (default) and clamp out-of-band stored values to
// the server bounds when read.
func TestSettingsFromProfileClampsTheLLMLimits(t *testing.T) {
	t.Parallel()

	profile := &storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			DailyLlmAnalysisLimit:    MaxDailyLLMAnalysisLimit + 100,
			DailyColumnAnalysisLimit: MaxDailyColumnAnalysisLimit + 100,
			LlmConcurrencyLimit:      MaxLLMConcurrencyLimit + 5,
		},
	}
	settings := SettingsFromProfile(profile)
	require.Equal(t, MaxDailyLLMAnalysisLimit, settings.DailyLLMAnalysisLimit)
	require.Equal(t, MaxDailyColumnAnalysisLimit, settings.DailyColumnAnalysisLimit)
	require.Equal(t, MaxLLMConcurrencyLimit, settings.LLMConcurrencyLimit)

	zero := SettingsFromProfile(&storepb.WorkspaceProfileSetting{DataQuality: &storepb.DataQualitySetting{}})
	require.Equal(t, DefaultDailyLLMAnalysisLimit, zero.DailyLLMAnalysisLimit)
	require.Equal(t, DefaultLLMConcurrencyLimit, zero.LLMConcurrencyLimit)
}

// The settings page writes every boolean explicitly, so a present data_quality
// message means the booleans are authoritative: a false store_failure_samples
// must stay false even though the default is true.
func TestSettingsFromProfileKeepsExplicitlyDisabledBooleans(t *testing.T) {
	t.Parallel()

	profile := &storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{StoreFailureSamples: false},
	}
	settings := SettingsFromProfile(profile)
	require.False(t, settings.StoreFailureSamples)
	require.False(t, settings.EnableLLMAnalysis)
	require.False(t, settings.SendSampleValuesToLLM)
	// Numeric zeros still mean the server default.
	require.Equal(t, 20, settings.FailureSampleLimit)
	require.Equal(t, time.Hour, settings.DefaultScheduleInterval)
}

func TestSettingsFromProfileClampsOutOfRangeValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		dataQuality    *storepb.DataQualitySetting
		wantSample     int
		wantInterval   time.Duration
		wantDailyExec  int
		wantDailyCols  int
		wantMaxColumns int
	}{
		{
			name:        "negative sample limit reads as default",
			dataQuality: &storepb.DataQualitySetting{FailureSampleLimit: -1},
			wantSample:  DefaultFailureSampleLimit, wantInterval: DefaultScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name:        "sample limit above the hard cap is capped",
			dataQuality: &storepb.DataQualitySetting{FailureSampleLimit: 1000},
			wantSample:  MaxFailureSampleLimit, wantInterval: DefaultScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name:        "sample limit at the cap is kept",
			dataQuality: &storepb.DataQualitySetting{FailureSampleLimit: MaxFailureSampleLimit},
			wantSample:  MaxFailureSampleLimit, wantInterval: DefaultScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name:        "interval below the minimum is raised",
			dataQuality: &storepb.DataQualitySetting{DefaultScheduleInterval: durationpb.New(time.Minute)},
			wantSample:  DefaultFailureSampleLimit, wantInterval: MinScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name:        "interval above the maximum is lowered",
			dataQuality: &storepb.DataQualitySetting{DefaultScheduleInterval: durationpb.New(30 * 24 * time.Hour)},
			wantSample:  DefaultFailureSampleLimit, wantInterval: MaxScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name:        "zero interval inside a present message reads as default",
			dataQuality: &storepb.DataQualitySetting{DefaultScheduleInterval: durationpb.New(0)},
			wantSample:  DefaultFailureSampleLimit, wantInterval: DefaultScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name: "negative quotas read as defaults",
			dataQuality: &storepb.DataQualitySetting{
				DailyExecutionLimit:      -10,
				DailyColumnAnalysisLimit: -1,
				MaxColumnsPerAnalysis:    -1,
			},
			wantSample: DefaultFailureSampleLimit, wantInterval: DefaultScheduleInterval,
			wantDailyExec: DefaultDailyExecutionLimit, wantDailyCols: DefaultDailyColumnAnalysisLimit,
			wantMaxColumns: DefaultMaxColumnsPerAnalysis,
		},
		{
			name: "positive quotas are kept",
			dataQuality: &storepb.DataQualitySetting{
				DailyExecutionLimit:      3,
				DailyColumnAnalysisLimit: 4,
				MaxColumnsPerAnalysis:    5,
			},
			wantSample: DefaultFailureSampleLimit, wantInterval: DefaultScheduleInterval,
			wantDailyExec: 3, wantDailyCols: 4, wantMaxColumns: 5,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			settings := SettingsFromProfile(&storepb.WorkspaceProfileSetting{DataQuality: test.dataQuality})
			require.Equal(t, test.wantSample, settings.FailureSampleLimit)
			require.Equal(t, test.wantInterval, settings.DefaultScheduleInterval)
			require.Equal(t, test.wantDailyExec, settings.DailyExecutionLimit)
			require.Equal(t, test.wantDailyCols, settings.DailyColumnAnalysisLimit)
			require.Equal(t, test.wantMaxColumns, settings.MaxColumnsPerAnalysis)
		})
	}
}

func TestSettingsFromProfileKeepsProviderPair(t *testing.T) {
	t.Parallel()

	profile := &storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			LlmProviderProfile: " llm-provider-profiles/fast ",
			LlmProviderModel:   " fast-model ",
		},
	}
	settings := SettingsFromProfile(profile)
	require.Equal(t, "llm-provider-profiles/fast", settings.LLMProviderProfile)
	require.Equal(t, "fast-model", settings.LLMProviderModel)
}

func TestSettingsFromValue(t *testing.T) {
	t.Parallel()

	for _, empty := range []string{"", "   \n\t"} {
		settings, err := settingsFromValue(empty)
		require.NoError(t, err)
		require.Equal(t, DefaultSettings(), settings)
	}

	settings, err := settingsFromValue(`{
		"dataQuality": {
			"enableLlmAnalysis": true,
			"llmProviderProfile": "llm-provider-profiles/fast",
			"llmProviderModel": "fast-model",
			"storeFailureSamples": false,
			"failureSampleLimit": 250,
			"defaultScheduleInterval": "2700s",
			"dailyExecutionLimit": -5,
			"dailyColumnAnalysisLimit": 80,
			"maxColumnsPerAnalysis": 120,
			"sendSampleValuesToLlm": true
		}
	}`)
	require.NoError(t, err)
	require.True(t, settings.EnableLLMAnalysis)
	require.Equal(t, "llm-provider-profiles/fast", settings.LLMProviderProfile)
	require.Equal(t, "fast-model", settings.LLMProviderModel)
	require.False(t, settings.StoreFailureSamples)
	require.Equal(t, MaxFailureSampleLimit, settings.FailureSampleLimit)
	require.Equal(t, 45*time.Minute, settings.DefaultScheduleInterval)
	require.Equal(t, DefaultDailyExecutionLimit, settings.DailyExecutionLimit)
	require.Equal(t, 80, settings.DailyColumnAnalysisLimit)
	require.Equal(t, 120, settings.MaxColumnsPerAnalysis)
	require.True(t, settings.SendSampleValuesToLLM)

	_, err = settingsFromValue(`{"dataQuality":`)
	require.Error(t, err)
}

func TestDigestScheduleFromStore(t *testing.T) {
	t.Parallel()

	// Absent and empty settings resolve to the disabled default, not a zero
	// schedule, so the settings page always has a slot to show: Monday 09:00 UTC.
	want := DigestSchedule{Enabled: false, Day: time.Monday, Hour: 9, Minute: 0, Timezone: "UTC"}
	require.Equal(t, want, DigestScheduleFromStore(nil))
	require.Equal(t, want, DigestScheduleFromStore(&storepb.QualityDigestSetting{}))

	// A stored schedule with an unknown clock or zone must not make the runner
	// fail: the bad value falls back while the rest of the schedule is kept.
	require.Equal(t, DigestSchedule{
		Enabled:  true,
		Day:      time.Thursday,
		Hour:     DefaultDigestHour,
		Minute:   DefaultDigestMinute,
		Timezone: DefaultDigestTimezone,
	}, DigestScheduleFromStore(&storepb.QualityDigestSetting{
		Enabled:   true,
		DayOfWeek: storepb.DayOfWeek_DAY_OF_WEEK_THURSDAY,
		Time:      "25:00",
		Timezone:  "Mars/Olympus",
	}))

	require.Equal(t, DigestSchedule{
		Enabled:  true,
		Day:      time.Sunday,
		Hour:     18,
		Minute:   30,
		Timezone: "Asia/Shanghai",
	}, DigestScheduleFromStore(&storepb.QualityDigestSetting{
		Enabled:   true,
		DayOfWeek: storepb.DayOfWeek_DAY_OF_WEEK_SUNDAY,
		Time:      "18:30",
		Timezone:  " Asia/Shanghai ",
	}))
}

func TestValidateDigestSetting(t *testing.T) {
	t.Parallel()

	valid := &storepb.QualityDigestSetting{
		Enabled:   true,
		DayOfWeek: storepb.DayOfWeek_DAY_OF_WEEK_MONDAY,
		Time:      "09:00",
		Timezone:  "Asia/Shanghai",
	}
	require.NoError(t, ValidateDigestSetting(nil))
	require.NoError(t, ValidateDigestSetting(valid))
	require.NoError(t, ValidateDigestSetting(&storepb.QualityDigestSetting{}))

	for name, setting := range map[string]*storepb.QualityDigestSetting{
		"enabled without a weekday": {Enabled: true, Time: "09:00", Timezone: "UTC"},
		"enabled without a clock":   {Enabled: true, DayOfWeek: storepb.DayOfWeek_DAY_OF_WEEK_MONDAY, Timezone: "UTC"},
		"enabled without a zone":    {Enabled: true, DayOfWeek: storepb.DayOfWeek_DAY_OF_WEEK_MONDAY, Time: "09:00"},
		"bad clock":                 {Time: "9:00"},
		"bad zone":                  {Timezone: "Mars/Olympus"},
	} {
		require.Errorf(t, ValidateDigestSetting(setting), "case %q must be rejected", name)
	}
}

func TestValidateTimeZone(t *testing.T) {
	t.Parallel()

	for _, zone := range []string{"", "UTC", "Asia/Shanghai", "America/New_York"} {
		require.NoError(t, ValidateTimeZone(zone), zone)
	}
	for _, zone := range []string{"Local", "EST", "MST", "Mars/Base", "Asia/Shanghai/Nowhere"} {
		require.Error(t, ValidateTimeZone(zone), zone)
	}
}

// The workspace setting now carries only the runner's global switch; the per-agent
// budgets live on the agent row.
func TestSettingsFromProfileResolvesTheRunnerSwitch(t *testing.T) {
	t.Parallel()

	resolved := SettingsFromProfile(&storepb.WorkspaceProfileSetting{DataQuality: &storepb.DataQualitySetting{
		AgentRunnerEnabled: true,
	}})
	require.True(t, resolved.AgentRunnerEnabled)

	require.False(t, SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{},
	}).AgentRunnerEnabled)
}

// The sandbox switch is a workspace switch: off until an administrator saves it,
// and read back as stored otherwise.
func TestSettingsFromProfileResolvesTheAgentSandboxSwitch(t *testing.T) {
	t.Parallel()

	require.False(t, DefaultSettings().AgentSandboxEnabled)
	require.False(t, SettingsFromProfile(nil).AgentSandboxEnabled)
	require.False(t, SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{},
	}).AgentSandboxEnabled)
	require.True(t, SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{AgentSandboxEnabled: true},
	}).AgentSandboxEnabled)
}

// The file delivery quotas are workspace settings with defaults; an explicit
// value is kept as stored.
func TestSettingsFromProfileResolvesAgentFileLimits(t *testing.T) {
	t.Parallel()

	require.Equal(t, DefaultAgentFileLimits(), DefaultSettings().FileLimits)
	require.Equal(t, DefaultAgentFileLimits(), SettingsFromProfile(nil).FileLimits)
	require.Equal(t, DefaultAgentFileLimits(), SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{},
	}).FileLimits)

	resolved := SettingsFromProfile(&storepb.WorkspaceProfileSetting{DataQuality: &storepb.DataQualitySetting{
		AgentFileMaxBytes:                 1 << 20,
		AgentFileMaxAttachmentsPerMessage: 3,
		AgentFileMaxUploadsPerWake:        2,
		AgentFileDailyFileLimit:           7,
		AgentFileDailyByteLimit:           256 << 20,
	}}).FileLimits
	require.Equal(t, AgentFileLimits{
		MaxBytes: 1 << 20, MaxAttachmentsPerMessage: 3, MaxUploadsPerWake: 2,
		DailyFiles: 7, DailyBytes: 256 << 20,
	}, resolved)
}

// A stored quota outside its range resolves to a bound, never to the raw value:
// the settings row must not be able to smuggle an unbounded upload through.
func TestSettingsFromProfileClampsAgentFileLimits(t *testing.T) {
	t.Parallel()

	above := SettingsFromProfile(&storepb.WorkspaceProfileSetting{DataQuality: &storepb.DataQualitySetting{
		AgentFileMaxBytes:                 MaxAgentFileMaxBytes * 4,
		AgentFileMaxAttachmentsPerMessage: MaxAgentFileMaxAttachments + 1,
		AgentFileMaxUploadsPerWake:        MaxAgentFileMaxUploadsPerWake + 1,
		AgentFileDailyFileLimit:           MaxAgentFileDailyFiles + 1,
		AgentFileDailyByteLimit:           MaxAgentFileDailyBytes * 4,
	}}).FileLimits
	require.Equal(t, AgentFileLimits{
		MaxBytes: MaxAgentFileMaxBytes, MaxAttachmentsPerMessage: MaxAgentFileMaxAttachments,
		MaxUploadsPerWake: MaxAgentFileMaxUploadsPerWake, DailyFiles: MaxAgentFileDailyFiles,
		DailyBytes: MaxAgentFileDailyBytes,
	}, above)

	below := SettingsFromProfile(&storepb.WorkspaceProfileSetting{DataQuality: &storepb.DataQualitySetting{
		AgentFileMaxBytes:       1,
		AgentFileDailyByteLimit: 1,
	}}).FileLimits
	require.Equal(t, MinAgentFileMaxBytes, below.MaxBytes)
	require.Equal(t, MinAgentFileDailyBytes, below.DailyBytes)

	// A non-positive value is the proto "use the default" contract, not a clamp.
	require.Equal(t, DefaultAgentFileLimits(), SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			AgentFileMaxBytes:                 -1,
			AgentFileMaxAttachmentsPerMessage: -1,
			AgentFileMaxUploadsPerWake:        -1,
			AgentFileDailyFileLimit:           -1,
			AgentFileDailyByteLimit:           -1,
		},
	}).FileLimits)
}

// Public report links are a workspace switch too, and the default is off: a
// link is readable by anyone holding it, so an administrator opts in.
func TestSettingsFromProfileResolvesThePublicReportLinkSwitch(t *testing.T) {
	t.Parallel()

	require.False(t, DefaultSettings().ReportPublicLinksEnabled)
	require.False(t, SettingsFromProfile(nil).ReportPublicLinksEnabled)
	require.False(t, SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{},
	}).ReportPublicLinksEnabled)
	require.True(t, SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{ReportPublicLinksEnabled: true},
	}).ReportPublicLinksEnabled)
}

// The report publication quota is a workspace setting with defaults and hard
// ceilings: zero means the default, and an out-of-band value is clamped when read.
func TestSettingsFromProfileResolvesAgentReportLimits(t *testing.T) {
	t.Parallel()

	require.Equal(t, AgentReportLimits{DailyCount: 10, DailyBytes: 32 << 20}, DefaultAgentReportLimits())
	require.Equal(t, DefaultAgentReportLimits(), SettingsFromProfile(nil).ReportLimits)
	require.Equal(t, DefaultAgentReportLimits(), SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{},
	}).ReportLimits)

	explicit := SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{AgentReportDailyCount: 5, AgentReportDailyBytes: 8 << 20},
	})
	require.Equal(t, AgentReportLimits{DailyCount: 5, DailyBytes: 8 << 20}, explicit.ReportLimits)

	clamped := SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			AgentReportDailyCount: MaxAgentReportDailyCount + 10,
			AgentReportDailyBytes: MaxAgentReportDailyBytes + 10,
		},
	})
	require.Equal(t, AgentReportLimits{DailyCount: MaxAgentReportDailyCount, DailyBytes: MaxAgentReportDailyBytes}, clamped.ReportLimits)
	require.Equal(t, int64(MinAgentReportDailyBytes), SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{AgentReportDailyBytes: 1},
	}).ReportLimits.DailyBytes)
}

func TestQualityAgentRetentionDefaultsAndCutoffs(t *testing.T) {
	t.Parallel()

	settings := DefaultSettings()
	require.Equal(t, DefaultQualityAgentRoomRetentionDays, settings.QualityAgentRoomRetentionDays)
	require.Equal(t, DefaultQualityAgentEventRetentionDays, settings.QualityAgentEventRetentionDays)
	require.Equal(t, DefaultQualityAgentOutboundRetentionDays, settings.QualityAgentOutboundRetentionDays)

	now := time.Unix(1_800_000_000, 0).UTC()
	room, event, outbound := settings.QualityAgentRetentionCutoffs(now)
	require.Equal(t, now.Add(-90*24*time.Hour), room)
	require.Equal(t, now.Add(-30*24*time.Hour), event)
	require.Equal(t, now.Add(-30*24*time.Hour), outbound)

	// A stored out-of-band value is clamped, never allowed to erase everything.
	clamped := Settings{
		QualityAgentRoomRetentionDays:     MaxQualityAgentRetentionDays + 100,
		QualityAgentEventRetentionDays:    7,
		QualityAgentOutboundRetentionDays: -1,
	}
	room, event, outbound = clamped.QualityAgentRetentionCutoffs(now)
	require.Equal(t, now.Add(-time.Duration(MaxQualityAgentRetentionDays)*24*time.Hour), room)
	require.Equal(t, now.Add(-7*24*time.Hour), event)
	require.Equal(t, now.Add(-DefaultQualityAgentOutboundRetentionDays*24*time.Hour), outbound)
}

func TestSettingsFromProfileResolvesRetentionFields(t *testing.T) {
	t.Parallel()

	settings := SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			QualityAgentRoomRetentionDays:     120,
			QualityAgentEventRetentionDays:    14,
			QualityAgentOutboundRetentionDays: 10,
		},
	})
	require.Equal(t, 120, settings.QualityAgentRoomRetentionDays)
	require.Equal(t, 14, settings.QualityAgentEventRetentionDays)
	require.Equal(t, 10, settings.QualityAgentOutboundRetentionDays)
}

func TestGuestReadOnlyReadsNeutralAndLegacyFields(t *testing.T) {
	t.Parallel()

	legacy := SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{FeishuGuestReadOnly: true}, //nolint:staticcheck // legacy dual-read
	})
	require.True(t, legacy.GuestReadOnly(), "a stored legacy row keeps its value")

	neutral := SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{ImGuestReadOnly: true},
	})
	require.True(t, neutral.GuestReadOnly())
	require.False(t, SettingsFromProfile(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{},
	}).GuestReadOnly())
}
