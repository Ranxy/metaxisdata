import { create } from "@bufbuild/protobuf";
import { DurationSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter, RouterView } from "vue-router";
import FormField from "@/components/ui/form-field/FormField.vue";
import { Select, SelectTrigger } from "@/components/ui/select";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  QualityCodeTableSchema,
  QualityLLMUsageSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  DataQualitySettingSchema,
  DayOfWeek,
  QualityDigestSettingSchema,
  WorkspaceProfileSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import DataQualitySettingsPage from "./DataQualitySettingsPage.vue";

const mocks = vi.hoisted(() => ({
  getWorkspaceProfileSetting: vi.fn(),
  updateDataQualitySetting: vi.fn(),
  listProfiles: vi.fn(),
  getQualityLLMUsage: vi.fn(),
  listAllQualityCodeTables: vi.fn(),
  getQualityCodeTable: vi.fn(),
  createQualityCodeTable: vi.fn(),
  updateQualityCodeTable: vi.fn(),
  deleteQualityCodeTable: vi.fn(),
  listAllInstances: vi.fn(),
  listDatabases: vi.fn(),
}));

vi.mock("@/api/setting", () => ({
  getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
  updateDataQualitySetting: mocks.updateDataQualitySetting,
}));

vi.mock("@/api/llm", () => ({
  listProfiles: mocks.listProfiles,
}));

vi.mock("@/api/instance", () => ({
  listAllInstances: mocks.listAllInstances,
}));

vi.mock("@/api/database", () => ({
  listDatabases: mocks.listDatabases,
}));

vi.mock("@/api/data-quality", () => ({
  getQualityLLMUsage: mocks.getQualityLLMUsage,
  listAllQualityCodeTables: mocks.listAllQualityCodeTables,
  getQualityCodeTable: mocks.getQualityCodeTable,
  createQualityCodeTable: mocks.createQualityCodeTable,
  updateQualityCodeTable: mocks.updateQualityCodeTable,
  deleteQualityCodeTable: mocks.deleteQualityCodeTable,
}));

const PERMISSIONS = [
  "metaxisdata.settings.get",
  "metaxisdata.settings.update",
  "metaxisdata.dataQuality.suggest",
  "metaxisdata.dataQuality.codeTables.list",
  "metaxisdata.dataQuality.codeTables.create",
  "metaxisdata.dataQuality.codeTables.update",
  "metaxisdata.dataQuality.codeTables.delete",
];

const MUNICIPAL = "workspaces/ws/qualityCodeTables/municipal";

function codeTableSummary() {
  return create(QualityCodeTableSchema, {
    name: MUNICIPAL,
    title: "Municipal codes",
    description: "Divisions of the municipality.",
    valueCount: 12,
  });
}

function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

function setTextarea(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLTextAreaElement;
  Object.getOwnPropertyDescriptor(
    HTMLTextAreaElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

/** A button inside one of the page's (teleported) dialogs, by its text. */
function dialogButton(text: string): HTMLElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLElement>('[role="dialog"] button'),
  ].find((button) => button.textContent?.trim() === text);
}

function llmSelect(wrapper: ReturnType<typeof mount>, id: string) {
  return wrapper
    .findAllComponents(Select)
    .find((select) =>
      select
        .findAllComponents(SelectTrigger)
        .some((trigger) => trigger.attributes("id") === id)
    );
}

function llmValue(wrapper: ReturnType<typeof mount>, id: string): unknown {
  return llmSelect(wrapper, id)?.props("modelValue");
}

async function chooseLlm(
  wrapper: ReturnType<typeof mount>,
  id: string,
  value: string
) {
  llmSelect(wrapper, id)?.vm.$emit("update:modelValue", value);
  await flushPromises();
}

async function mountPage(permissions = PERMISSIONS) {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, { permissions });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }],
  });
  await router.push("/settings/data-quality");
  await router.isReady();
  const wrapper = mount(DataQualitySettingsPage, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return wrapper;
}

async function mountRoutedPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, { permissions: PERMISSIONS });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/settings/data-quality",
        component: DataQualitySettingsPage,
      },
      {
        path: "/settings/general",
        component: { template: "<div>general</div>" },
      },
    ],
  });
  await router.push("/settings/data-quality");
  await router.isReady();
  const wrapper = mount(RouterView, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return { wrapper, router };
}

function unsavedDialogButton(label: string): HTMLButtonElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLButtonElement>(
      '[role="dialog"] button'
    ),
  ].find((button) => button.textContent?.trim() === label);
}

function fieldInput(
  wrapper: ReturnType<typeof mount>,
  label: string
): ReturnType<ReturnType<typeof mount>["find"]> | undefined {
  const field = wrapper
    .findAllComponents(FormField)
    .find((candidate) => candidate.props("label") === label);
  return field?.find("input");
}

/** The header's save button. */
function saveButton(wrapper: ReturnType<typeof mount>) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().includes(i18n.global.t("common.save")));
}

/** The digest's weekday select, found by the id its trigger carries. */
function digestDaySelect(wrapper: ReturnType<typeof mount>) {
  return wrapper
    .findAllComponents(Select)
    .find((candidate) => candidate.find("#dq-setting-digest-day").exists());
}

describe("DataQualitySettingsPage", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.clearAllMocks();
    mocks.listAllInstances.mockResolvedValue([]);
    mocks.listDatabases.mockResolvedValue({ databases: [] });
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        // Deliberately excludes the profile the analyses use: the Explain SQL
        // allowlist does not restrict the data quality pages.
        allowedLlmProviderModels: [
          { providerProfile: "llm-provider-profiles/elsewhere", model: "m" },
        ],
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "llmProfiles/p1",
          llmProviderModel: "fast",
          storeFailureSamples: true,
          failureSampleLimit: 20,
          defaultScheduleInterval: create(DurationSchema, {
            seconds: 3_600n,
            nanos: 0,
          }),
          dailyExecutionLimit: 10000,
          dailyLlmAnalysisLimit: 5000,
          llmConcurrencyLimit: 12,
          maxColumnsPerAnalysis: 50,
          sendSampleValuesToLlm: false,
        }),
      })
    );
    mocks.listProfiles.mockResolvedValue({
      profiles: [
        {
          name: "llmProfiles/p1",
          title: "Primary",
          models: [{ name: "fast", enabled: true }],
        },
      ],
    });
    mocks.updateDataQualitySetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {})
    );
    mocks.listAllQualityCodeTables.mockResolvedValue([]);
    mocks.getQualityCodeTable.mockResolvedValue(codeTableSummary());
    mocks.createQualityCodeTable.mockImplementation(async (table) => table);
    mocks.updateQualityCodeTable.mockImplementation(async (table) => table);
    mocks.deleteQualityCodeTable.mockResolvedValue(undefined);
    mocks.getQualityLLMUsage.mockResolvedValue(
      create(QualityLLMUsageSchema, {
        dailyAnalysisUsed: 1200,
        dailyAnalysisLimit: 10000,
        dailyColumnAnalysisUsed: 30,
        dailyColumnAnalysisLimit: 50,
        inFlight: 2,
        concurrencyLimit: 12,
        resetsAt: { seconds: 1_700_035_200n, nanos: 0 },
      })
    );
  });

  it("shows the effective values the server returned", async () => {
    const wrapper = await mountPage();

    expect(
      (
        fieldInput(
          wrapper,
          i18n.global.t("dataQualitySettings.failureSampleLimit")
        )?.element as HTMLInputElement
      ).value
    ).toBe("20");
    expect(
      (wrapper.find("#dq-setting-schedule").element as HTMLInputElement).value
    ).toBe("1");
    expect(
      (
        fieldInput(
          wrapper,
          i18n.global.t("dataQualitySettings.maxColumnsPerAnalysis")
        )?.element as HTMLInputElement
      ).value
    ).toBe("50");
    expect(
      (
        fieldInput(
          wrapper,
          i18n.global.t("dataQualitySettings.dailyLlmAnalysisLimit")
        )?.element as HTMLInputElement
      ).value
    ).toBe("5000");
    expect(
      (
        fieldInput(
          wrapper,
          i18n.global.t("dataQualitySettings.llmConcurrencyLimit")
        )?.element as HTMLInputElement
      ).value
    ).toBe("12");
    // The LLM profile select lists every enabled profile and the stored profile is
    // kept even though the Explain SQL allowlist excludes it.
    expect(wrapper.text()).toContain("Primary");
    expect(wrapper.text()).toContain("fast");
    expect(llmValue(wrapper, "dq-setting-llm-profile")).toBe("llmProfiles/p1");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("fast");
  });

  it("saves the whole section with the expected setting", async () => {
    const wrapper = await mountPage();
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.failureSampleLimit")
    )?.setValue("25");
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.dailyLlmAnalysisLimit")
    )?.setValue("25000");
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.llmConcurrencyLimit")
    )?.setValue("6");

    const save = wrapper
      .findAll("button")
      .find((button) => button.text().includes(i18n.global.t("common.save")));
    expect(save).toBeTruthy();
    await save?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(setting).toMatchObject({
      enableLlmAnalysis: true,
      llmProviderProfile: "llmProfiles/p1",
      llmProviderModel: "fast",
      storeFailureSamples: true,
      failureSampleLimit: 25,
      dailyExecutionLimit: 10000,
      dailyLlmAnalysisLimit: 25000,
      llmConcurrencyLimit: 6,
      maxColumnsPerAnalysis: 50,
    });
    expect(setting.defaultScheduleInterval?.seconds).toBe(3_600n);
  });

  it("reports a bad number inline and does not save", async () => {
    const wrapper = await mountPage();
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.failureSampleLimit")
    )?.setValue("1000");

    const save = wrapper
      .findAll("button")
      .find((button) => button.text().includes(i18n.global.t("common.save")));
    await save?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      i18n.global.t(
        "dataQualitySettings.validation.failureSampleLimitInvalid",
        {
          max: 100,
        }
      )
    );
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
  });

  it("shows the process-wide AI usage counters", async () => {
    const wrapper = await mountPage();

    expect(mocks.getQualityLLMUsage).toHaveBeenCalledTimes(1);
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.usageRatio", {
        used: "1,200",
        limit: "10,000",
      })
    );
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.usageRatio", {
        used: "30",
        limit: "50",
      })
    );
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.usageRatio", {
        used: "2",
        limit: "12",
      })
    );
  });

  it("shows a usage error with a retry that recovers", async () => {
    mocks.getQualityLLMUsage.mockRejectedValueOnce(new Error("usage down"));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.usageFetchFailed")
    );

    mocks.getQualityLLMUsage.mockResolvedValue(
      create(QualityLLMUsageSchema, {
        dailyAnalysisUsed: 5,
        dailyAnalysisLimit: 100,
      })
    );
    const refresh = wrapper
      .findAll("button")
      .find((button) =>
        button.text().includes(i18n.global.t("common.refresh"))
      );
    await refresh?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.usageRatio", {
        used: "5",
        limit: "100",
      })
    );
  });

  it("explains the usage counter is unavailable without the suggest permission", async () => {
    const wrapper = await mountPage([
      "metaxisdata.settings.get",
      "metaxisdata.settings.update",
    ]);

    expect(mocks.getQualityLLMUsage).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.usageNoPermission")
    );
  });

  it("refetches the usage counters after a save", async () => {
    const wrapper = await mountPage();
    expect(mocks.getQualityLLMUsage).toHaveBeenCalledTimes(1);

    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.checkTimeZone")
    )?.setValue("Asia/Shanghai");
    const save = wrapper
      .findAll("button")
      .find((button) => button.text().includes(i18n.global.t("common.save")));
    await save?.trigger("click");
    await flushPromises();

    expect(mocks.getQualityLLMUsage).toHaveBeenCalledTimes(2);
  });

  it("validates the daily column-analysis ceiling inline", async () => {
    const wrapper = await mountPage();
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.dailyColumnAnalysisLimit")
    )?.setValue("1000001");

    const save = wrapper
      .findAll("button")
      .find((button) => button.text().includes(i18n.global.t("common.save")));
    await save?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      i18n.global.t(
        "dataQualitySettings.validation.dailyColumnAnalysisLimitInvalid",
        { max: 1_000_000 }
      )
    );
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
  });

  it("validates the new LLM limits before saving", async () => {
    const wrapper = await mountPage();
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.dailyLlmAnalysisLimit")
    )?.setValue("1000001");
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.llmConcurrencyLimit")
    )?.setValue("65");

    const save = wrapper
      .findAll("button")
      .find((button) => button.text().includes(i18n.global.t("common.save")));
    await save?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(
      i18n.global.t(
        "dataQualitySettings.validation.dailyLlmAnalysisLimitInvalid",
        {
          max: 1_000_000,
        }
      )
    );
    expect(wrapper.text()).toContain(
      i18n.global.t(
        "dataQualitySettings.validation.llmConcurrencyLimitInvalid",
        {
          max: 64,
        }
      )
    );
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
  });

  it("disables the LLM profile when LLM analysis is off", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: false,
          failureSampleLimit: 20,
          defaultScheduleInterval: create(DurationSchema, {
            seconds: 3_600n,
            nanos: 0,
          }),
        }),
      })
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.llmDisabledHint")
    );
    // Both selectors are read-only while the switch is off, so a pair cannot be
    // edited into a state the server would reject.
    expect(
      wrapper.find("#dq-setting-llm-profile").attributes("disabled")
    ).toBeDefined();
    expect(
      wrapper.find("#dq-setting-llm-model").attributes("disabled")
    ).toBeDefined();
  });

  it("clears half a pair when model analysis is turned off", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "llmProfiles/p1",
          llmProviderModel: "fast",
        }),
      })
    );
    mocks.listProfiles.mockResolvedValue({
      profiles: [
        {
          name: "llmProfiles/p1",
          title: "Primary",
          models: [{ name: "fast", enabled: true }],
        },
        {
          name: "llmProfiles/p2",
          title: "Secondary",
          models: [
            { name: "a", enabled: true },
            { name: "b", enabled: true },
          ],
        },
      ],
    });
    const wrapper = await mountPage();

    // Switching to a multi-model profile leaves the model unnamed: half a pair.
    await chooseLlm(wrapper, "dq-setting-llm-profile", "llmProfiles/p2");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");

    // Turning assistance off disables the selectors, so the half pair is cleared
    // rather than left unfixable until the switch is turned back on.
    await wrapper.find("#dq-setting-enable-llm").trigger("click");
    await flushPromises();
    // The select renders its Auto sentinel; the stored pair is empty.
    expect(llmValue(wrapper, "dq-setting-llm-profile")).toBe("-");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");
  });

  it("lists code tables with their value count and updated time", async () => {
    mocks.listAllQualityCodeTables.mockResolvedValue([codeTableSummary()]);
    const wrapper = await mountPage();

    expect(mocks.listAllQualityCodeTables).toHaveBeenCalledTimes(1);
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.codeTablesSection")
    );
    expect(wrapper.text()).toContain("Municipal codes");
    expect(wrapper.text()).toContain("Divisions of the municipality.");
    expect(wrapper.text()).toContain("12");
  });

  it("creates a code table from trimmed, de-duplicated values", async () => {
    const wrapper = await mountPage();

    await wrapper.find("[data-add-code-table]").trigger("click");
    await flushPromises();
    setInput("#dq-code-table-title", "Municipal codes");
    setTextarea("#dq-code-table-description", "Divisions.");
    setTextarea(
      "#dq-code-table-values",
      " 110000 \n# comment\n110000\n310000\n"
    );
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-save-code-table]")?.click();
    await flushPromises();

    expect(mocks.createQualityCodeTable).toHaveBeenCalledTimes(1);
    const [table] = mocks.createQualityCodeTable.mock.calls[0] as [
      ReturnType<typeof codeTableSummary>,
    ];
    expect(table.title).toBe("Municipal codes");
    expect(table.description).toBe("Divisions.");
    expect(table.values).toEqual(["110000", "310000"]);
    // The list refreshes so the new table is visible.
    expect(mocks.listAllQualityCodeTables).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).not.toContain(
      i18n.global.t("dataQualitySettings.codeTableValuesRequired")
    );
    wrapper.unmount();
  });

  it("loads a table's values before editing and replaces them on save", async () => {
    mocks.listAllQualityCodeTables.mockResolvedValue([codeTableSummary()]);
    mocks.getQualityCodeTable.mockResolvedValue(
      create(QualityCodeTableSchema, {
        name: MUNICIPAL,
        title: "Municipal codes",
        description: "Divisions of the municipality.",
        values: ["110000", "310000"],
        valueCount: 2,
      })
    );
    const wrapper = await mountPage();
    await flushPromises();

    await wrapper
      .find(`button[title="${i18n.global.t("common.edit")}"]`)
      .trigger("click");
    await flushPromises();

    expect(mocks.getQualityCodeTable).toHaveBeenCalledWith(MUNICIPAL);
    expect(
      document.querySelector<HTMLTextAreaElement>("#dq-code-table-values")
        ?.value
    ).toBe("110000\n310000");

    setInput("#dq-code-table-title", "Renamed codes");
    setTextarea("#dq-code-table-values", "110000\n310000\n440000");
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-save-code-table]")?.click();
    await flushPromises();

    expect(mocks.updateQualityCodeTable).toHaveBeenCalledTimes(1);
    const [table, mask] = mocks.updateQualityCodeTable.mock.calls[0] as [
      ReturnType<typeof codeTableSummary>,
      string[],
    ];
    expect(table.name).toBe(MUNICIPAL);
    expect(table.title).toBe("Renamed codes");
    expect(table.values).toEqual(["110000", "310000", "440000"]);
    expect(mask).toEqual(["title", "description", "values"]);
    wrapper.unmount();
  });

  it("appends CSV codes to the typed values, parsed in the browser", async () => {
    const wrapper = await mountPage();

    await wrapper.find("[data-add-code-table]").trigger("click");
    await flushPromises();
    setTextarea("#dq-code-table-values", "110000");
    const input = document.querySelector(
      "#dq-code-table-csv"
    ) as HTMLInputElement;
    const file = new File(
      ["310000,Shanghai\n110000,Beijing\n# note\n440000,Shenzhen"],
      "codes.csv",
      { type: "text/csv" }
    );
    Object.defineProperty(input, "files", { value: [file] });
    input.dispatchEvent(new Event("change", { bubbles: true }));
    await flushPromises();

    expect(
      document.querySelector<HTMLTextAreaElement>("#dq-code-table-values")
        ?.value
    ).toBe("110000\n310000\n440000");
    wrapper.unmount();
  });

  it("refuses to save a code table with no values", async () => {
    const wrapper = await mountPage();

    await wrapper.find("[data-add-code-table]").trigger("click");
    await flushPromises();
    setInput("#dq-code-table-title", "Empty table");
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-save-code-table]")?.click();
    await flushPromises();

    expect(mocks.createQualityCodeTable).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain(
      i18n.global.t("dataQualitySettings.codeTableValuesRequired")
    );
    wrapper.unmount();
  });

  it("surfaces the server's refusal when a referenced table is deleted", async () => {
    mocks.listAllQualityCodeTables.mockResolvedValue([codeTableSummary()]);
    mocks.deleteQualityCodeTable.mockRejectedValue(
      new ConnectError(
        "code table is referenced by quality rule orders-have-rows",
        Code.FailedPrecondition
      )
    );
    const wrapper = await mountPage();

    await wrapper
      .find(`button[title="${i18n.global.t("common.delete")}"]`)
      .trigger("click");
    await flushPromises();
    dialogButton(i18n.global.t("common.delete"))?.click();
    await flushPromises();

    expect(mocks.deleteQualityCodeTable).toHaveBeenCalledWith(MUNICIPAL);
    expect(wrapper.text()).toContain(
      "code table is referenced by quality rule orders-have-rows"
    );
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.codeTableDeleteFailed")
    );
    wrapper.unmount();
  });

  it("hides the code-table card without the list permission", async () => {
    const wrapper = await mountPage([
      "metaxisdata.settings.get",
      "metaxisdata.settings.update",
    ]);

    expect(mocks.listAllQualityCodeTables).not.toHaveBeenCalled();
    expect(wrapper.text()).not.toContain(
      i18n.global.t("dataQualitySettings.codeTablesSection")
    );
    wrapper.unmount();
  });

  it("shows the stored weekly digest schedule", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          weeklyDigest: create(QualityDigestSettingSchema, {
            enabled: true,
            dayOfWeek: DayOfWeek.FRIDAY,
            time: "18:30",
            timezone: "Asia/Shanghai",
          }),
        }),
      })
    );
    const wrapper = await mountPage();

    expect(
      wrapper.find("#dq-setting-digest-enabled").attributes("data-state")
    ).toBe("checked");
    expect(
      (
        fieldInput(wrapper, i18n.global.t("dataQualitySettings.digestTime"))
          ?.element as HTMLInputElement
      ).value
    ).toBe("18:30");
    expect(
      (
        fieldInput(wrapper, i18n.global.t("dataQualitySettings.digestTimezone"))
          ?.element as HTMLInputElement
      ).value
    ).toBe("Asia/Shanghai");
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.weekdayFriday")
    );
  });

  it("saves the weekly digest with the rest of the settings", async () => {
    const wrapper = await mountPage();

    await wrapper.find("#dq-setting-digest-enabled").trigger("click");
    await flushPromises();
    await digestDaySelect(wrapper)?.vm.$emit(
      "update:modelValue",
      String(DayOfWeek.SUNDAY)
    );
    await flushPromises();
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.digestTime")
    )?.setValue("07:05");
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.digestTimezone")
    )?.setValue("Europe/Berlin");

    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(setting.weeklyDigest).toMatchObject({
      enabled: true,
      dayOfWeek: DayOfWeek.SUNDAY,
      time: "07:05",
      timezone: "Europe/Berlin",
    });
  });

  it("carries the untouched digest so saving cannot clear it", async () => {
    const wrapper = await mountPage();

    // The header Save is inactive while pristine, so dirty a field that does
    // not touch the digest; the whole message must still carry the untouched one.
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.checkTimeZone")
    )?.setValue("Asia/Shanghai");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    // The whole data_quality field is replaced, so even an untouched digest has
    // to travel with the request.
    expect(setting.weeklyDigest).toMatchObject({
      enabled: false,
      dayOfWeek: DayOfWeek.MONDAY,
      time: "09:00",
      timezone: "UTC",
    });
  });

  it("surfaces the server's digest validation error", async () => {
    const message =
      'weekly_digest.timezone "asia/shanghai" is not a valid IANA time zone';
    mocks.updateDataQualitySetting.mockRejectedValueOnce(
      new ConnectError(message, Code.InvalidArgument)
    );
    const wrapper = await mountPage();

    await wrapper.find("#dq-setting-digest-enabled").trigger("click");
    await flushPromises();
    // The browser accepts the lower-case name, so only the server can reject it.
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.digestTimezone")
    )?.setValue("asia/shanghai");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(message);
  });

  it("keeps the digest controls read-only without settings.update", async () => {
    const wrapper = await mountPage(["metaxisdata.settings.get"]);

    expect(
      wrapper.find("#dq-setting-digest-enabled").attributes("disabled")
    ).toBeDefined();
    expect(
      (
        fieldInput(wrapper, i18n.global.t("dataQualitySettings.digestTimezone"))
          ?.element as HTMLInputElement
      ).disabled
    ).toBe(true);
  });

  it("carries the untouched agent runner switch so saving cannot clear it", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        allowedLlmProviderModels: [
          { providerProfile: "llmProfiles/p1", model: "fast" },
        ],
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "llmProfiles/p1",
          llmProviderModel: "fast",
          agentRunnerEnabled: true,
        }),
      })
    );
    const wrapper = await mountPage();

    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.checkTimeZone")
    )?.setValue("Asia/Shanghai");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    expect(
      mocks.updateDataQualitySetting.mock.calls[0]?.[0]?.agentRunnerEnabled
    ).toBe(true);
  });

  it("carries the untouched sandbox switch and saves a toggled one", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentRunnerEnabled: true,
          agentSandboxEnabled: true,
        }),
      })
    );
    const wrapper = await mountPage();

    // Saving an untouched page round-trips both agent switches; the whole
    // data_quality message is replaced, so a dropped switch would be cleared.
    await fieldInput(
      wrapper,
      i18n.global.t("dataQualitySettings.checkTimeZone")
    )?.setValue("Asia/Shanghai");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();
    const untouched = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(untouched?.agentRunnerEnabled).toBe(true);
    expect(untouched?.agentSandboxEnabled).toBe(true);

    // Toggling the sandbox is part of the unsaved state and reaches the request.
    await wrapper.find("#dq-setting-agent-sandbox").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.unsavedHint")
    );
    mocks.updateDataQualitySetting.mockClear();
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();
    expect(
      mocks.updateDataQualitySetting.mock.calls[0]?.[0]?.agentSandboxEnabled
    ).toBe(false);
  });

  it("clears a stored profile that no longer enables a model", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "llmProfiles/idle",
          llmProviderModel: "fast",
        }),
      })
    );
    mocks.listProfiles.mockResolvedValue({
      profiles: [
        {
          name: "llmProfiles/idle",
          title: "Idle",
          models: [{ name: "fast", enabled: false }],
        },
      ],
    });
    const wrapper = await mountPage();

    // Nothing makes that profile usable, so the form falls back to the automatic
    // choice instead of offering a selection the analyses could not run.
    expect(llmValue(wrapper, "dq-setting-llm-profile")).toBe("-");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");
  });

  it("clears a stored model the profile no longer enables", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "llmProfiles/p1",
          llmProviderModel: "retired",
        }),
      })
    );
    mocks.listProfiles.mockResolvedValue({
      profiles: [
        {
          name: "llmProfiles/p1",
          title: "Primary",
          models: [{ name: "fast", enabled: true }],
        },
      ],
    });
    const wrapper = await mountPage();

    expect(llmValue(wrapper, "dq-setting-llm-profile")).toBe("-");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");
  });

  it("keeps the model picker disabled while the provider is Auto", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "",
          llmProviderModel: "",
        }),
      })
    );
    const wrapper = await mountPage();

    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");
    expect(
      wrapper.find("#dq-setting-llm-model").attributes("disabled")
    ).toBeDefined();
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.llmProfileAuto")
    );
  });

  it("follows the chosen profile's models, keeping, auto-selecting or clearing", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          llmProviderProfile: "llmProfiles/main",
          llmProviderModel: "fast",
        }),
      })
    );
    mocks.listProfiles.mockResolvedValue({
      profiles: [
        {
          name: "llmProfiles/main",
          title: "Main",
          models: [
            { name: "fast", enabled: true },
            { name: "reasoner", enabled: true },
          ],
        },
        {
          name: "llmProfiles/other",
          title: "Other",
          models: [{ name: "fast", enabled: true }],
        },
        {
          name: "llmProfiles/single",
          title: "Single",
          models: [{ name: "only", enabled: true }],
        },
      ],
    });
    const wrapper = await mountPage();

    // A profile that also enables the current model keeps it.
    await chooseLlm(wrapper, "dq-setting-llm-profile", "llmProfiles/other");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("fast");

    // A single enabled model is unambiguous, so it is selected automatically.
    await chooseLlm(wrapper, "dq-setting-llm-profile", "llmProfiles/single");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("only");

    // Several models, none of them the current one: the administrator must choose.
    await chooseLlm(wrapper, "dq-setting-llm-profile", "llmProfiles/main");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");

    // Re-clicking the selected profile does not replace a pinned model.
    await chooseLlm(wrapper, "dq-setting-llm-model", "reasoner");
    await chooseLlm(wrapper, "dq-setting-llm-profile", "llmProfiles/main");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("reasoner");

    // Auto clears the model too; the select renders its "-" sentinel.
    await chooseLlm(wrapper, "dq-setting-llm-profile", "-");
    expect(llmValue(wrapper, "dq-setting-llm-profile")).toBe("-");
    expect(llmValue(wrapper, "dq-setting-llm-model")).toBe("");
  });

  it("explains why nothing is selectable when no profile enables a model", async () => {
    mocks.listProfiles.mockResolvedValue({
      profiles: [
        { name: "llmProfiles/off", title: "Off", models: [{ enabled: false }] },
      ],
    });
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.llmProfileNoProfiles")
    );
    expect(wrapper.text()).not.toContain(
      i18n.global.t("dataQualitySettings.llmProfileHint")
    );
  });

  it("does not claim there are no profiles when the list cannot be read", async () => {
    mocks.listProfiles.mockRejectedValue(new Error("permission denied"));
    const wrapper = await mountPage();

    expect(wrapper.text()).not.toContain(
      i18n.global.t("dataQualitySettings.llmProfileNoProfiles")
    );
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.llmProfileHint")
    );
  });

  it("loads the resolved agent quotas and saves the MiB fields as bytes", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          agentSandboxEnabled: true,
          agentFileMaxBytes: 4n * 1024n * 1024n,
          agentFileMaxAttachmentsPerMessage: 5,
          agentFileMaxUploadsPerWake: 5,
          agentFileDailyFileLimit: 20,
          agentFileDailyByteLimit: 128n * 1024n * 1024n,
        }),
      })
    );
    const wrapper = await mountPage();

    // The API returns the resolved values, so an untouched workspace shows the
    // effective limits instead of an empty field.
    expect(
      (
        wrapper.find("#dq-setting-agent-file-max-mib")
          .element as HTMLInputElement
      ).value
    ).toBe("4");
    expect(
      (
        wrapper.find("#dq-setting-agent-file-max-attachments")
          .element as HTMLInputElement
      ).value
    ).toBe("5");
    expect(
      (
        wrapper.find("#dq-setting-agent-file-daily-mib")
          .element as HTMLInputElement
      ).value
    ).toBe("128");

    await wrapper.find("#dq-setting-agent-file-max-mib").setValue("2");
    await wrapper.find("#dq-setting-agent-file-daily-mib").setValue("64");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(setting.agentFileMaxBytes).toBe(2n * 1024n * 1024n);
    expect(setting.agentFileMaxAttachmentsPerMessage).toBe(5);
    expect(setting.agentFileMaxUploadsPerWake).toBe(5);
    expect(setting.agentFileDailyFileLimit).toBe(20);
    expect(setting.agentFileDailyByteLimit).toBe(64n * 1024n * 1024n);
  });

  it("refuses a single-file limit above the sandbox read limit", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentSandboxEnabled: true,
        }),
      })
    );
    const wrapper = await mountPage();

    await wrapper.find("#dq-setting-agent-file-max-mib").setValue("8");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.validation.agentFileMaxBytesInvalid", {
        min: 0.0625,
        max: 4,
      })
    );
  });

  it("keeps Save inactive while pristine and offers a dirty Save row at the foot", async () => {
    const wrapper = await mountPage();

    expect(saveButton(wrapper)?.attributes("disabled")).toBeDefined();
    expect(wrapper.find("[data-dq-bottom-save]").exists()).toBe(false);

    await wrapper.find("#dq-setting-enable-llm").trigger("click");
    await flushPromises();

    expect(saveButton(wrapper)?.attributes("disabled")).toBeUndefined();
    expect(wrapper.find("[data-dq-bottom-save]").exists()).toBe(true);
    expect(wrapper.find("[data-dq-bottom-save]").text()).toContain(
      i18n.global.t("dataQualitySettings.unsavedHint")
    );

    await wrapper.find("[data-dq-bottom-save] button").trigger("click");
    await flushPromises();
    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
  });

  it("clears a stale validation alert and marks the field once it is fixed", async () => {
    const wrapper = await mountPage();
    const field = wrapper.find("#dq-setting-sample-limit");

    await field.setValue("150");
    await saveButton(wrapper)?.trigger("click");
    await flushPromises();

    const invalid = i18n.global.t(
      "dataQualitySettings.validation.failureSampleLimitInvalid",
      { max: 100 }
    );
    expect(wrapper.text()).toContain(invalid);
    expect(field.attributes("aria-invalid")).toBe("true");
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();

    // Fixing the field updates the summary immediately instead of leaving the
    // old bullet until another save; back at the stored value the form is clean.
    await field.setValue("20");
    await flushPromises();

    expect(wrapper.find("#dq-validation-issues").exists()).toBe(false);
    expect(wrapper.text()).not.toContain(invalid);
    expect(field.attributes("aria-invalid")).toBeUndefined();
    expect(wrapper.find("[data-dq-bottom-save]").exists()).toBe(false);
  });

  it("disables fields whose feature switch is off and explains why", async () => {
    const wrapper = await mountPage();
    const sampleLimit = wrapper.find("#dq-setting-sample-limit")
      .element as HTMLInputElement;
    const fileLimit = wrapper.find("#dq-setting-agent-file-max-mib")
      .element as HTMLInputElement;
    const reportCount = wrapper.find("#dq-setting-agent-report-daily-count")
      .element as HTMLInputElement;

    // The fixture enables failure samples but not the sandbox; its limits and
    // the report-publishing quotas are inert, so they stay disabled.
    expect(sampleLimit.disabled).toBe(false);
    expect(fileLimit.disabled).toBe(true);
    expect(reportCount.disabled).toBe(true);
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.sandboxLimitsDisabledHint")
    );
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.reportQuotasDisabledHint")
    );

    await wrapper.find("#dq-setting-store-samples").trigger("click");
    await flushPromises();
    expect(sampleLimit.disabled).toBe(true);
    expect(wrapper.text()).toContain(
      i18n.global.t("dataQualitySettings.failureSampleLimitDisabledHint")
    );

    await wrapper.find("#dq-setting-agent-sandbox").trigger("click");
    await flushPromises();
    expect(fileLimit.disabled).toBe(false);
    expect(reportCount.disabled).toBe(false);
  });

  it("asks before leaving a dirty form", async () => {
    const { wrapper, router } = await mountRoutedPage();

    await wrapper.find("#dq-setting-enable-llm").trigger("click");
    await flushPromises();

    const navigation = router.push("/settings/general");
    await flushPromises();

    expect(document.body.textContent).toContain(
      i18n.global.t("common.unsaved.title")
    );
    expect(router.currentRoute.value.path).toBe("/settings/data-quality");

    unsavedDialogButton(i18n.global.t("common.unsaved.stay"))?.click();
    await navigation;
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/settings/data-quality");

    const second = router.push("/settings/general");
    await flushPromises();
    unsavedDialogButton(i18n.global.t("common.unsaved.leave"))?.click();
    await second;
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/settings/general");
  });

  it("shows the code-table values error under the Values field", async () => {
    const wrapper = await mountPage();

    await wrapper.find("[data-add-code-table]").trigger("click");
    await flushPromises();
    setInput("#dq-code-table-title", "Empty table");
    await flushPromises();
    document.body.querySelector<HTMLElement>("[data-save-code-table]")?.click();
    await flushPromises();

    const values = document.querySelector<HTMLTextAreaElement>(
      "#dq-code-table-values"
    );
    expect(values?.getAttribute("aria-invalid")).toBe("true");
    expect(values?.getAttribute("aria-describedby")).toBe(
      "dq-code-table-values-error"
    );
    expect(
      document.querySelector("#dq-code-table-values-error")?.textContent?.trim()
    ).toBe(i18n.global.t("dataQualitySettings.codeTableValuesRequired"));
    expect(document.body.textContent).toContain(
      i18n.global.t("dataQualitySettings.codeTableDialogDescription")
    );
    wrapper.unmount();
  });
});
