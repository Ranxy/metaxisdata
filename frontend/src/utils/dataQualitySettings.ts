import { create } from "@bufbuild/protobuf";
import { DurationSchema } from "@bufbuild/protobuf/wkt";
import {
  type DataQualitySetting,
  DataQualitySettingSchema,
  DayOfWeek,
  QualityBaselineSensitivity,
  QualityDigestSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  durationToSchedule,
  MAX_SCHEDULE_MINUTES,
  MIN_SCHEDULE_MINUTES,
  type ScheduleUnit,
  scheduleMinutes,
  scheduleToDuration,
  type ValidationIssue,
} from "./dataQualityForm";

/**
 * The settings form's pure layer: the editable shape, its conversion to and
 * from `DataQualitySetting`, and the client-side checks.
 *
 * Numbers are strings while being edited (an empty field is not the number 0),
 * and a stored 0 means "use the server default", so the form renders it blank
 * with a hint rather than pretending the default is the configured value.
 */

export const FAILURE_SAMPLE_LIMIT_MAX = 100;
/** The learned-baseline bounds the server enforces. */
export const BASELINE_WINDOW_DAYS_MAX = 90;
export const BASELINE_MIN_SAMPLES_FLOOR = 3;
export const BASELINE_MIN_SAMPLES_MAX = 500;
export const MAX_COLUMNS_PER_ANALYSIS_MAX = 200;
export const DAILY_LLM_ANALYSIS_LIMIT_MAX = 1_000_000;
export const MAX_DAILY_COLUMN_ANALYSIS_LIMIT = 1_000_000;
export const LLM_CONCURRENCY_LIMIT_MAX = 64;

/** The single-file ceiling, in MiB: the sandbox workspace's own read limit. */
export const AGENT_FILE_MAX_MIB = 4;
/** The smallest single-file limit the server accepts, in MiB (64 KiB). */
export const AGENT_FILE_MIN_MIB = 0.0625;
export const AGENT_FILE_MAX_ATTACHMENTS_MAX = 20;
export const AGENT_FILE_MAX_UPLOADS_PER_WAKE_MAX = 20;
export const AGENT_FILE_DAILY_FILE_LIMIT_MAX = 500;
export const AGENT_FILE_DAILY_MIB_MAX = 10 * 1024;
/** The report publication quota ceilings: 50 reports / 256 MiB per rolling day. */
export const AGENT_REPORT_DAILY_COUNT_MAX = 50;
export const AGENT_REPORT_DAILY_MIB_MAX = 256;

const BYTES_PER_MIB = 1024 * 1024;

/** The digest's clock value: a 24-hour "HH:MM". */
export const DIGEST_TIME_PATTERN = /^([01]\d|2[0-3]):[0-5]\d$/;

/** The digest schedule's editable shape. */
export interface WeeklyDigestForm {
  enabled: boolean;
  /** An ISO 8601 weekday; the server rejects UNSPECIFIED while enabled. */
  dayOfWeek: DayOfWeek;
  /** "HH:MM" in `timezone`; a disabled digest may leave it blank. */
  time: string;
  /** An IANA time-zone name; a disabled digest may leave it blank. */
  timezone: string;
}

/**
 * The schedule of a workspace that never configured one. The server resolves a
 * missing digest to the same Monday 09:00 UTC, so the form starts there instead
 * of at an empty field the save would then reject.
 */
const DEFAULT_DIGEST: WeeklyDigestForm = {
  enabled: false,
  dayOfWeek: DayOfWeek.MONDAY,
  time: "09:00",
  timezone: "UTC",
};

/** The ISO 8601 weekdays a digest may be sent on, Monday first. */
export const DIGEST_WEEKDAYS: readonly DayOfWeek[] = [
  DayOfWeek.MONDAY,
  DayOfWeek.TUESDAY,
  DayOfWeek.WEDNESDAY,
  DayOfWeek.THURSDAY,
  DayOfWeek.FRIDAY,
  DayOfWeek.SATURDAY,
  DayOfWeek.SUNDAY,
];

export interface DataQualitySettingsForm {
  enableLlmAnalysis: boolean;
  /** Format: a profile resource name; empty means the first enabled model. */
  llmProviderProfile: string;
  /**
   * The model the quality analyses call, as the provider profile records it.
   * Paired with `llmProviderProfile`: both empty means Auto (the server takes the
   * first enabled model), and setting only half is invalid.
   */
  llmProviderModel: string;
  storeFailureSamples: boolean;
  /** Blank means the server default (20). */
  failureSampleLimit: string;
  defaultSchedule: { value: string; unit: ScheduleUnit };
  /** Blank/0 means the server default. */
  dailyExecutionLimit: string;
  /** Blank/0 means the server default. */
  dailyColumnAnalysisLimit: string;
  /** Blank/0 means the server default (10,000). */
  dailyLlmAnalysisLimit: string;
  /** Blank/0 means the server default (8). */
  llmConcurrencyLimit: string;
  /** Blank/0 means the server default (50); the form caps at 200. */
  maxColumnsPerAnalysis: string;
  /** The single-file limit in MiB; blank/0 means the server default (4 MiB). */
  agentFileMaxMiB: string;
  /** Blank/0 means the server default (5). */
  agentFileMaxAttachmentsPerMessage: string;
  /** Blank/0 means the server default (5). */
  agentFileMaxUploadsPerWake: string;
  /** Blank/0 means the server default (20). */
  agentFileDailyFileLimit: string;
  /** The daily byte budget in MiB; blank/0 means the server default (128 MiB). */
  agentFileDailyMiB: string;
  /** Reports an agent may publish per day; blank/0 means the server default (10). */
  agentReportDailyCount: string;
  /** The default sensitivity a learned-baseline check inherits. */
  baselineSensitivity: QualityBaselineSensitivity;
  /** The default observation window in days; blank/0 means the server default (14). */
  baselineWindowDays: string;
  /** The default minimum observation count; blank/0 means the server default (7). */
  baselineMinSamples: string;
  /** The daily report byte budget in MiB; blank/0 means the default (32 MiB). */
  agentReportDailyMiB: string;
  sendSampleValuesToLlm: boolean;
  /**
   * The IANA zone the time variables resolve in; blank means UTC. The server
   * returns the resolved value, so a workspace that never chose one shows "UTC".
   */
  checkTimeZone: string;
  weeklyDigest: WeeklyDigestForm;
  /**
   * Whether report owners may create anonymous public links. Off by default;
   * turning it off makes every existing link stop working.
   */
  reportPublicLinksEnabled: boolean;
}

/** The form for a workspace's effective setting. */
export function settingsToForm(
  setting: DataQualitySetting | undefined
): DataQualitySettingsForm {
  const digest = setting?.weeklyDigest;
  return {
    enableLlmAnalysis: setting?.enableLlmAnalysis ?? false,
    llmProviderProfile: setting?.llmProviderProfile ?? "",
    llmProviderModel: setting?.llmProviderModel ?? "",
    storeFailureSamples: setting?.storeFailureSamples ?? false,
    failureSampleLimit: numberToInput(setting?.failureSampleLimit),
    defaultSchedule: setting?.defaultScheduleInterval
      ? durationToSchedule(setting.defaultScheduleInterval)
      : { value: "1", unit: "hours" },
    dailyExecutionLimit: numberToInput(setting?.dailyExecutionLimit),
    dailyColumnAnalysisLimit: numberToInput(setting?.dailyColumnAnalysisLimit),
    dailyLlmAnalysisLimit: numberToInput(setting?.dailyLlmAnalysisLimit),
    llmConcurrencyLimit: numberToInput(setting?.llmConcurrencyLimit),
    maxColumnsPerAnalysis: numberToInput(setting?.maxColumnsPerAnalysis),
    agentFileMaxMiB: bytesToMiBInput(setting?.agentFileMaxBytes),
    agentFileMaxAttachmentsPerMessage: numberToInput(
      setting?.agentFileMaxAttachmentsPerMessage
    ),
    agentFileMaxUploadsPerWake: numberToInput(
      setting?.agentFileMaxUploadsPerWake
    ),
    agentFileDailyFileLimit: numberToInput(setting?.agentFileDailyFileLimit),
    agentFileDailyMiB: bytesToMiBInput(setting?.agentFileDailyByteLimit),
    agentReportDailyCount: numberToInput(setting?.agentReportDailyCount),
    baselineSensitivity:
      setting?.defaultBaselineSensitivity ??
      QualityBaselineSensitivity.UNSPECIFIED,
    baselineWindowDays: numberToInput(setting?.defaultBaselineWindowDays),
    baselineMinSamples: numberToInput(setting?.defaultBaselineMinSamples),
    agentReportDailyMiB: bytesToMiBInput(setting?.agentReportDailyBytes),
    sendSampleValuesToLlm: setting?.sendSampleValuesToLlm ?? false,
    // A blank zone is UTC; the field shows that only as a placeholder so an
    // unconfigured workspace is not made to look explicitly configured.
    checkTimeZone: setting?.timeZone ?? "",
    reportPublicLinksEnabled: setting?.reportPublicLinksEnabled ?? false,
    weeklyDigest: {
      enabled: digest?.enabled ?? DEFAULT_DIGEST.enabled,
      // An unset weekday is not a weekday; show the default the server resolves.
      dayOfWeek: digest?.dayOfWeek || DEFAULT_DIGEST.dayOfWeek,
      time: digest?.time || DEFAULT_DIGEST.time,
      timezone: digest?.timezone || DEFAULT_DIGEST.timezone,
    },
  };
}

/** The protobuf setting the save request carries. */
export function formToSetting(
  form: DataQualitySettingsForm
): DataQualitySetting {
  return create(DataQualitySettingSchema, {
    enableLlmAnalysis: form.enableLlmAnalysis,
    llmProviderProfile: form.llmProviderProfile.trim(),
    llmProviderModel: form.llmProviderModel.trim(),
    storeFailureSamples: form.storeFailureSamples,
    failureSampleLimit: inputToInt(form.failureSampleLimit) ?? 0,
    // A blank schedule cannot happen after validation; fall back to one hour so
    // a hand-built form still produces a usable message.
    defaultScheduleInterval:
      scheduleMinutes(form.defaultSchedule) === undefined
        ? create(DurationSchema, { seconds: 3_600n, nanos: 0 })
        : scheduleToDuration(form.defaultSchedule),
    dailyExecutionLimit: inputToInt(form.dailyExecutionLimit) ?? 0,
    dailyColumnAnalysisLimit: inputToInt(form.dailyColumnAnalysisLimit) ?? 0,
    dailyLlmAnalysisLimit: inputToInt(form.dailyLlmAnalysisLimit) ?? 0,
    llmConcurrencyLimit: inputToInt(form.llmConcurrencyLimit) ?? 0,
    maxColumnsPerAnalysis: inputToInt(form.maxColumnsPerAnalysis) ?? 0,
    agentFileMaxBytes: mibInputToBytes(form.agentFileMaxMiB),
    agentFileMaxAttachmentsPerMessage:
      inputToInt(form.agentFileMaxAttachmentsPerMessage) ?? 0,
    agentFileMaxUploadsPerWake:
      inputToInt(form.agentFileMaxUploadsPerWake) ?? 0,
    agentFileDailyFileLimit: inputToInt(form.agentFileDailyFileLimit) ?? 0,
    agentFileDailyByteLimit: mibInputToBytes(form.agentFileDailyMiB),
    agentReportDailyCount: inputToInt(form.agentReportDailyCount) ?? 0,
    defaultBaselineSensitivity: form.baselineSensitivity,
    defaultBaselineWindowDays: inputToInt(form.baselineWindowDays) ?? 0,
    defaultBaselineMinSamples: inputToInt(form.baselineMinSamples) ?? 0,
    agentReportDailyBytes: mibInputToBytes(form.agentReportDailyMiB),
    sendSampleValuesToLlm: form.sendSampleValuesToLlm,
    reportPublicLinksEnabled: form.reportPublicLinksEnabled,
    timeZone: form.checkTimeZone.trim(),
    // The whole `data_quality` field is written on save, so the digest has to be
    // part of the message even when this page did not touch it; otherwise the
    // write would clear a schedule configured elsewhere.
    weeklyDigest: create(QualityDigestSettingSchema, {
      enabled: form.weeklyDigest.enabled,
      dayOfWeek: form.weeklyDigest.dayOfWeek,
      time: form.weeklyDigest.time.trim(),
      timezone: form.weeklyDigest.timezone.trim(),
    }),
  });
}

/** True when the LLM-dependent fields are irrelevant because LLM is off. */
export function llmDisabled(form: DataQualitySettingsForm): boolean {
  return !form.enableLlmAnalysis;
}

/** Whether `zone` names an IANA time zone this runtime knows. */
export function isValidTimeZone(zone: string): boolean {
  const value = zone.trim();
  if (value === "") {
    return false;
  }
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}

/** Every key the settings validation can return lives under this prefix. */
export const SETTINGS_VALIDATION_PREFIX = "dataQualitySettings.validation.";

/**
 * Client-side checks. The server clamps the same bounds again; this is what
 * makes a bad number visible before a round trip.
 */
export function validateSettingsForm(
  form: DataQualitySettingsForm
): ValidationIssue[] {
  const issues: ValidationIssue[] = [];
  const issue = (key: string, params?: Record<string, string | number>) =>
    issues.push({ key: SETTINGS_VALIDATION_PREFIX + key, params });

  const sampleLimit = checkRange(
    form.failureSampleLimit,
    0,
    FAILURE_SAMPLE_LIMIT_MAX
  );
  if (sampleLimit === "invalid") {
    issue("failureSampleLimitInvalid", { max: FAILURE_SAMPLE_LIMIT_MAX });
  }
  const windowDays = checkRange(
    form.baselineWindowDays,
    0,
    BASELINE_WINDOW_DAYS_MAX
  );
  if (windowDays === "invalid") {
    issue("baselineWindowDaysInvalid", { max: BASELINE_WINDOW_DAYS_MAX });
  }
  const minSamples = checkRange(
    form.baselineMinSamples,
    0,
    BASELINE_MIN_SAMPLES_MAX
  );
  const minSamplesValue = inputToInt(form.baselineMinSamples) ?? 0;
  if (
    minSamples === "invalid" ||
    (minSamples === "valid" &&
      minSamplesValue > 0 &&
      minSamplesValue < BASELINE_MIN_SAMPLES_FLOOR)
  ) {
    issue("baselineMinSamplesInvalid", {
      min: BASELINE_MIN_SAMPLES_FLOOR,
      max: BASELINE_MIN_SAMPLES_MAX,
    });
  }
  const schedule = scheduleMinutes(form.defaultSchedule);
  if (
    schedule === undefined ||
    schedule < MIN_SCHEDULE_MINUTES ||
    schedule > MAX_SCHEDULE_MINUTES
  ) {
    issue("scheduleInvalid");
  }
  const execution = checkNonNegative(form.dailyExecutionLimit);
  if (execution === "invalid") {
    issue("dailyExecutionLimitInvalid");
  }
  const columnAnalysis = checkRange(
    form.dailyColumnAnalysisLimit,
    0,
    MAX_DAILY_COLUMN_ANALYSIS_LIMIT
  );
  if (columnAnalysis === "invalid") {
    issue("dailyColumnAnalysisLimitInvalid", {
      max: MAX_DAILY_COLUMN_ANALYSIS_LIMIT,
    });
  }
  const dailyAnalyses = checkRange(
    form.dailyLlmAnalysisLimit,
    0,
    DAILY_LLM_ANALYSIS_LIMIT_MAX
  );
  if (dailyAnalyses === "invalid") {
    issue("dailyLlmAnalysisLimitInvalid", {
      max: DAILY_LLM_ANALYSIS_LIMIT_MAX,
    });
  }
  const concurrency = checkRange(
    form.llmConcurrencyLimit,
    0,
    LLM_CONCURRENCY_LIMIT_MAX
  );
  if (concurrency === "invalid") {
    issue("llmConcurrencyLimitInvalid", { max: LLM_CONCURRENCY_LIMIT_MAX });
  }
  const maxColumns = checkRange(
    form.maxColumnsPerAnalysis,
    0,
    MAX_COLUMNS_PER_ANALYSIS_MAX
  );
  if (maxColumns === "invalid") {
    issue("maxColumnsPerAnalysisInvalid", {
      max: MAX_COLUMNS_PER_ANALYSIS_MAX,
    });
  }
  const singleFile = checkMiBRange(
    form.agentFileMaxMiB,
    AGENT_FILE_MIN_MIB,
    AGENT_FILE_MAX_MIB
  );
  if (singleFile === "invalid") {
    issue("agentFileMaxBytesInvalid", {
      min: AGENT_FILE_MIN_MIB,
      max: AGENT_FILE_MAX_MIB,
    });
  }
  for (const [value, max, key] of [
    [
      form.agentFileMaxAttachmentsPerMessage,
      AGENT_FILE_MAX_ATTACHMENTS_MAX,
      "agentFileMaxAttachmentsPerMessageInvalid",
    ],
    [
      form.agentFileMaxUploadsPerWake,
      AGENT_FILE_MAX_UPLOADS_PER_WAKE_MAX,
      "agentFileMaxUploadsPerWakeInvalid",
    ],
    [
      form.agentFileDailyFileLimit,
      AGENT_FILE_DAILY_FILE_LIMIT_MAX,
      "agentFileDailyFileLimitInvalid",
    ],
  ] as const) {
    if (checkRange(value, 0, max) === "invalid") {
      issue(key, { max });
    }
  }
  const dailyMiB = checkMiBRange(
    form.agentFileDailyMiB,
    1,
    AGENT_FILE_DAILY_MIB_MAX
  );
  if (dailyMiB === "invalid") {
    issue("agentFileDailyByteLimitInvalid", {
      min: 1,
      max: AGENT_FILE_DAILY_MIB_MAX,
    });
  }
  if (
    checkRange(form.agentReportDailyCount, 0, AGENT_REPORT_DAILY_COUNT_MAX) ===
    "invalid"
  ) {
    issue("agentReportDailyCountInvalid", {
      max: AGENT_REPORT_DAILY_COUNT_MAX,
    });
  }
  if (
    checkMiBRange(form.agentReportDailyMiB, 1, AGENT_REPORT_DAILY_MIB_MAX) ===
    "invalid"
  ) {
    issue("agentReportDailyByteLimitInvalid", {
      min: 1,
      max: AGENT_REPORT_DAILY_MIB_MAX,
    });
  }
  // The stored pair is always written with both halves: both blank means Auto,
  // and half a pair is rejected by the server even while LLM analysis is off, so
  // the form refuses it too.
  const providerProfile = form.llmProviderProfile.trim();
  const providerModel = form.llmProviderModel.trim();
  if (providerProfile !== "" && providerModel === "") {
    issue("llmProviderModelRequired");
  }
  if (providerProfile === "" && providerModel !== "") {
    issue("llmProviderProfileRequired");
  }
  validateDigest(form.weeklyDigest, issue);
  const checkTimeZone = form.checkTimeZone.trim();
  if (checkTimeZone !== "" && !isValidTimeZone(checkTimeZone)) {
    issue("checkTimeZoneInvalid");
  }
  return issues;
}

/**
 * The digest checks mirror the server's: a disabled schedule may leave fields
 * blank, an enabled one must name a weekday, a clock time and an IANA zone.
 */
function validateDigest(
  digest: WeeklyDigestForm,
  issue: (key: string, params?: Record<string, string | number>) => void
) {
  if (digest.enabled && !DIGEST_WEEKDAYS.includes(digest.dayOfWeek)) {
    issue("digestDayInvalid");
  }
  const time = digest.time.trim();
  if (time === "") {
    if (digest.enabled) {
      issue("digestTimeRequired");
    }
  } else if (!DIGEST_TIME_PATTERN.test(time)) {
    issue("digestTimeInvalid");
  }
  const timezone = digest.timezone.trim();
  if (timezone === "") {
    if (digest.enabled) {
      issue("digestTimezoneRequired");
    }
  } else if (!isValidTimeZone(timezone)) {
    issue("digestTimezoneInvalid");
  }
}

/** A number field: blank is allowed (server default); anything else is checked. */
type RangeCheck = "empty" | "valid" | "invalid";

function checkRange(value: string, min: number, max: number): RangeCheck {
  const text = value.trim();
  if (text === "") {
    return "empty";
  }
  const parsed = Number(text);
  if (!Number.isInteger(parsed) || parsed < min || parsed > max) {
    return "invalid";
  }
  return "valid";
}

/** A MiB field: blank or 0 is the server default; otherwise within [min, max]. */
function checkMiBRange(value: string, min: number, max: number): RangeCheck {
  const text = value.trim();
  if (text === "") {
    return "empty";
  }
  const parsed = Number(text);
  if (!Number.isFinite(parsed)) {
    return "invalid";
  }
  if (parsed === 0) {
    return "valid";
  }
  return parsed >= min && parsed <= max ? "valid" : "invalid";
}

function checkNonNegative(value: string): RangeCheck {
  const text = value.trim();
  if (text === "") {
    return "empty";
  }
  const parsed = Number(text);
  return Number.isInteger(parsed) && parsed >= 0 ? "valid" : "invalid";
}

/**
 * A byte limit as the MiB the field shows. Zero (or unset) means "server
 * default" and is blank; four decimals keep the 64 KiB minimum exact.
 */
export function bytesToMiBInput(value: bigint | number | undefined): string {
  if (value === undefined || Number(value) <= 0) {
    return "";
  }
  return String(Number((Number(value) / BYTES_PER_MIB).toFixed(4)));
}

/** A MiB field as bytes; blank or zero is the stored "use the default" 0. */
export function mibInputToBytes(value: string): bigint {
  const text = value.trim();
  if (text === "") {
    return 0n;
  }
  const mib = Number(text);
  if (!Number.isFinite(mib) || mib <= 0) {
    return 0n;
  }
  return BigInt(Math.round(mib * BYTES_PER_MIB));
}

/** A stored number as an input value; 0 means "server default" and is blank. */
function numberToInput(value: number | undefined): string {
  return value !== undefined && value > 0 ? String(value) : "";
}

/** An input value as a non-negative integer, or undefined when blank. */
function inputToInt(value: string): number | undefined {
  const text = value.trim();
  if (text === "") {
    return undefined;
  }
  const parsed = Number(text);
  return Number.isInteger(parsed) && parsed >= 0 ? parsed : undefined;
}
