import { create } from "@bufbuild/protobuf";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  QualityAggregateFunction,
  QualityRuleType,
  QualityThresholdMetric,
  QualityThresholdMode,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import {
  emptyBaselineForm,
  emptyConfig,
  type RuleConfigForm as RuleConfigState,
} from "@/utils/dataQualityForm";
import RuleConfigForm from "./RuleConfigForm.vue";

// The cross-table section reads its reference table's columns from the registry.
const mocks = vi.hoisted(() => ({
  getQualityTarget: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityTarget: mocks.getQualityTarget,
}));

beforeEach(() => {
  mocks.getQualityTarget.mockResolvedValue({ targetColumns: [] });
});

function label(key: string): string {
  return i18n.global.t(key);
}

function mountForm(
  ruleType: QualityRuleType,
  config: Partial<RuleConfigState> = {}
) {
  // The standard-code section reads the code-table picker's permission from the
  // auth store, so every mount needs an active Pinia even when this suite does
  // not use code tables.
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, { permissions: [] });
  return mount(RuleConfigForm, {
    props: {
      ruleType,
      modelValue: { ...emptyConfig(), ...config },
      thresholdMetric: QualityThresholdMetric.COUNT,
      thresholdMode: QualityThresholdMode.STATIC,
      baseline: emptyBaselineForm(),
    },
    global: {
      plugins: [i18n, pinia],
      stubs: { RouterLink: { template: "<a><slot /></a>" } },
    },
  });
}

const THRESHOLD_LABEL = () => label("dataQuality.editor.thresholdMetric");

describe("RuleConfigForm", () => {
  // Which types are percent-capable is owned by utils/dataQualityForm.test.ts,
  // which pins the backend allowlist; the form only routes that flag to the
  // selector. One type on each side keeps the routing honest without repeating
  // the catalog as fourteen mounts.
  it.each([
    { ruleType: QualityRuleType.UNIQUE, shown: true },
    { ruleType: QualityRuleType.CUSTOM_SQL, shown: false },
  ])(
    "shows the threshold unit for $ruleType: $shown",
    ({ ruleType, shown }) => {
      const wrapper = mountForm(ruleType);
      expect(wrapper.text().includes(THRESHOLD_LABEL())).toBe(shown);
      wrapper.unmount();
    }
  );

  it("keeps custom SQL thresholds but hides the unit that has no denominator", () => {
    const wrapper = mountForm(QualityRuleType.CUSTOM_SQL);
    expect(wrapper.find("#dq-config-sql").exists()).toBe(true);
    expect(wrapper.text()).not.toContain(THRESHOLD_LABEL());
    expect(wrapper.find("#dq-field-failThreshold").exists()).toBe(true);
    expect(wrapper.find("#dq-field-warnThreshold").exists()).toBe(true);
    wrapper.unmount();
  });

  it("renders the standard-code config under the shared threshold block", () => {
    const wrapper = mountForm(QualityRuleType.STANDARD_CODE, {
      column: "credit_code",
    });
    expect(wrapper.find("#dq-field-standard").exists()).toBe(true);
    expect(wrapper.find("#dq-field-sampleRows").exists()).toBe(true);
    expect(wrapper.text()).toContain(label("dataQuality.editor.codeStandard"));
    expect(wrapper.text()).toContain(label("dataQuality.editor.sampleRows"));
    // The shared block owns fail/warn for a threshold-metric check.
    expect(wrapper.find("#dq-field-failThreshold").exists()).toBe(true);
    expect(wrapper.find("#dq-field-warnThreshold").exists()).toBe(true);
    expect(wrapper.text()).toContain(THRESHOLD_LABEL());
    wrapper.unmount();
  });

  it("renders the segment-check config under the shared threshold block", () => {
    const wrapper = mountForm(QualityRuleType.SEGMENT_CHECK);
    expect(wrapper.find("#dq-field-segmentColumns").exists()).toBe(true);
    expect(wrapper.find("#dq-field-segmentBaselineRuns").exists()).toBe(true);
    expect(wrapper.find("#dq-field-segmentMinOccurrences").exists()).toBe(true);
    expect(wrapper.text()).toContain(
      label("dataQuality.editor.segmentColumns")
    );
    // PERCENT is allowed for this type, so the shared unit select is shown.
    expect(wrapper.text()).toContain(THRESHOLD_LABEL());
    wrapper.unmount();
  });

  it("renders the accepted-values source selector with the fixed list by default", () => {
    const wrapper = mountForm(QualityRuleType.ACCEPTED_VALUES);
    expect(wrapper.find("#dq-field-acceptedSource").exists()).toBe(true);
    expect(wrapper.find("#dq-field-values").exists()).toBe(true);
    wrapper.unmount();
  });

  it("renders the cross-table reference, thresholds and reference filter", () => {
    const wrapper = mountForm(QualityRuleType.CROSS_TABLE, {
      referenceGuid: "inst2;db2;public;orders_ref",
      referenceMetaType: MetaType.TABLE,
      referencePath: {
        instance: "inst2",
        database: "db2",
        schema: "public",
        object: "orders_ref",
      },
      leftAggFunction: QualityAggregateFunction.SUM,
      leftAggColumn: "amount",
    });
    expect(wrapper.find("#dq-field-failThreshold").exists()).toBe(true);
    expect(wrapper.find("#dq-field-warnThreshold").exists()).toBe(true);
    expect(wrapper.find("#dq-field-tolerance").exists()).toBe(true);
    expect(wrapper.find("#dq-field-referenceGuid").exists()).toBe(true);
    expect(wrapper.text()).toContain(
      label("dataQuality.editor.referenceTable")
    );
    expect(wrapper.text()).toContain(
      label("dataQuality.editor.referenceFilter")
    );
    expect(wrapper.text()).not.toContain(THRESHOLD_LABEL());
    wrapper.unmount();
  });

  describe("schema-drift snapshot rows", () => {
    const TARGET_COLUMNS = [
      { name: "id", type: "bigint", nullable: false },
      { name: "email", type: "text", nullable: true },
    ];

    function mountSchemaDrift(
      expectedColumns: Array<{
        name: string;
        type: string;
        nullable?: boolean;
      }>
    ) {
      const model = { ...emptyConfig(), expectedColumns };
      const wrapper = mount(RuleConfigForm, {
        props: {
          ruleType: QualityRuleType.SCHEMA_DRIFT,
          modelValue: model,
          thresholdMetric: QualityThresholdMetric.COUNT,
          thresholdMode: QualityThresholdMode.STATIC,
          baseline: emptyBaselineForm(),
          columnDetails: TARGET_COLUMNS,
        },
        global: { plugins: [i18n] },
      });
      return { wrapper, model };
    }

    function nameInput(wrapper: ReturnType<typeof mount>) {
      return wrapper.find(
        `input[aria-label="${label("dataQuality.editor.columnName")}"]`
      );
    }

    function nameInputs(wrapper: ReturnType<typeof mount>) {
      return wrapper.findAll(
        `input[aria-label="${label("dataQuality.editor.columnName")}"]`
      );
    }

    function typeInput(wrapper: ReturnType<typeof mount>) {
      return wrapper.find(
        `input[aria-label="${label("dataQuality.editor.columnType")}"]`
      );
    }

    function rowCheckbox(wrapper: ReturnType<typeof mount>) {
      return wrapper.find('[role="checkbox"]');
    }

    /** The commit point the component resolves a manual row on. */
    async function commitName(wrapper: ReturnType<typeof mount>) {
      await nameInput(wrapper).trigger("blur");
    }

    it("shows an unset nullability as unchecked and only writes it on toggle", async () => {
      const { wrapper, model } = mountSchemaDrift([
        { name: "id", type: "bigint" },
      ]);
      expect(model.expectedColumns?.[0]?.nullable).toBeUndefined();
      expect(rowCheckbox(wrapper).attributes("aria-checked")).toBe("false");
      expect(wrapper.text()).toContain(
        label("dataQuality.editor.nullableHint")
      );

      await rowCheckbox(wrapper).trigger("click");
      expect(model.expectedColumns?.[0]?.nullable).toBe(true);
      wrapper.unmount();
    });

    it("fills a manual row's type and nullability from a matching target column", async () => {
      const { wrapper, model } = mountSchemaDrift([{ name: "", type: "" }]);
      await nameInput(wrapper).setValue("email");
      // Typing alone resolves nothing; blur is the commit point.
      expect(model.expectedColumns?.[0]?.type).toBe("");
      await commitName(wrapper);

      expect(model.expectedColumns?.[0]).toEqual({
        name: "email",
        type: "text",
        nullable: true,
      });
      expect(rowCheckbox(wrapper).attributes("aria-checked")).toBe("true");
      wrapper.unmount();
    });

    it("keeps a type the reader already typed when a name matches", async () => {
      const { wrapper, model } = mountSchemaDrift([
        { name: "", type: "custom_type" },
      ]);
      await nameInput(wrapper).setValue("id");
      await commitName(wrapper);

      expect(model.expectedColumns?.[0]?.type).toBe("custom_type");
      expect(model.expectedColumns?.[0]?.nullable).toBe(false);
      wrapper.unmount();
    });

    it("clears auto-filled values when the final name matches nothing", async () => {
      const { wrapper, model } = mountSchemaDrift([{ name: "", type: "" }]);
      await nameInput(wrapper).setValue("id");
      await commitName(wrapper);
      expect(model.expectedColumns?.[0]?.type).toBe("bigint");
      expect(model.expectedColumns?.[0]?.nullable).toBe(false);

      await nameInput(wrapper).setValue("idx");
      await commitName(wrapper);
      // `idx` matches no column, so the transient `id` expectations are gone.
      expect(model.expectedColumns?.[0]?.type).toBe("");
      expect(model.expectedColumns?.[0]?.nullable).toBeUndefined();
      wrapper.unmount();
    });

    it("keeps values the reader typed or toggled when the name matches nothing", async () => {
      const { wrapper, model } = mountSchemaDrift([{ name: "", type: "" }]);
      await nameInput(wrapper).setValue("id");
      await commitName(wrapper);

      await typeInput(wrapper).setValue("custom_type");
      await rowCheckbox(wrapper).trigger("click");
      await nameInput(wrapper).setValue("gone");
      await commitName(wrapper);

      expect(model.expectedColumns?.[0]?.type).toBe("custom_type");
      expect(model.expectedColumns?.[0]?.nullable).toBe(true);
      wrapper.unmount();
    });

    it("never overwrites a manual nullability toggle on a later name match", async () => {
      const { wrapper, model } = mountSchemaDrift([{ name: "", type: "" }]);
      await nameInput(wrapper).setValue("email");
      await commitName(wrapper);
      // The target says email is nullable; the reader says it is not.
      expect(model.expectedColumns?.[0]?.nullable).toBe(true);
      await rowCheckbox(wrapper).trigger("click");
      expect(model.expectedColumns?.[0]?.nullable).toBe(false);

      // Committing the same matching name again must not restore the target's bit.
      await nameInput(wrapper).setValue("email");
      await commitName(wrapper);
      expect(model.expectedColumns?.[0]?.nullable).toBe(false);
      wrapper.unmount();
    });

    it("does not clear values that fill-from-target recorded", async () => {
      const { wrapper, model } = mountSchemaDrift([]);
      const fill = wrapper
        .findAll("button")
        .find((button) =>
          button.text().includes(label("dataQuality.editor.fillFromTarget"))
        );
      expect(fill).toBeTruthy();
      await fill?.trigger("click");
      expect(model.expectedColumns).toHaveLength(2);

      const second = nameInputs(wrapper)[1];
      await second?.setValue("gone");
      await second?.trigger("blur");

      // Values the fill recorded are not auto-fill bookkeeping, so they survive.
      expect(model.expectedColumns?.[1]?.type).toBe("text");
      expect(model.expectedColumns?.[1]?.nullable).toBe(true);
      wrapper.unmount();
    });
  });
});
