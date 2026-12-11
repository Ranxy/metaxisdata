import { create } from "@bufbuild/protobuf";
import { DurationSchema } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";
import {
  DataQualitySettingSchema,
  DayOfWeek,
  QualityBaselineSensitivity,
  QualityDigestSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  AGENT_FILE_DAILY_FILE_LIMIT_MAX,
  AGENT_FILE_DAILY_MIB_MAX,
  AGENT_FILE_MAX_ATTACHMENTS_MAX,
  AGENT_FILE_MAX_MIB,
  AGENT_FILE_MAX_UPLOADS_PER_WAKE_MAX,
  AGENT_FILE_MIN_MIB,
  AGENT_REPORT_DAILY_COUNT_MAX,
  AGENT_REPORT_DAILY_MIB_MAX,
  bytesToMiBInput,
  DAILY_LLM_ANALYSIS_LIMIT_MAX,
  type DataQualitySettingsForm,
  DIGEST_TIME_PATTERN,
  FAILURE_SAMPLE_LIMIT_MAX,
  formToSetting,
  isValidTimeZone,
  LLM_CONCURRENCY_LIMIT_MAX,
  llmDisabled,
  MAX_COLUMNS_PER_ANALYSIS_MAX,
  MAX_DAILY_COLUMN_ANALYSIS_LIMIT,
  mibInputToBytes,
  SETTINGS_VALIDATION_PREFIX,
  settingsToForm,
  validateSettingsForm,
} from "./dataQualitySettings";

function baseForm(
  overrides: Partial<DataQualitySettingsForm> = {}
): DataQualitySettingsForm {
  return {
    enableLlmAnalysis: false,
    llmProviderProfile: "",
    llmProviderModel: "",
    storeFailureSamples: false,
    failureSampleLimit: "",
    defaultSchedule: { value: "1", unit: "hours" },
    dailyExecutionLimit: "",
    dailyColumnAnalysisLimit: "",
    dailyLlmAnalysisLimit: "",
    llmConcurrencyLimit: "",
    maxColumnsPerAnalysis: "",
    agentFileMaxMiB: "",
    agentFileMaxAttachmentsPerMessage: "",
    agentFileMaxUploadsPerWake: "",
    agentFileDailyFileLimit: "",
    agentFileDailyMiB: "",
    agentReportDailyCount: "",
    agentReportDailyMiB: "",
    baselineSensitivity: QualityBaselineSensitivity.UNSPECIFIED,
    baselineWindowDays: "",
    baselineMinSamples: "",
    sendSampleValuesToLlm: false,
    checkTimeZone: "",
    reportPublicLinksEnabled: false,
    weeklyDigest: {
      enabled: false,
      dayOfWeek: DayOfWeek.MONDAY,
      time: "09:00",
      timezone: "UTC",
    },
    ...overrides,
  };
}

describe("settingsToForm", () => {
  it("uses the subsystem defaults for a workspace with no setting", () => {
    expect(settingsToForm(undefined)).toEqual(baseForm());
  });

  it("maps the stored setting, leaving zeroes blank as 'server default'", () => {
    const form = settingsToForm(
      create(DataQualitySettingSchema, {
        enableLlmAnalysis: true,
        llmProviderProfile: "llmProfiles/p1",
        llmProviderModel: "fast",
        storeFailureSamples: true,
        failureSampleLimit: 20,
        defaultScheduleInterval: create(DurationSchema, {
          seconds: 900n,
          nanos: 0,
        }),
        dailyExecutionLimit: 10000,
        dailyColumnAnalysisLimit: 0,
        dailyLlmAnalysisLimit: 5000,
        llmConcurrencyLimit: 12,
        maxColumnsPerAnalysis: 50,
        agentFileMaxBytes: 2n * 1024n * 1024n,
        agentFileMaxAttachmentsPerMessage: 3,
        agentFileMaxUploadsPerWake: 4,
        agentFileDailyFileLimit: 25,
        agentFileDailyByteLimit: 128n * 1024n * 1024n,
        sendSampleValuesToLlm: true,
        timeZone: "Asia/Shanghai",
      })
    );
    expect(form).toEqual({
      enableLlmAnalysis: true,
      llmProviderProfile: "llmProfiles/p1",
      llmProviderModel: "fast",
      storeFailureSamples: true,
      failureSampleLimit: "20",
      defaultSchedule: { value: "15", unit: "minutes" },
      dailyExecutionLimit: "10000",
      dailyColumnAnalysisLimit: "",
      dailyLlmAnalysisLimit: "5000",
      llmConcurrencyLimit: "12",
      maxColumnsPerAnalysis: "50",
      agentFileMaxMiB: "2",
      agentFileMaxAttachmentsPerMessage: "3",
      agentFileMaxUploadsPerWake: "4",
      agentFileDailyFileLimit: "25",
      agentFileDailyMiB: "128",
      sendSampleValuesToLlm: true,
      checkTimeZone: "Asia/Shanghai",
      reportPublicLinksEnabled: false,
      agentReportDailyCount: "",
      agentReportDailyMiB: "",
      // No learned-bounds default stored: every field stays at "server default".
      baselineSensitivity: QualityBaselineSensitivity.UNSPECIFIED,
      baselineWindowDays: "",
      baselineMinSamples: "",
      // No digest stored yet: show the schedule the server resolves instead.
      weeklyDigest: {
        enabled: false,
        dayOfWeek: DayOfWeek.MONDAY,
        time: "09:00",
        timezone: "UTC",
      },
    });
  });

  it("maps a configured weekly digest", () => {
    const form = settingsToForm(
      create(DataQualitySettingSchema, {
        weeklyDigest: create(QualityDigestSettingSchema, {
          enabled: true,
          dayOfWeek: DayOfWeek.FRIDAY,
          time: "18:30",
          timezone: "Asia/Shanghai",
        }),
      })
    );

    expect(form.weeklyDigest).toEqual({
      enabled: true,
      dayOfWeek: DayOfWeek.FRIDAY,
      time: "18:30",
      timezone: "Asia/Shanghai",
    });
  });

  it("treats an unset weekday as the default one", () => {
    const form = settingsToForm(
      create(DataQualitySettingSchema, {
        weeklyDigest: create(QualityDigestSettingSchema, {
          enabled: false,
          dayOfWeek: DayOfWeek.UNSPECIFIED,
        }),
      })
    );

    expect(form.weeklyDigest.dayOfWeek).toBe(DayOfWeek.MONDAY);
  });
});

describe("formToSetting", () => {
  it("round-trips a stored setting", () => {
    const setting = create(DataQualitySettingSchema, {
      enableLlmAnalysis: true,
      llmProviderProfile: "llmProfiles/p1",
      llmProviderModel: "fast",
      storeFailureSamples: true,
      failureSampleLimit: 20,
      defaultScheduleInterval: create(DurationSchema, {
        seconds: 172_800n,
        nanos: 0,
      }),
      dailyExecutionLimit: 10000,
      dailyColumnAnalysisLimit: 500,
      dailyLlmAnalysisLimit: 5000,
      llmConcurrencyLimit: 12,
      maxColumnsPerAnalysis: 50,
      agentFileMaxBytes: 4n * 1024n * 1024n,
      agentFileMaxAttachmentsPerMessage: 5,
      agentFileMaxUploadsPerWake: 5,
      agentFileDailyFileLimit: 20,
      agentFileDailyByteLimit: 128n * 1024n * 1024n,
      sendSampleValuesToLlm: true,
      timeZone: "Europe/Berlin",
      weeklyDigest: create(QualityDigestSettingSchema, {
        enabled: true,
        dayOfWeek: DayOfWeek.FRIDAY,
        time: "18:30",
        timezone: "Asia/Shanghai",
      }),
    });
    expect(formToSetting(settingsToForm(setting))).toEqual(setting);
  });

  it("always writes the digest, even when this page did not touch it", () => {
    // The whole data_quality field is replaced on save, so a missing digest
    // would clear a schedule configured elsewhere.
    const setting = formToSetting(baseForm());

    expect(setting.weeklyDigest).toEqual(
      create(QualityDigestSettingSchema, {
        enabled: false,
        dayOfWeek: DayOfWeek.MONDAY,
        time: "09:00",
        timezone: "UTC",
      })
    );
  });

  it("trims the digest time and zone", () => {
    const setting = formToSetting(
      baseForm({
        weeklyDigest: {
          enabled: true,
          dayOfWeek: DayOfWeek.SUNDAY,
          time: " 07:05 ",
          timezone: "  Europe/Berlin ",
        },
      })
    );

    expect(setting.weeklyDigest?.time).toBe("07:05");
    expect(setting.weeklyDigest?.timezone).toBe("Europe/Berlin");
  });

  it("trims the check time zone and keeps blank as UTC", () => {
    expect(
      formToSetting(baseForm({ checkTimeZone: "  Asia/Tokyo  " })).timeZone
    ).toBe("Asia/Tokyo");
    expect(formToSetting(baseForm()).timeZone).toBe("");
  });

  it("treats blank numbers as the server default and trims the pair", () => {
    const setting = formToSetting(
      baseForm({
        llmProviderProfile: "  llmProfiles/p2  ",
        llmProviderModel: "  fast  ",
        failureSampleLimit: "",
        dailyExecutionLimit: "",
        dailyColumnAnalysisLimit: "",
        dailyLlmAnalysisLimit: "",
        llmConcurrencyLimit: "",
        maxColumnsPerAnalysis: "",
        agentFileMaxMiB: "",
        agentFileMaxAttachmentsPerMessage: "",
        agentFileMaxUploadsPerWake: "",
        agentFileDailyFileLimit: "",
        agentFileDailyMiB: "",
        agentReportDailyCount: "",
        agentReportDailyMiB: "",
      })
    );
    expect(setting.llmProviderProfile).toBe("llmProfiles/p2");
    expect(setting.llmProviderModel).toBe("fast");
    expect(setting.failureSampleLimit).toBe(0);
    expect(setting.dailyExecutionLimit).toBe(0);
    expect(setting.dailyColumnAnalysisLimit).toBe(0);
    expect(setting.dailyLlmAnalysisLimit).toBe(0);
    expect(setting.llmConcurrencyLimit).toBe(0);
    expect(setting.maxColumnsPerAnalysis).toBe(0);
    expect(setting.agentFileMaxBytes).toBe(0n);
    expect(setting.agentFileMaxAttachmentsPerMessage).toBe(0);
    expect(setting.agentFileMaxUploadsPerWake).toBe(0);
    expect(setting.agentFileDailyFileLimit).toBe(0);
    expect(setting.agentFileDailyByteLimit).toBe(0n);
    expect(setting.defaultScheduleInterval?.seconds).toBe(3_600n);
  });

  it("falls back to one hour when the schedule is unusable", () => {
    const setting = formToSetting(
      baseForm({ defaultSchedule: { value: "", unit: "hours" } })
    );
    expect(setting.defaultScheduleInterval?.seconds).toBe(3_600n);
  });

  it("reports whether the LLM-dependent fields are irrelevant", () => {
    expect(llmDisabled(baseForm())).toBe(true);
    expect(llmDisabled(baseForm({ enableLlmAnalysis: true }))).toBe(false);
  });
});

describe("validateSettingsForm", () => {
  it("accepts every bound's edges and blanks", () => {
    expect(validateSettingsForm(baseForm())).toEqual([]);
    expect(
      validateSettingsForm(
        baseForm({
          failureSampleLimit: String(FAILURE_SAMPLE_LIMIT_MAX),
          maxColumnsPerAnalysis: String(MAX_COLUMNS_PER_ANALYSIS_MAX),
          dailyExecutionLimit: "0",
          dailyColumnAnalysisLimit: String(MAX_DAILY_COLUMN_ANALYSIS_LIMIT),
          dailyLlmAnalysisLimit: String(DAILY_LLM_ANALYSIS_LIMIT_MAX),
          llmConcurrencyLimit: String(LLM_CONCURRENCY_LIMIT_MAX),
          defaultSchedule: { value: "7", unit: "days" },
        })
      )
    ).toEqual([]);
  });

  it("rejects out-of-range numbers", () => {
    const cases: Array<[Partial<DataQualitySettingsForm>, string]> = [
      [{ failureSampleLimit: "-1" }, "failureSampleLimitInvalid"],
      [
        { failureSampleLimit: String(FAILURE_SAMPLE_LIMIT_MAX + 1) },
        "failureSampleLimitInvalid",
      ],
      [{ failureSampleLimit: "1.5" }, "failureSampleLimitInvalid"],
      [{ failureSampleLimit: "many" }, "failureSampleLimitInvalid"],
      [{ dailyExecutionLimit: "-2" }, "dailyExecutionLimitInvalid"],
      [{ dailyColumnAnalysisLimit: "x" }, "dailyColumnAnalysisLimitInvalid"],
      [
        {
          dailyColumnAnalysisLimit: String(MAX_DAILY_COLUMN_ANALYSIS_LIMIT + 1),
        },
        "dailyColumnAnalysisLimitInvalid",
      ],
      [
        { dailyLlmAnalysisLimit: String(DAILY_LLM_ANALYSIS_LIMIT_MAX + 1) },
        "dailyLlmAnalysisLimitInvalid",
      ],
      [{ dailyLlmAnalysisLimit: "1.5" }, "dailyLlmAnalysisLimitInvalid"],
      [
        { llmConcurrencyLimit: String(LLM_CONCURRENCY_LIMIT_MAX + 1) },
        "llmConcurrencyLimitInvalid",
      ],
      [{ llmConcurrencyLimit: "-1" }, "llmConcurrencyLimitInvalid"],
      [
        { maxColumnsPerAnalysis: String(MAX_COLUMNS_PER_ANALYSIS_MAX + 1) },
        "maxColumnsPerAnalysisInvalid",
      ],
    ];
    for (const [overrides, key] of cases) {
      expect(
        validateSettingsForm(baseForm(overrides)).map((issue) => issue.key),
        key
      ).toContain(`${SETTINGS_VALIDATION_PREFIX}${key}`);
    }
  });

  it("keeps the schedule inside 15 minutes - 7 days", () => {
    for (const schedule of [
      { value: "14", unit: "minutes" as const },
      { value: "8", unit: "days" as const },
      { value: "", unit: "hours" as const },
    ]) {
      expect(
        validateSettingsForm(baseForm({ defaultSchedule: schedule })).map(
          (issue) => issue.key
        )
      ).toContain(`${SETTINGS_VALIDATION_PREFIX}scheduleInvalid`);
    }
  });

  it("treats zero and exactly the maximum as valid daily column analyses", () => {
    expect(
      validateSettingsForm(baseForm({ dailyColumnAnalysisLimit: "0" }))
    ).toEqual([]);
    expect(
      validateSettingsForm(
        baseForm({
          dailyColumnAnalysisLimit: String(MAX_DAILY_COLUMN_ANALYSIS_LIMIT),
        })
      )
    ).toEqual([]);
    const issue = validateSettingsForm(
      baseForm({
        dailyColumnAnalysisLimit: String(MAX_DAILY_COLUMN_ANALYSIS_LIMIT + 1),
      })
    ).find(
      (candidate) =>
        candidate.key ===
        `${SETTINGS_VALIDATION_PREFIX}dailyColumnAnalysisLimitInvalid`
    );
    expect(issue?.params).toEqual({ max: MAX_DAILY_COLUMN_ANALYSIS_LIMIT });
  });

  it("checks both new LLM limits", () => {
    const daily = validateSettingsForm(
      baseForm({
        dailyLlmAnalysisLimit: String(DAILY_LLM_ANALYSIS_LIMIT_MAX + 1),
      })
    ).find(
      (candidate) =>
        candidate.key ===
        `${SETTINGS_VALIDATION_PREFIX}dailyLlmAnalysisLimitInvalid`
    );
    expect(daily?.params).toEqual({ max: DAILY_LLM_ANALYSIS_LIMIT_MAX });
    const concurrency = validateSettingsForm(
      baseForm({ llmConcurrencyLimit: "0" })
    );
    expect(concurrency).toEqual([]);
  });

  it("carries the limit in the message parameters", () => {
    const issue = validateSettingsForm(
      baseForm({ failureSampleLimit: "1000" })
    ).find(
      (candidate) =>
        candidate.key ===
        `${SETTINGS_VALIDATION_PREFIX}failureSampleLimitInvalid`
    );
    expect(issue?.params).toEqual({ max: FAILURE_SAMPLE_LIMIT_MAX });
  });

  it("requires a time and an IANA zone once the digest is on", () => {
    const issues = validateSettingsForm(
      baseForm({
        weeklyDigest: {
          enabled: true,
          dayOfWeek: DayOfWeek.MONDAY,
          time: "",
          timezone: "",
        },
      })
    ).map((issue) => issue.key.slice(SETTINGS_VALIDATION_PREFIX.length));

    expect(issues).toContain("digestTimeRequired");
    expect(issues).toContain("digestTimezoneRequired");
  });

  it("accepts blank digest fields while the digest is off", () => {
    expect(
      validateSettingsForm(
        baseForm({
          weeklyDigest: {
            enabled: false,
            dayOfWeek: DayOfWeek.MONDAY,
            time: "",
            timezone: "",
          },
        })
      )
    ).toEqual([]);
  });

  it("allows a blank check time zone and rejects an unknown one", () => {
    expect(validateSettingsForm(baseForm({ checkTimeZone: "" }))).toEqual([]);
    expect(
      validateSettingsForm(baseForm({ checkTimeZone: "Asia/Shanghai" }))
    ).toEqual([]);
    expect(
      validateSettingsForm(baseForm({ checkTimeZone: "Mars/Olympus" })).map(
        (issue) => issue.key
      )
    ).toContain(`${SETTINGS_VALIDATION_PREFIX}checkTimeZoneInvalid`);
  });

  it("rejects a malformed digest time and an unknown zone", () => {
    const issues = validateSettingsForm(
      baseForm({
        weeklyDigest: {
          enabled: false,
          dayOfWeek: DayOfWeek.MONDAY,
          time: "9:00",
          timezone: "Mars/Olympus",
        },
      })
    ).map((issue) => issue.key.slice(SETTINGS_VALIDATION_PREFIX.length));

    expect(issues).toContain("digestTimeInvalid");
    expect(issues).toContain("digestTimezoneInvalid");
  });

  it("rejects a digest with no weekday while it is on", () => {
    const issues = validateSettingsForm(
      baseForm({
        weeklyDigest: {
          enabled: true,
          dayOfWeek: DayOfWeek.UNSPECIFIED,
          time: "09:00",
          timezone: "UTC",
        },
      })
    ).map((issue) => issue.key.slice(SETTINGS_VALIDATION_PREFIX.length));

    expect(issues).toContain("digestDayInvalid");
  });

  it("accepts a configured digest", () => {
    expect(
      validateSettingsForm(
        baseForm({
          weeklyDigest: {
            enabled: true,
            dayOfWeek: DayOfWeek.SUNDAY,
            time: "07:05",
            timezone: "America/Los_Angeles",
          },
        })
      )
    ).toEqual([]);
  });

  it("accepts Auto and rejects half a provider pair", () => {
    expect(validateSettingsForm(baseForm())).toEqual([]);
    expect(
      validateSettingsForm(
        baseForm({
          enableLlmAnalysis: true,
          llmProviderProfile: "llm-provider-profiles/main",
          llmProviderModel: "fast",
        })
      )
    ).toEqual([]);

    // The server stores both halves or neither, even while model assistance is
    // off, so a profile without a model is refused here too.
    for (const enableLlmAnalysis of [true, false]) {
      expect(
        validateSettingsForm(
          baseForm({
            enableLlmAnalysis,
            llmProviderProfile: "llm-provider-profiles/main",
          })
        ).map((issue) => issue.key)
      ).toContain(`${SETTINGS_VALIDATION_PREFIX}llmProviderModelRequired`);
    }

    // The mirror image is refused as well, even though the pickers cannot produce
    // it on their own.
    expect(
      validateSettingsForm(baseForm({ llmProviderModel: "fast" })).map(
        (issue) => issue.key
      )
    ).toContain(`${SETTINGS_VALIDATION_PREFIX}llmProviderProfileRequired`);
  });
});

describe("digest vocabulary", () => {
  it("accepts 24-hour HH:MM only", () => {
    for (const value of ["00:00", "09:05", "23:59"]) {
      expect(DIGEST_TIME_PATTERN.test(value)).toBe(true);
    }
    for (const value of ["", "24:00", "9:00", "09:60", "09:05:00"]) {
      expect(DIGEST_TIME_PATTERN.test(value)).toBe(false);
    }
  });

  it("recognizes IANA zone names and rejects anything else", () => {
    for (const zone of [
      "UTC",
      "Asia/Shanghai",
      "Europe/Berlin",
      "Asia/Tokyo",
    ]) {
      expect(isValidTimeZone(zone)).toBe(true);
    }
    // The browser is more lenient than the server about case (`asia/shanghai`
    // resolves), so the server's own validation stays the authority.
    for (const zone of ["", "Mars/Olympus", "GMT+8"]) {
      expect(isValidTimeZone(zone)).toBe(false);
    }
  });
});

describe("agent file quotas", () => {
  it("shows a byte limit as MiB and keeps the 64 KiB minimum exact", () => {
    expect(bytesToMiBInput(4n * 1024n * 1024n)).toBe("4");
    expect(bytesToMiBInput(128n * 1024n * 1024n)).toBe("128");
    expect(bytesToMiBInput(64n * 1024n)).toBe("0.0625");
    expect(bytesToMiBInput(undefined)).toBe("");
    expect(bytesToMiBInput(0n)).toBe("");
  });

  it("converts the MiB fields back to bytes and treats blank as the default", () => {
    expect(mibInputToBytes("2")).toBe(2n * 1024n * 1024n);
    expect(mibInputToBytes("0.0625")).toBe(64n * 1024n);
    expect(mibInputToBytes(" 128 ")).toBe(128n * 1024n * 1024n);
    expect(mibInputToBytes("")).toBe(0n);
    expect(mibInputToBytes("0")).toBe(0n);
    expect(mibInputToBytes("not a size")).toBe(0n);
  });

  it("writes the MiB fields as bytes and the counts as integers", () => {
    const setting = formToSetting(
      baseForm({
        agentFileMaxMiB: "1.5",
        agentFileMaxAttachmentsPerMessage: "3",
        agentFileMaxUploadsPerWake: "4",
        agentFileDailyFileLimit: "25",
        agentFileDailyMiB: "64",
      })
    );

    expect(setting.agentFileMaxBytes).toBe(1_572_864n);
    expect(setting.agentFileMaxAttachmentsPerMessage).toBe(3);
    expect(setting.agentFileMaxUploadsPerWake).toBe(4);
    expect(setting.agentFileDailyFileLimit).toBe(25);
    expect(setting.agentFileDailyByteLimit).toBe(64n * 1024n * 1024n);
  });

  it("keeps every quota byte-identical when a saved setting is saved untouched", () => {
    // Non-default values, including the 64 KiB minimum, so a MiB field rounded
    // coarser than four decimals or a lost byte shows up as drift.
    const saved = create(DataQualitySettingSchema, {
      agentFileMaxBytes: 64n * 1024n,
      agentFileMaxAttachmentsPerMessage: 3,
      agentFileMaxUploadsPerWake: 4,
      agentFileDailyFileLimit: 25,
      agentFileDailyByteLimit: 192n * 1024n * 1024n,
    });

    const written = formToSetting(settingsToForm(saved));

    expect(written.agentFileMaxBytes).toBe(saved.agentFileMaxBytes);
    expect(written.agentFileMaxAttachmentsPerMessage).toBe(
      saved.agentFileMaxAttachmentsPerMessage
    );
    expect(written.agentFileMaxUploadsPerWake).toBe(
      saved.agentFileMaxUploadsPerWake
    );
    expect(written.agentFileDailyFileLimit).toBe(saved.agentFileDailyFileLimit);
    expect(written.agentFileDailyByteLimit).toBe(saved.agentFileDailyByteLimit);
  });

  it("accepts zero and the documented ceilings", () => {
    expect(
      validateSettingsForm(
        baseForm({
          agentFileMaxMiB: String(AGENT_FILE_MAX_MIB),
          agentFileMaxAttachmentsPerMessage: String(
            AGENT_FILE_MAX_ATTACHMENTS_MAX
          ),
          agentFileMaxUploadsPerWake: String(
            AGENT_FILE_MAX_UPLOADS_PER_WAKE_MAX
          ),
          agentFileDailyFileLimit: String(AGENT_FILE_DAILY_FILE_LIMIT_MAX),
          agentFileDailyMiB: String(AGENT_FILE_DAILY_MIB_MAX),
          agentReportDailyCount: String(AGENT_REPORT_DAILY_COUNT_MAX),
          agentReportDailyMiB: String(AGENT_REPORT_DAILY_MIB_MAX),
        })
      )
    ).toEqual([]);
    expect(
      validateSettingsForm(
        baseForm({
          agentFileMaxMiB: "0",
          agentFileMaxAttachmentsPerMessage: "0",
          agentFileMaxUploadsPerWake: "0",
          agentFileDailyFileLimit: "0",
          agentFileDailyMiB: "0",
          agentReportDailyCount: "0",
          agentReportDailyMiB: "0",
        })
      )
    ).toEqual([]);
    expect(
      validateSettingsForm(
        baseForm({ agentFileMaxMiB: String(AGENT_FILE_MIN_MIB) })
      )
    ).toEqual([]);
  });

  it("refuses a size outside the range and a count past its ceiling", () => {
    const issues = validateSettingsForm(
      baseForm({
        agentFileMaxMiB: "5",
        agentFileMaxAttachmentsPerMessage: "21",
        agentFileMaxUploadsPerWake: "21",
        agentFileDailyFileLimit: "501",
        agentFileDailyMiB: "0.5",
        agentReportDailyCount: "51",
        agentReportDailyMiB: "257",
      })
    ).map((issue) => issue.key);

    expect(issues).toEqual([
      `${SETTINGS_VALIDATION_PREFIX}agentFileMaxBytesInvalid`,
      `${SETTINGS_VALIDATION_PREFIX}agentFileMaxAttachmentsPerMessageInvalid`,
      `${SETTINGS_VALIDATION_PREFIX}agentFileMaxUploadsPerWakeInvalid`,
      `${SETTINGS_VALIDATION_PREFIX}agentFileDailyFileLimitInvalid`,
      `${SETTINGS_VALIDATION_PREFIX}agentFileDailyByteLimitInvalid`,
      `${SETTINGS_VALIDATION_PREFIX}agentReportDailyCountInvalid`,
      `${SETTINGS_VALIDATION_PREFIX}agentReportDailyByteLimitInvalid`,
    ]);
    // The single-file limit may tighten below the sandbox ceiling but not vanish.
    expect(
      validateSettingsForm(baseForm({ agentFileMaxMiB: "0.01" })).map(
        (issue) => issue.key
      )
    ).toContain(`${SETTINGS_VALIDATION_PREFIX}agentFileMaxBytesInvalid`);
  });
});
