import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import ColumnSelect from "@/components/common/ColumnSelect.vue";
import UserSelect from "@/components/common/UserSelect.vue";
import RuleConfigForm from "@/components/data-quality/RuleConfigForm.vue";
import RuleFilterEditor from "@/components/data-quality/RuleFilterEditor.vue";
import { Select } from "@/components/ui/select";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { useInstanceStore } from "@/store/modules/instance";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  AcceptedValuesConfigSchema,
  AggregateConfigSchema,
  QualityAggregateFunction,
  QualityComparison,
  QualityDimension,
  QualityEmptyBehavior,
  QualityFilterOperator,
  QualityFrequencyTier,
  type QualityRule,
  type QualityRuleConfig,
  QualityRuleConfigSchema,
  QualityRuleEnforcement,
  QualityRuleSamplingSchema,
  QualityRuleSchema,
  QualityRuleState,
  QualityRuleTemplateSchema,
  QualityRuleTrendSchema,
  QualityRuleType,
  QualitySeverity,
  QualityStandardCode,
  QualitySuggestionKind,
  QualitySuggestionSchema,
  QualitySuggestionStatus,
  QualityTargetPathSchema,
  QualityTargetSchema,
  QualityThresholdSuggestionMethod,
  QualityThresholdSuggestionSchema,
  QualityThresholdsSchema,
  QualityTrendUnit,
  RowCountChangeConfigSchema,
  RowCountConfigSchema,
  SegmentCheckConfigSchema,
  StandardCodeConfigSchema,
  UniqueConfigSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import { InstanceSchema } from "@/types/proto-es/v1/instance_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { qualityRuleTypeKey } from "@/utils/dataQuality";
import type { TargetColumnDetail } from "@/utils/dataQualityForm";
import TargetRuleComposer from "./TargetRuleComposer.vue";

// Radix opens a select on pointerdown and calls pointer-capture APIs that jsdom
// does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};

const mocks = vi.hoisted(() => ({
  createQualityRule: vi.fn(),
  updateQualityRule: vi.fn(),
  previewQualityRule: vi.fn(),
  getQualityRuleTrend: vi.fn(),
  getQualityTarget: vi.fn(),
  listAllMetadata: vi.fn(),
  getMetadata: vi.fn(),
  listAllQualityRuleTemplates: vi.fn(),
  createQualityRuleTemplate: vi.fn(),
  updateQualityRuleTemplate: vi.fn(),
  deleteQualityRuleTemplate: vi.fn(),
}));

vi.mock("@/api/data-quality", () => ({
  createQualityRule: mocks.createQualityRule,
  updateQualityRule: mocks.updateQualityRule,
  previewQualityRule: mocks.previewQualityRule,
  getQualityRuleTrend: mocks.getQualityRuleTrend,
  getQualityTarget: mocks.getQualityTarget,
  listAllQualityRuleTemplates: mocks.listAllQualityRuleTemplates,
  createQualityRuleTemplate: mocks.createQualityRuleTemplate,
  updateQualityRuleTemplate: mocks.updateQualityRuleTemplate,
  deleteQualityRuleTemplate: mocks.deleteQualityRuleTemplate,
}));

vi.mock("@/api/database", () => ({
  listAllMetadata: mocks.listAllMetadata,
  getMetadata: mocks.getMetadata,
}));

const TABLE = "inst1;db1;public;orders";
const CREATED = "workspaces/ws/qualityRules/rule-1";
const SUGGESTION = "workspaces/ws/qualitySuggestions/draft-1";
const TARGET_LABEL = "prod · shop · public · orders";

const PERMISSIONS = [
  "metaxisdata.dataQuality.rules.create",
  "metaxisdata.dataQuality.rules.update",
  "metaxisdata.dataQuality.rules.run",
];

function label(key: string, params: Record<string, unknown> = {}): string {
  return i18n.global.t(key, params);
}

/** Every control in the dialog lives in a portal on `document.body`. */
function dialogButton(text: string): HTMLElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLElement>('[role="dialog"] button'),
  ].find((button) => button.textContent?.trim() === text);
}

function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

/** The check-type entries of the left catalogue, in render order. */
function typeButtons(): HTMLElement[] {
  return [
    ...document.body.querySelectorAll<HTMLElement>(
      '[role="dialog"] [data-rule-type]'
    ),
  ];
}

/** The check name a catalogue entry renders as (the description is beneath it). */
function typeButtonLabel(button: HTMLElement): string {
  return button.querySelector("span")?.textContent?.trim() ?? "";
}

/** The catalogue entry a check type renders as. */
function typeButton(ruleType: QualityRuleType): HTMLElement | undefined {
  return (
    document.body.querySelector<HTMLElement>(
      `[role="dialog"] [data-rule-type="${ruleType}"]`
    ) ?? undefined
  );
}

/** A stored rule as the page hands it to the composer for editing. */
function ruleFixture(
  options: {
    title?: string;
    ruleType?: QualityRuleType;
    state?: QualityRuleState;
    enforcement?: QualityRuleEnforcement;
    frequencyTier?: QualityFrequencyTier;
    owner?: string;
    tags?: string[];
    minRows?: bigint;
    column?: string;
    config?: QualityRule["config"];
  } = {}
): QualityRule {
  const ruleType = options.ruleType ?? QualityRuleType.ROW_COUNT;
  const config =
    ruleType === QualityRuleType.UNIQUE
      ? {
          case: "unique" as const,
          value: create(UniqueConfigSchema, {
            column: options.column ?? "email",
          }),
        }
      : {
          case: "rowCount" as const,
          value: create(RowCountConfigSchema, {
            minRows: options.minRows ?? 1n,
          }),
        };
  return create(QualityRuleSchema, {
    name: CREATED,
    title: options.title ?? "Orders have rows",
    description: "The fact table should not go empty.",
    ruleType,
    state: options.state ?? QualityRuleState.ENABLED,
    frequencyTier: options.frequencyTier ?? QualityFrequencyTier.UNSPECIFIED,
    severity: QualitySeverity.ERROR,
    owner: options.owner ?? "",
    tags: options.tags ?? [],
    target: create(QualityTargetSchema, {
      metaGuid: TABLE,
      metaType: MetaType.TABLE,
      path: create(QualityTargetPathSchema, {
        instance: "inst1",
        database: "db1",
        schema: "public",
        object: "orders",
      }),
      // The API records the columns the config reads on the target snapshot, so
      // the fixture does too: a missing list would look like a target change.
      columns:
        ruleType === QualityRuleType.UNIQUE ? [options.column ?? "email"] : [],
    }),
    config: options.config ?? create(QualityRuleConfigSchema, { config }),
  });
}

/** A trend whose suggestion offers the full two-sided row-count range. */
function suggestedTrendFixture() {
  return create(QualityRuleTrendSchema, {
    rule: CREATED,
    unit: QualityTrendUnit.COUNT,
    points: [],
    suggestion: create(QualityThresholdSuggestionSchema, {
      sampleSize: 12,
      method: QualityThresholdSuggestionMethod.OBSERVED_RANGE,
      thresholds: create(QualityThresholdsSchema, {
        comparison: QualityComparison.OUTSIDE_RANGE,
        failValue: 10,
        failValueUpper: 100,
        warnValue: 20,
        warnValueUpper: 80,
      }),
    }),
  });
}

/** An AI draft for a row-count check on the same target. */
function suggestionFixture() {
  return create(QualitySuggestionSchema, {
    name: SUGGESTION,
    kind: QualitySuggestionKind.RULE_DRAFT,
    status: QualitySuggestionStatus.PENDING,
    target: create(QualityTargetSchema, {
      metaGuid: TABLE,
      metaType: MetaType.TABLE,
    }),
    payload: {
      payload: {
        case: "rule",
        value: {
          title: "Orders must have rows",
          rationale: "The nightly load can leave the table empty.",
          confidence: 0.8,
          severity: QualitySeverity.WARNING,
          config: create(QualityRuleConfigSchema, {
            config: {
              case: "rowCount",
              value: create(RowCountConfigSchema, { minRows: 1n }),
            },
          }),
        },
      },
    },
  });
}

/** A stored workspace template: a check definition with no target. */
function workspaceTemplateFixture(
  options: {
    name?: string;
    title?: string;
    ruleType?: QualityRuleType;
    onEmpty?: QualityEmptyBehavior;
  } = {}
) {
  const ruleType = options.ruleType ?? QualityRuleType.STANDARD_CODE;
  const config =
    ruleType === QualityRuleType.ROW_COUNT_CHANGE
      ? {
          case: "rowCountChange" as const,
          value: create(RowCountChangeConfigSchema, { maxIncreasePct: 10 }),
        }
      : {
          case: "standardCode" as const,
          value: create(StandardCodeConfigSchema, {
            standard: QualityStandardCode.CUSTOM_CODE_TABLE,
            codeTable: "workspaces/ws/qualityCodeTables/municipal",
            sampleRows: 500,
          }),
        };
  return create(QualityRuleTemplateSchema, {
    name: options.name ?? "workspaces/ws/qualityRuleTemplates/template-1",
    title: options.title ?? "Credit code check",
    description: "Validates a municipal credit code.",
    ruleType,
    severity: QualitySeverity.CRITICAL,
    dimension: QualityDimension.VALIDITY,
    config: create(QualityRuleConfigSchema, {
      config,
      onEmpty: options.onEmpty ?? QualityEmptyBehavior.UNSPECIFIED,
    }),
  });
}

/** The workspace template entry the aside renders for `name`. */
function workspaceTemplateEntry(name: string): HTMLElement | undefined {
  return (
    document.body.querySelector<HTMLElement>(
      `[role="dialog"] [data-template="${name}"]`
    ) ?? undefined
  );
}

/** Open a Radix select by its trigger id and pick an option by its label. */
async function selectOption(triggerId: string, optionText: string) {
  // Radix opens a select on a left-button pointerdown and selects on pointerup.
  document
    .querySelector<HTMLElement>(triggerId)
    ?.dispatchEvent(
      new MouseEvent("pointerdown", { bubbles: true, button: 0 })
    );
  await flushPromises();
  const option = [
    ...document.body.querySelectorAll<HTMLElement>('[role="option"]'),
  ].find((candidate) => candidate.textContent?.trim() === optionText);
  option?.dispatchEvent(
    new MouseEvent("pointerup", { bubbles: true, button: 0 })
  );
  await flushPromises();
}

async function mountComposer(
  options: {
    metaType?: MetaType;
    permissions?: string[];
    defaultSeverity?: QualitySeverity;
    rule?: QualityRule;
    suggestion?: ReturnType<typeof suggestionFixture>;
    scope?: "dataset" | "column";
    initialColumn?: string;
    columnDetails?: TargetColumnDetail[];
    engine?: Engine;
  } = {}
) {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    permissions: options.permissions ?? PERMISSIONS,
  });
  // The editor reads the target's engine from the shared instance cache; seed it
  // so the dialog never reaches the API for a list the workspace already has.
  const instanceStore = useInstanceStore();
  instanceStore.instances = [
    create(InstanceSchema, {
      name: "instances/inst1",
      engine: options.engine ?? Engine.POSTGRES,
    }),
  ];
  instanceStore.loaded = true;
  const wrapper = mount(TargetRuleComposer, {
    attachTo: document.body,
    props: {
      open: true,
      targetGuid: TABLE,
      metaType: options.metaType ?? MetaType.TABLE,
      targetLabel: TARGET_LABEL,
      defaultSeverity: options.defaultSeverity,
      rule: options.rule,
      suggestion: options.suggestion,
      scope: options.scope,
      initialColumn: options.initialColumn,
      columnDetails: options.columnDetails,
    },
    global: { plugins: [i18n, pinia] },
  });
  await flushPromises();
  return wrapper;
}

describe("TargetRuleComposer", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.clearAllMocks();
    document.body.innerHTML = "";
    i18n.global.locale.value = "en-US";
    mocks.listAllMetadata.mockResolvedValue([
      {
        guid: `${TABLE};email`,
        type: {
          case: "columnMetadata",
          value: { name: "email", type: "text", nullable: true },
        },
      },
    ]);
    mocks.previewQualityRule.mockResolvedValue({
      compiledSql: "SELECT count(*) FROM orders",
      referencedColumns: [],
      parameters: [],
    });
    mocks.getQualityRuleTrend.mockResolvedValue(suggestedTrendFixture());
    mocks.listAllQualityRuleTemplates.mockResolvedValue([]);
    mocks.createQualityRuleTemplate.mockImplementation(
      async (template: ReturnType<typeof workspaceTemplateFixture>) => template
    );
    mocks.updateQualityRuleTemplate.mockImplementation(
      async (template: ReturnType<typeof workspaceTemplateFixture>) => template
    );
    mocks.deleteQualityRuleTemplate.mockResolvedValue(undefined);
    mocks.createQualityRule.mockResolvedValue(
      create(QualityRuleSchema, {
        name: CREATED,
        title: "Orders have rows",
        ruleType: QualityRuleType.ROW_COUNT,
        state: QualityRuleState.ENABLED,
      })
    );
  });

  it("loads the target's columns for the config pickers", async () => {
    const wrapper = await mountComposer();

    expect(mocks.listAllMetadata).toHaveBeenCalledWith({
      parentGuid: TABLE,
      metaType: MetaType.COLUMN,
    });
    wrapper.unmount();
  });

  it("lists every allowed check in its catalogue section", async () => {
    const wrapper = await mountComposer();
    await nextTick();

    const buttons = typeButtons();
    expect(buttons.map(typeButtonLabel)).toContain(
      label(qualityRuleTypeKey(QualityRuleType.ROW_COUNT))
    );
    // All four catalogue sections have a member on a plain table. Which types
    // belong to each section is pinned by utils/dataQualityForm.test.ts; this
    // only proves the composer renders every section that has one.
    for (const ruleType of [
      QualityRuleType.ROW_COUNT,
      QualityRuleType.ROW_COUNT_CHANGE,
      QualityRuleType.NULL_PERCENT,
      QualityRuleType.CUSTOM_SQL,
    ]) {
      expect(typeButton(ruleType), String(ruleType)).toBeDefined();
    }
    // The default check is the one the catalogue marks as selected.
    expect(
      typeButton(QualityRuleType.ROW_COUNT)?.getAttribute("aria-pressed")
    ).toBe("true");
    wrapper.unmount();
  });

  it("offers only the checks a view can watch", async () => {
    const wrapper = await mountComposer({ metaType: MetaType.VIEW });
    await nextTick();

    expect(typeButton(QualityRuleType.ROW_COUNT)).toBeDefined();
    // Column and advanced checks need rows or columns a view does not expose.
    for (const ruleType of [
      QualityRuleType.UNIQUE,
      QualityRuleType.NULL_PERCENT,
      QualityRuleType.CROSS_TABLE,
      QualityRuleType.STANDARD_CODE,
    ]) {
      expect(typeButton(ruleType), String(ruleType)).toBeUndefined();
    }
    // The catalogue explains why it is shorter for a view.
    expect(document.body.textContent).toContain(
      label("dataQuality.editor.ruleTypeViewHint")
    );
    wrapper.unmount();
  });

  it("carries the target's engine into the aggregate function list", async () => {
    const wrapper = await mountComposer({ engine: Engine.CLICKHOUSE });
    await flushPromises();
    typeButton(QualityRuleType.AGGREGATE)?.click();
    await flushPromises();

    // The dialog renders through a portal, so the control is not in `wrapper`.
    document.body
      .querySelector<HTMLElement>("#dq-config-aggregate-function")
      ?.dispatchEvent(
        new MouseEvent("pointerdown", { bubbles: true, button: 0 })
      );
    await flushPromises();
    const options = [
      ...document.body.querySelectorAll<HTMLElement>('[role="option"]'),
    ].map((option) => option.textContent?.trim());
    // ClickHouse has no percentile-cont aggregate, so the form the composer
    // hands this target's engine to does not offer the function.
    expect(options).not.toContain(
      label("dataQuality.aggregateFunction.percentile")
    );
    expect(options).toContain(label("dataQuality.aggregateFunction.sum"));
    wrapper.unmount();
  });

  it("hides the regex check and its template on an engine without a regex operator", async () => {
    const wrapper = await mountComposer({ engine: Engine.MSSQL });
    await flushPromises();

    // T-SQL has no regular-expression operator, so neither the check type nor
    // the regex template is offered.
    expect(typeButton(QualityRuleType.REGEX)).toBeUndefined();
    expect(
      document.body.querySelector(
        '[role="dialog"] [data-template="emailFormat"]'
      )
    ).toBeNull();
    // The rest of the catalogue and the other templates still render.
    expect(typeButton(QualityRuleType.RANGE)).toBeDefined();
    expect(
      document.body.querySelector(
        '[role="dialog"] [data-template="primaryKeyUniqueness"]'
      )
    ).toBeTruthy();
    wrapper.unmount();
  });

  it("offers the regex check and its template where the engine has a regex operator", async () => {
    const wrapper = await mountComposer({ engine: Engine.POSTGRES });
    await flushPromises();

    expect(typeButton(QualityRuleType.REGEX)).toBeDefined();
    expect(
      document.body.querySelector(
        '[role="dialog"] [data-template="emailFormat"]'
      )
    ).toBeTruthy();
    wrapper.unmount();
  });

  it("refuses a Hive percentile at the upper endpoint before saving", async () => {
    const wrapper = await mountComposer({
      engine: Engine.HIVE,
      rule: ruleFixture({
        ruleType: QualityRuleType.AGGREGATE,
        config: create(QualityRuleConfigSchema, {
          config: {
            case: "aggregate",
            value: create(AggregateConfigSchema, {
              column: "amount",
              function: QualityAggregateFunction.PERCENTILE,
              percentile: 100,
              min: 0,
              max: 100,
            }),
          },
        }),
      }),
    });
    await flushPromises();

    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    expect(mocks.updateQualityRule).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain(
      label("dataQuality.editor.validation.aggregatePercentileRange")
    );
    wrapper.unmount();
  });

  it("creates the rule on the fixed target and reports it to the page", async () => {
    const created = create(QualityRuleSchema, {
      name: CREATED,
      title: "Orders have rows",
      ruleType: QualityRuleType.ROW_COUNT,
      state: QualityRuleState.ENABLED,
    });
    mocks.createQualityRule.mockResolvedValue(created);
    const wrapper = await mountComposer();

    setInput("#dq-composer-title", "Orders have rows");
    setInput("#dq-field-minRows", "1");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    // Saving is two-step on purpose: the dry run compiles the rule first.
    expect(mocks.previewQualityRule).toHaveBeenCalledTimes(1);
    expect(mocks.createQualityRule).toHaveBeenCalledTimes(1);
    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    expect(rule.title).toBe("Orders have rows");
    expect(rule.target?.metaGuid).toBe(TABLE);
    expect(rule.target?.metaType).toBe(MetaType.TABLE);
    expect(rule.state).toBe(QualityRuleState.ENABLED);
    expect(rule.config?.config.case).toBe("rowCount");

    // The page renders the created rule in place, so the dialog reports it.
    expect(wrapper.emitted("saved")).toEqual([[created]]);
    expect(wrapper.emitted("update:open")).toEqual([[false]]);
    wrapper.unmount();
  });

  it("starts a new rule from the contract's default severity", async () => {
    const wrapper = await mountComposer({
      defaultSeverity: QualitySeverity.ERROR,
    });

    setInput("#dq-composer-title", "Orders have rows");
    setInput("#dq-field-minRows", "1");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    // The severity select's label only renders once its menu opens, so the saved
    // rule is the observable proof that the contract default applied.
    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    expect(rule.severity).toBe(QualitySeverity.ERROR);
    wrapper.unmount();
  });

  it("seeds a column check from the column the workspace named", async () => {
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "email",
    });
    await nextTick();

    expect(
      typeButton(QualityRuleType.NULL_PERCENT)?.getAttribute("aria-pressed")
    ).toBe("true");
    // The named column reached the null-rate config, so the dialog opens on a
    // check the reader can save without retyping the column.
    setInput("#dq-composer-title", "Emails are present");
    setInput("#dq-field-maxNullPct", "5");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    const config = rule.config?.config;
    expect(config?.case).toBe("nullPercent");
    expect((config?.value as { column?: string } | undefined)?.column).toBe(
      "email"
    );
    wrapper.unmount();
  });

  it("carries the named column across a check-type change", async () => {
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "email",
    });
    await nextTick();

    // Switching to another single-column check keeps the column the row named.
    typeButton(QualityRuleType.UNIQUE)?.click();
    await flushPromises();
    setInput("#dq-composer-title", "Emails are unique");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    const config = rule.config?.config;
    expect(config?.case).toBe("unique");
    expect((config?.value as { column?: string } | undefined)?.column).toBe(
      "email"
    );
    wrapper.unmount();
  });

  it("creates a standard-code check with its own sample bound", async () => {
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "credit_code",
    });
    await nextTick();

    typeButton(QualityRuleType.STANDARD_CODE)?.click();
    await flushPromises();
    await selectOption(
      "#dq-field-standard",
      label("dataQuality.codeStandard.unifiedSocialCreditCode")
    );
    setInput("#dq-composer-title", "Credit codes are valid");
    setInput("#dq-field-sampleRows", "5000");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    const config = rule.config?.config;
    expect(config?.case).toBe("standardCode");
    expect(
      config?.value as
        | {
            column?: string;
            standard?: QualityStandardCode;
            sampleRows?: number;
          }
        | undefined
    ).toMatchObject({
      column: "credit_code",
      standard: QualityStandardCode.UNIFIED_SOCIAL_CREDIT_CODE,
      sampleRows: 5000,
    });
    wrapper.unmount();
  });

  it("fills the form from a built-in template without saving", async () => {
    const wrapper = await mountComposer();
    await nextTick();

    const template = document.body.querySelector<HTMLElement>(
      '[role="dialog"] [data-template="unifiedSocialCreditCode"]'
    );
    expect(template).toBeTruthy();
    template?.click();
    await flushPromises();

    // The template seeds the type, the standard and the title; nothing is sent.
    expect(
      typeButton(QualityRuleType.STANDARD_CODE)?.getAttribute("aria-pressed")
    ).toBe("true");
    expect(
      document.querySelector<HTMLInputElement>("#dq-composer-title")?.value
    ).toBe(label("dataQuality.ruleTemplate.unifiedSocialCreditCode.title"));
    const config = wrapper.findComponent(RuleConfigForm).props("modelValue");
    expect((config as { standard?: QualityStandardCode }).standard).toBe(
      QualityStandardCode.UNIFIED_SOCIAL_CREDIT_CODE
    );
    expect(mocks.createQualityRule).not.toHaveBeenCalled();
    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("applies the contract's default severity to a template prefill", async () => {
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "credit_code",
      defaultSeverity: QualitySeverity.ERROR,
    });
    await nextTick();

    // The template fills the type, the standard and the column the workspace
    // named; the contract's default severity must still apply.
    document.body
      .querySelector<HTMLElement>(
        '[role="dialog"] [data-template="unifiedSocialCreditCode"]'
      )
      ?.click();
    await flushPromises();
    setInput("#dq-composer-title", "Credit codes are valid");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    expect(rule.severity).toBe(QualitySeverity.ERROR);
    wrapper.unmount();
  });

  it("keeps a template's explicit on_empty instead of the type default", async () => {
    const template = workspaceTemplateFixture({
      ruleType: QualityRuleType.ROW_COUNT_CHANGE,
      onEmpty: QualityEmptyBehavior.FAIL,
    });
    mocks.listAllQualityRuleTemplates.mockResolvedValue([template]);
    const wrapper = await mountComposer({
      permissions: [
        "metaxisdata.dataQuality.rules.create",
        "metaxisdata.dataQuality.templates.list",
      ],
    });
    await nextTick();
    await flushPromises();

    workspaceTemplateEntry(template.name)?.click();
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    // The type default for row_count_change is PASS; the template stated FAIL, so
    // applying it must not silently replace that statement.
    expect(rule.config?.onEmpty).toBe(QualityEmptyBehavior.FAIL);
    wrapper.unmount();
  });

  it("offers templates only when starting a new check", async () => {
    const wrapper = await mountComposer({ rule: ruleFixture() });
    await nextTick();

    expect(
      document.body.querySelector('[role="dialog"] [data-template]')
    ).toBeNull();
    wrapper.unmount();
  });

  it("prefills from an AI draft and accepts it when creating", async () => {
    const wrapper = await mountComposer({ suggestion: suggestionFixture() });
    await nextTick();

    // The draft's title and check type are the form's.
    expect(
      document.querySelector<HTMLInputElement>("#dq-composer-title")?.value
    ).toBe("Orders must have rows");
    expect(
      typeButton(QualityRuleType.ROW_COUNT)?.getAttribute("aria-pressed")
    ).toBe("true");

    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    // One request creates the rule and accepts the suggestion it came from.
    expect(mocks.createQualityRule).toHaveBeenCalledTimes(1);
    const [rule, suggestionName] = mocks.createQualityRule.mock.calls[0] as [
      QualityRule,
      string,
    ];
    expect(suggestionName).toBe(SUGGESTION);
    expect(rule.title).toBe("Orders must have rows");
    expect(rule.target?.metaGuid).toBe(TABLE);
    expect(wrapper.emitted("update:open")).toEqual([[false]]);
    wrapper.unmount();
  });

  it("skips the dry run when the caller may not run rules", async () => {
    const wrapper = await mountComposer({
      permissions: ["metaxisdata.dataQuality.rules.create"],
    });

    setInput("#dq-composer-title", "Orders have rows");
    setInput("#dq-field-minRows", "1");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    expect(mocks.createQualityRule).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("reports an incomplete form in place and sends nothing", async () => {
    const wrapper = await mountComposer();

    // A blank rule has no title and no row bound.
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    expect(mocks.createQualityRule).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain(
      label("dataQuality.editor.validationTitle")
    );
    expect(document.body.textContent).toContain(
      label("dataQuality.editor.validation.titleRequired")
    );
    wrapper.unmount();
  });

  it("shows the server's rejection in place and keeps the dialog open", async () => {
    mocks.createQualityRule.mockRejectedValue(
      new ConnectError('column "nope" does not exist', Code.InvalidArgument)
    );
    const wrapper = await mountComposer();

    setInput("#dq-composer-title", "Orders have rows");
    setInput("#dq-field-minRows", "1");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    expect(document.body.textContent).toContain(
      label("dataQuality.editor.saveFailed")
    );
    expect(document.body.textContent).toContain('column "nope" does not exist');
    // A rejected create is not a save: nothing is reported and the form stays.
    expect(wrapper.emitted("saved")).toBeUndefined();
    expect(wrapper.emitted("update:open")).toBeUndefined();
    wrapper.unmount();
  });

  it("edits the rule in place and sends only the changed fields", async () => {
    const original = ruleFixture();
    const updated = ruleFixture({ title: "Orders have rows, revised" });
    mocks.updateQualityRule.mockResolvedValue(updated);
    const wrapper = await mountComposer({ rule: original });

    // The dialog is seeded from the stored rule, not from a blank create form.
    expect(
      document.querySelector<HTMLInputElement>("#dq-composer-title")?.value
    ).toBe("Orders have rows");
    expect(dialogButton(label("dataQuality.editor.saveChanges"))).toBeDefined();

    setInput("#dq-composer-title", "Orders have rows, revised");
    setInput("#dq-field-minRows", "5");
    await flushPromises();
    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    // The dry run still gates the write, exactly as it does for a new rule.
    expect(mocks.previewQualityRule).toHaveBeenCalledTimes(1);
    expect(mocks.updateQualityRule).toHaveBeenCalledTimes(1);
    const [rule, mask] = mocks.updateQualityRule.mock.calls[0] as [
      QualityRule,
      string[],
    ];
    expect(rule.name).toBe(original.name);
    expect(rule.title).toBe("Orders have rows, revised");
    expect(
      (rule.config?.config.value as { minRows?: bigint } | undefined)?.minRows
    ).toBe(5n);
    // Only what changed travels; target and state stay off the mask.
    expect(mask).toContain("title");
    expect(mask).toContain("config");
    expect(mask).not.toContain("target");
    expect(mask).not.toContain("state");

    expect(wrapper.emitted("saved")).toEqual([[updated]]);
    expect(wrapper.emitted("update:open")).toEqual([[false]]);
    wrapper.unmount();
  });

  // The control has to reach the request, not just the form: a value the editor
  // collects and the save drops is invisible in a diff read.
  it("saves a check as blocking from the composer", async () => {
    const original = ruleFixture();
    mocks.updateQualityRule.mockResolvedValue(
      ruleFixture({ enforcement: QualityRuleEnforcement.BLOCK })
    );
    const wrapper = await mountComposer({ rule: original });
    await nextTick();

    const enforcement = wrapper
      .findAllComponents(Select)
      .find((candidate) => candidate.find("#dq-composer-enforcement").exists());
    expect(enforcement).toBeDefined();
    enforcement?.vm.$emit(
      "update:modelValue",
      String(QualityRuleEnforcement.BLOCK)
    );
    await flushPromises();

    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.updateQualityRule).toHaveBeenCalledTimes(1);
    const [rule, mask] = mocks.updateQualityRule.mock.calls[0] as [
      QualityRule,
      string[],
    ];
    expect(rule.enforcement).toBe(QualityRuleEnforcement.BLOCK);
    expect(mask).toEqual(["enforcement"]);
    wrapper.unmount();
  });

  it("saves the filter, owner, tags and empty behaviour from the details", async () => {
    const original = ruleFixture({ ruleType: QualityRuleType.UNIQUE });
    mocks.updateQualityRule.mockResolvedValue(
      ruleFixture({ ruleType: QualityRuleType.UNIQUE })
    );
    const wrapper = await mountComposer({ rule: original });
    await nextTick();

    wrapper
      .findComponent(UserSelect)
      .vm.$emit("update:modelValue", "users/alice");
    wrapper
      .findComponent(RuleFilterEditor)
      .vm.$emit("update:modelValue", [
        { column: "region", op: QualityFilterOperator.EQ, values: "EU" },
      ]);
    const onEmpty = wrapper
      .findAllComponents(Select)
      .find((candidate) => candidate.find("#dq-composer-on-empty").exists());
    onEmpty?.vm.$emit("update:modelValue", String(QualityEmptyBehavior.FAIL));
    setInput("#dq-composer-tags", "nightly, core");
    await flushPromises();

    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.updateQualityRule).toHaveBeenCalledTimes(1);
    const [rule, mask] = mocks.updateQualityRule.mock.calls[0] as [
      QualityRule,
      string[],
    ];
    expect(rule.owner).toBe("users/alice");
    expect(rule.tags).toEqual(["nightly", "core"]);
    expect(rule.config?.onEmpty).toBe(QualityEmptyBehavior.FAIL);
    expect(rule.config?.filter?.clauses).toHaveLength(1);
    expect(rule.config?.filter?.clauses[0]?.column).toBe("region");
    expect(mask).toContain("owner");
    expect(mask).toContain("tags");
    expect(mask).toContain("config");
    wrapper.unmount();
  });

  it("saves the execution settings from the details", async () => {
    // A sampleable check type: a row count describes the whole table and has no
    // sampling control.
    const original = ruleFixture({ ruleType: QualityRuleType.UNIQUE });
    mocks.updateQualityRule.mockResolvedValue(
      ruleFixture({ ruleType: QualityRuleType.UNIQUE })
    );
    const wrapper = await mountComposer({ rule: original });
    await nextTick();

    setInput("#dq-config-timeout", "120");
    wrapper
      .findAllComponents(Select)
      .find((candidate) => candidate.find("#dq-config-sampling").exists())
      ?.vm.$emit("update:modelValue", "maxRows");
    await nextTick();
    setInput("#dq-config-sample-max-rows", "1000");
    await flushPromises();

    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.updateQualityRule).toHaveBeenCalledTimes(1);
    const [rule, mask] = mocks.updateQualityRule.mock.calls[0] as [
      QualityRule,
      string[],
    ];
    expect(rule.config?.timeoutSeconds).toBe(120);
    expect(rule.config?.sampling?.method.case).toBe("maxRows");
    expect(rule.config?.sampling?.method.value).toBe(1000n);
    expect(mask).toEqual(["config"]);
    wrapper.unmount();
  });

  it("keeps a stored percentage on a target that cannot express it", async () => {
    // MySQL has no sampling clause; the editor shows the method selected but
    // refuses the save until the reader picks another one.
    const stored = ruleFixture({ ruleType: QualityRuleType.UNIQUE });
    if (stored.config) {
      stored.config.sampling = create(QualityRuleSamplingSchema, {
        method: { case: "percent", value: 25 },
      });
    }
    const wrapper = await mountComposer({
      rule: stored,
      engine: Engine.MYSQL,
    });
    await nextTick();

    expect(document.body.textContent).toContain(
      label("dataQuality.editor.samplePercentUnsupported")
    );
    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();
    expect(mocks.updateQualityRule).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("keeps the state, owner and tags a rule was saved with", async () => {
    const original = ruleFixture({
      state: QualityRuleState.PAUSED,
      owner: "users/alice",
      tags: ["nightly"],
    });
    mocks.updateQualityRule.mockResolvedValue(
      ruleFixture({ title: "Renamed", state: QualityRuleState.PAUSED })
    );
    const wrapper = await mountComposer({ rule: original });

    setInput("#dq-composer-title", "Renamed");
    await flushPromises();
    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    const [rule, mask] = mocks.updateQualityRule.mock.calls[0] as [
      QualityRule,
      string[],
    ];
    expect(rule.state).toBe(QualityRuleState.PAUSED);
    expect(rule.owner).toBe("users/alice");
    expect(rule.tags).toEqual(["nightly"]);
    // A rename is a rename: nothing else is named by the mask.
    expect(mask).toEqual(["title"]);
    wrapper.unmount();
  });

  it("closes without a request when an edit changes nothing", async () => {
    const wrapper = await mountComposer({ rule: ruleFixture() });

    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    expect(mocks.updateQualityRule).not.toHaveBeenCalled();
    expect(wrapper.emitted("saved")).toBeUndefined();
    // The dialog still closes: there is nothing to save, not an error.
    expect(wrapper.emitted("update:open")).toEqual([[false]]);
    wrapper.unmount();
  });

  it("uses the columns the page hands down without a metadata read", async () => {
    const provided: TargetColumnDetail[] = [
      { name: "email", type: "text", nullable: true },
      { name: "region", type: "text", nullable: false },
    ];
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "email",
      columnDetails: provided,
    });
    await nextTick();

    // The workspace already read the columns; the dialog must not ask again (a
    // VIEW would come back with none and lose the pickers).
    expect(mocks.listAllMetadata).not.toHaveBeenCalled();
    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual(provided);
    // The column picker of the check offers exactly the handed-down columns.
    expect(wrapper.findComponent(ColumnSelect).props("columns")).toEqual(
      provided
    );
    wrapper.unmount();
  });

  it("applies columns that arrive after the dialog opened", async () => {
    // The metadata read finds no registry column rows, like a view or an
    // external table; the workspace's list arrives a moment later.
    mocks.listAllMetadata.mockResolvedValue([]);
    const wrapper = await mountComposer();
    await flushPromises();
    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual([]);

    const provided: TargetColumnDetail[] = [
      { name: "region", type: "text", nullable: true },
    ];
    await wrapper.setProps({ columnDetails: provided });
    await flushPromises();

    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual(provided);
    wrapper.unmount();
  });

  it("falls back to the metadata read when no columns are handed down", async () => {
    const wrapper = await mountComposer();
    await flushPromises();

    expect(mocks.listAllMetadata).toHaveBeenCalledWith({
      parentGuid: TABLE,
      metaType: MetaType.COLUMN,
    });
    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual([{ name: "email", type: "text", nullable: true }]);
    wrapper.unmount();
  });

  it("falls back to the metadata read for an empty hand-down", async () => {
    const wrapper = await mountComposer({ columnDetails: [] });
    await flushPromises();

    expect(mocks.listAllMetadata).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });
  it("reads a PostgreSQL enum's declared labels from the target schema", async () => {
    mocks.getMetadata.mockResolvedValue({
      metadata: {
        type: {
          case: "schemaMetadata",
          value: {
            enumTypes: [
              { name: "product_status", values: ["active", "draft"] },
            ],
          },
        },
      },
    });
    const provided: TargetColumnDetail[] = [
      { name: "status", type: "public.product_status", nullable: false },
    ];
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "status",
      columnDetails: provided,
    });
    await flushPromises();

    // The schema is the target's parent object, so the read addresses it
    // directly instead of rebuilding (and re-escaping) its names.
    expect(mocks.getMetadata).toHaveBeenCalledWith({
      guid: "inst1;db1;public",
      metaType: MetaType.SCHEMA,
    });
    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual([
      {
        name: "status",
        type: "public.product_status",
        nullable: false,
        enumValues: ["active", "draft"],
      },
    ]);
    wrapper.unmount();
  });

  it("does not offer a cross-schema enum's labels from the target schema", async () => {
    mocks.getMetadata.mockResolvedValue({
      metadata: {
        type: {
          case: "schemaMetadata",
          value: {
            enumTypes: [
              { name: "product_status", values: ["active", "draft"] },
            ],
          },
        },
      },
    });
    const provided: TargetColumnDetail[] = [
      { name: "status", type: "shared.product_status", nullable: false },
    ];
    const wrapper = await mountComposer({
      scope: "column",
      initialColumn: "status",
      columnDetails: provided,
    });
    await flushPromises();

    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual([
      { name: "status", type: "shared.product_status", nullable: false },
    ]);
    wrapper.unmount();
  });

  it("parses a MySQL enum's labels inline without a schema read", async () => {
    const provided: TargetColumnDetail[] = [
      { name: "status", type: "enum('draft','published')", nullable: false },
    ];
    const wrapper = await mountComposer({
      engine: Engine.MYSQL,
      scope: "column",
      initialColumn: "status",
      columnDetails: provided,
    });
    await flushPromises();

    expect(mocks.getMetadata).not.toHaveBeenCalled();
    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual([
      {
        name: "status",
        type: "enum('draft','published')",
        nullable: false,
        enumValues: ["draft", "published"],
      },
    ]);
    wrapper.unmount();
  });

  it("parses a ClickHouse enum's labels inline through its wrappers", async () => {
    const type = "LowCardinality(Nullable(Enum8('new' = 1, 'done' = 2)))";
    const provided: TargetColumnDetail[] = [
      { name: "status", type, nullable: false },
    ];
    const wrapper = await mountComposer({
      engine: Engine.CLICKHOUSE,
      scope: "column",
      initialColumn: "status",
      columnDetails: provided,
    });
    await flushPromises();

    expect(mocks.getMetadata).not.toHaveBeenCalled();
    expect(
      wrapper.findComponent(RuleConfigForm).props("columnDetails")
    ).toEqual([
      {
        name: "status",
        type,
        nullable: false,
        enumValues: ["new", "done"],
      },
    ]);
    wrapper.unmount();
  });

  it("uses the saved check's trend to suggest thresholds, without saving", async () => {
    const success = vi.spyOn(notify, "success");
    const wrapper = await mountComposer({ rule: ruleFixture() });
    await flushPromises();

    // Editing asks for the check's own history; creating never does.
    expect(mocks.getQualityRuleTrend).toHaveBeenCalledWith(CREATED, {
      limit: 30,
      signal: expect.any(AbortSignal),
    });
    expect(document.body.textContent).toContain(
      label("dataQuality.trend.suggestion.title")
    );
    // Reading the suggestion is not applying it: the saved bound is still in
    // the form until the reader asks for the new one.
    expect(
      document.querySelector<HTMLInputElement>("#dq-field-minRows")?.value
    ).toBe("1");

    dialogButton(label("dataQuality.trend.suggestion.apply"))?.click();
    await flushPromises();

    // The suggestion only fills the form: both bounds are now typed in, and
    // nothing has been written to the server yet.
    expect(
      document.querySelector<HTMLInputElement>("#dq-field-minRows")?.value
    ).toBe("10");
    expect(
      document.querySelector<HTMLInputElement>("#dq-field-maxRows")?.value
    ).toBe("100");
    expect(mocks.updateQualityRule).not.toHaveBeenCalled();
    expect(success).toHaveBeenCalledWith(
      label("dataQuality.trend.suggestion.applied")
    );
    success.mockRestore();
    wrapper.unmount();
  });

  it("disables the suggestion when the edited form changes the measurement unit", async () => {
    const wrapper = await mountComposer({ rule: ruleFixture() });
    await flushPromises();

    // Switching the check type makes the saved history's unit unrelated to the
    // form being edited, so the panel refuses to copy its numbers in.
    typeButton(QualityRuleType.UNIQUE)?.click();
    await flushPromises();

    expect(document.body.textContent).toContain(
      label("dataQuality.trend.suggestion.unitChanged")
    );
    const button = dialogButton(label("dataQuality.trend.suggestion.apply")) as
      | HTMLButtonElement
      | undefined;
    expect(button?.disabled).toBe(true);
    wrapper.unmount();
  });

  it("keeps an existing count-change check's saved empty behaviour", async () => {
    const original = ruleFixture({
      ruleType: QualityRuleType.ROW_COUNT_CHANGE,
      config: create(QualityRuleConfigSchema, {
        onEmpty: QualityEmptyBehavior.NOT_EVALUATED,
        config: {
          case: "rowCountChange",
          value: create(RowCountChangeConfigSchema, { maxIncreasePct: 10 }),
        },
      }),
    });
    const wrapper = await mountComposer({ rule: original });

    // The new-check default is PASS, but an edit must not rewrite what the check
    // already saved: renaming it sends the stored behaviour back unchanged.
    mocks.updateQualityRule.mockResolvedValue(original);
    setInput("#dq-composer-title", "Renamed");
    await flushPromises();
    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.updateQualityRule).toHaveBeenCalledTimes(1);
    const [saved] = mocks.updateQualityRule.mock.calls[0] as [QualityRule];
    expect(saved.config?.onEmpty).toBe(QualityEmptyBehavior.NOT_EVALUATED);
    wrapper.unmount();
  });

  it("starts a new count-change check with on_empty pass", async () => {
    const wrapper = await mountComposer();
    await nextTick();

    typeButton(QualityRuleType.ROW_COUNT_CHANGE)?.click();
    await flushPromises();

    setInput("#dq-composer-title", "Row count stays stable");
    setInput("#dq-field-maxIncreasePct", "10");
    await flushPromises();
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    expect(mocks.createQualityRule).toHaveBeenCalledTimes(1);
    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    expect(rule.config?.config.case).toBe("rowCountChange");
    expect(rule.config?.onEmpty).toBe(QualityEmptyBehavior.PASS);
    wrapper.unmount();
  });

  it("creates a check on the chosen run cadence", async () => {
    const wrapper = await mountComposer();

    setInput("#dq-composer-title", "Orders have rows");
    setInput("#dq-field-minRows", "1");
    await selectOption(
      "#dq-composer-frequency-tier",
      label("dataQuality.frequencyTier.weekly")
    );
    dialogButton(label("dataQuality.editor.create"))?.click();
    await flushPromises();

    expect(mocks.createQualityRule).toHaveBeenCalledTimes(1);
    const [rule] = mocks.createQualityRule.mock.calls[0] as [QualityRule];
    expect(rule.frequencyTier).toBe(QualityFrequencyTier.WEEKLY);
    wrapper.unmount();
  });

  it("lists a workspace template and applies it without saving", async () => {
    const template = workspaceTemplateFixture();
    mocks.listAllQualityRuleTemplates.mockResolvedValue([template]);
    const wrapper = await mountComposer({
      permissions: [
        "metaxisdata.dataQuality.rules.create",
        "metaxisdata.dataQuality.templates.list",
      ],
      initialColumn: "credit_code",
    });
    await flushPromises();

    expect(mocks.listAllQualityRuleTemplates).toHaveBeenCalledTimes(1);
    expect(document.body.textContent).toContain(
      label("dataQuality.composer.workspaceTemplates")
    );
    const entry = workspaceTemplateEntry(template.name);
    expect(entry).toBeDefined();
    expect(entry?.textContent).toContain("Credit code check");

    entry?.click();
    await flushPromises();

    // The stored type, parameters and copy reached the form; the workspace named
    // column is still seeded because a template never names one.
    expect(
      typeButton(QualityRuleType.STANDARD_CODE)?.getAttribute("aria-pressed")
    ).toBe("true");
    expect(
      document.querySelector<HTMLInputElement>("#dq-composer-title")?.value
    ).toBe("Credit code check");
    const config = wrapper.findComponent(RuleConfigForm).props("modelValue");
    expect(config).toMatchObject({
      standard: QualityStandardCode.CUSTOM_CODE_TABLE,
      codeTable: "workspaces/ws/qualityCodeTables/municipal",
      column: "credit_code",
    });
    // Applying a template is a form edit: nothing is written or dry-run.
    expect(mocks.createQualityRule).not.toHaveBeenCalled();
    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("keeps the built-ins usable when the workspace template read fails", async () => {
    mocks.listAllQualityRuleTemplates.mockRejectedValue(new Error("offline"));
    const wrapper = await mountComposer({
      permissions: [
        "metaxisdata.dataQuality.rules.create",
        "metaxisdata.dataQuality.templates.list",
      ],
    });
    await flushPromises();

    expect(document.body.textContent).toContain(
      label("dataQuality.composer.workspaceTemplatesError")
    );
    // The built-in catalogue and the form are unaffected.
    expect(
      document.body.querySelector(
        '[role="dialog"] [data-template="emailFormat"]'
      )
    ).toBeTruthy();
    expect(
      document.querySelector<HTMLInputElement>("#dq-composer-title")?.value
    ).toBe("");
    wrapper.unmount();
  });

  it("saves the form as a template without saving the check", async () => {
    const created = workspaceTemplateFixture({
      name: "workspaces/ws/qualityRuleTemplates/template-2",
      title: "Reusable row count",
    });
    mocks.createQualityRuleTemplate.mockResolvedValue(created);
    const wrapper = await mountComposer({
      permissions: [
        "metaxisdata.dataQuality.rules.create",
        "metaxisdata.dataQuality.templates.list",
        "metaxisdata.dataQuality.templates.create",
      ],
    });

    setInput("#dq-composer-title", "Orders have rows");
    setInput("#dq-field-minRows", "1");
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-save-template]")?.click();
    await flushPromises();

    // The dialog seeds its title from the check's title.
    expect(
      document.querySelector<HTMLInputElement>("#dq-save-template-title")?.value
    ).toBe("Orders have rows");
    setInput("#dq-save-template-title", "Reusable row count");
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-submit-template]")?.click();
    await flushPromises();

    expect(mocks.createQualityRuleTemplate).toHaveBeenCalledTimes(1);
    const [template] = mocks.createQualityRuleTemplate.mock.calls[0] as [
      ReturnType<typeof workspaceTemplateFixture>,
    ];
    expect(template.title).toBe("Reusable row count");
    expect(template.ruleType).toBe(QualityRuleType.ROW_COUNT);
    expect(template.severity).toBe(QualitySeverity.WARNING);
    expect(template.config?.config.case).toBe("rowCount");
    // Saving a template is not saving the check: no write, no dry run, no close.
    expect(mocks.createQualityRule).not.toHaveBeenCalled();
    expect(mocks.previewQualityRule).not.toHaveBeenCalled();
    expect(wrapper.emitted("saved")).toBeUndefined();
    // The aside refreshes so the new template is listed.
    expect(mocks.listAllQualityRuleTemplates).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  it("renames and deletes a workspace template from the manage dialog", async () => {
    const template = workspaceTemplateFixture();
    mocks.listAllQualityRuleTemplates.mockResolvedValue([template]);
    const wrapper = await mountComposer({
      permissions: [
        "metaxisdata.dataQuality.rules.create",
        "metaxisdata.dataQuality.templates.list",
        "metaxisdata.dataQuality.templates.update",
        "metaxisdata.dataQuality.templates.delete",
      ],
    });
    await flushPromises();

    document.body
      .querySelector<HTMLElement>(`[data-manage-template="${template.name}"]`)
      ?.click();
    await flushPromises();
    setInput("#dq-manage-template-title", "Renamed credit code");
    await flushPromises();
    document.body
      .querySelector<HTMLElement>("[data-save-template-copy]")
      ?.click();
    await flushPromises();

    expect(mocks.updateQualityRuleTemplate).toHaveBeenCalledTimes(1);
    const [updated, mask] = mocks.updateQualityRuleTemplate.mock.calls[0] as [
      ReturnType<typeof workspaceTemplateFixture>,
      string[],
    ];
    expect(updated.name).toBe(template.name);
    expect(updated.title).toBe("Renamed credit code");
    expect(mask).toEqual(["title", "description"]);

    // Reopen and delete: the delete is a resource call, not a check archive.
    await flushPromises();
    document.body
      .querySelector<HTMLElement>(`[data-manage-template="${template.name}"]`)
      ?.click();
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-delete-template]")?.click();
    await flushPromises();

    expect(mocks.deleteQualityRuleTemplate).toHaveBeenCalledTimes(1);
    expect(mocks.deleteQualityRuleTemplate).toHaveBeenCalledWith(template.name);
    expect(mocks.createQualityRule).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("hides save-as-template for a check the server refuses to template", async () => {
    const permissions = [
      "metaxisdata.dataQuality.rules.update",
      "metaxisdata.dataQuality.templates.create",
    ];
    const storedRule = (
      ruleType: QualityRuleType,
      config: QualityRuleConfig["config"]
    ) =>
      create(QualityRuleSchema, {
        name: "workspaces/ws/qualityRules/template-refused",
        title: "Template refused",
        ruleType,
        state: QualityRuleState.ENABLED,
        target: create(QualityTargetSchema, {
          metaGuid: TABLE,
          metaType: MetaType.TABLE,
          path: create(QualityTargetPathSchema, {
            instance: "inst1",
            database: "db1",
            schema: "public",
            object: "orders",
          }),
          columns: ["status"],
        }),
        config: create(QualityRuleConfigSchema, { config }),
      });

    // The fixed list is the only accepted-values source a template can carry.
    const fixedList = await mountComposer({
      permissions,
      rule: storedRule(QualityRuleType.ACCEPTED_VALUES, {
        case: "acceptedValues",
        value: create(AcceptedValuesConfigSchema, {
          column: "status",
          values: ["open", "closed"],
        }),
      }),
    });
    await flushPromises();
    expect(document.body.querySelector("[data-save-template]")).toBeTruthy();
    fixedList.unmount();

    // A dynamic accepted-values source is target-bound: the server refuses it.
    const dynamic = await mountComposer({
      permissions,
      rule: storedRule(QualityRuleType.ACCEPTED_VALUES, {
        case: "acceptedValues",
        value: create(AcceptedValuesConfigSchema, {
          column: "status",
          field: "status_code",
        }),
      }),
    });
    await flushPromises();
    expect(document.body.querySelector("[data-save-template]")).toBeNull();
    dynamic.unmount();

    // A segment check's grouping columns are target-bound too.
    const segment = await mountComposer({
      permissions,
      rule: storedRule(QualityRuleType.SEGMENT_CHECK, {
        case: "segmentCheck",
        value: create(SegmentCheckConfigSchema, {
          columns: ["region", "channel"],
        }),
      }),
    });
    await flushPromises();
    expect(document.body.querySelector("[data-save-template]")).toBeNull();
    segment.unmount();
  });

  it("does not offer template management without the catalogue permissions", async () => {
    mocks.listAllQualityRuleTemplates.mockResolvedValue([
      workspaceTemplateFixture(),
    ]);
    const wrapper = await mountComposer({
      permissions: [
        "metaxisdata.dataQuality.rules.create",
        "metaxisdata.dataQuality.templates.list",
      ],
    });
    await flushPromises();

    expect(document.body.querySelector("[data-manage-template]")).toBeNull();
    // Built-ins are never manageable either.
    expect(
      document.body.querySelector(
        '[data-template="unifiedSocialCreditCode"] [data-manage-template]'
      )
    ).toBeNull();
    wrapper.unmount();
  });

  it("sends only frequency_tier when the cadence is the only edit", async () => {
    const original = ruleFixture();
    mocks.updateQualityRule.mockResolvedValue(
      ruleFixture({ frequencyTier: QualityFrequencyTier.DAILY })
    );
    const wrapper = await mountComposer({ rule: original });

    await selectOption(
      "#dq-composer-frequency-tier",
      label("dataQuality.frequencyTier.daily")
    );
    dialogButton(label("dataQuality.editor.saveChanges"))?.click();
    await flushPromises();

    expect(mocks.updateQualityRule).toHaveBeenCalledTimes(1);
    const [rule, mask] = mocks.updateQualityRule.mock.calls[0] as [
      QualityRule,
      string[],
    ];
    expect(rule.frequencyTier).toBe(QualityFrequencyTier.DAILY);
    expect(mask).toEqual(["frequency_tier"]);
    wrapper.unmount();
  });
});
