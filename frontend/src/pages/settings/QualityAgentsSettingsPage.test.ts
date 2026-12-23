import { create } from "@bufbuild/protobuf";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import { Select, SelectItem, SelectTrigger } from "@/components/ui/select";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  QualityAgentAdoptionMode,
  QualityAgentAdoptionSettingSchema,
  QualityAgentSchema,
  QualityAgentState,
  QualityAgentViewerPermissionsSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import type { LlmProviderProfile } from "@/types/proto-es/v1/llm_service_pb";
import {
  DataQualitySettingSchema,
  WorkspaceProfileSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema, UserType } from "@/types/proto-es/v1/user_service_pb";
import QualityAgentsSettingsPage from "./QualityAgentsSettingsPage.vue";

// Radix opens a select on pointerdown and calls pointer-capture APIs that jsdom
// does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};

// Each case mounts its own page; a leftover teleported dialog would answer the next
// case's queries.
enableAutoUnmount(afterEach);

const mocks = vi.hoisted(() => ({
  createQualityAgent: vi.fn(),
  disableQualityAgent: vi.fn(),
  listQualityAgents: vi.fn(),
  pauseQualityAgent: vi.fn(),
  startQualityAgent: vi.fn(),
  transferQualityAgentOwnership: vi.fn(),
  updateQualityAgent: vi.fn(),
  listDatabases: vi.fn(),
  listProfiles: vi.fn(),
  getWorkspaceProfileSetting: vi.fn(),
  updateDataQualitySetting: vi.fn(),
  listAllUsers: vi.fn(),
}));

vi.mock("@/api/data-quality", () => ({
  createQualityAgent: mocks.createQualityAgent,
  disableQualityAgent: mocks.disableQualityAgent,
  listQualityAgents: mocks.listQualityAgents,
  pauseQualityAgent: mocks.pauseQualityAgent,
  startQualityAgent: mocks.startQualityAgent,
  transferQualityAgentOwnership: mocks.transferQualityAgentOwnership,
  updateQualityAgent: mocks.updateQualityAgent,
}));

vi.mock("@/api/database", () => ({ listDatabases: mocks.listDatabases }));

vi.mock("@/api/llm", () => ({ listProfiles: mocks.listProfiles }));

vi.mock("@/api/setting", () => ({
  getWorkspaceProfileSetting: mocks.getWorkspaceProfileSetting,
  updateDataQualitySetting: mocks.updateDataQualitySetting,
}));

vi.mock("@/api/user", () => ({ listAllUsers: mocks.listAllUsers }));

vi.mock("@/lib/notify", () => ({
  notify: { success: vi.fn(), error: vi.fn() },
}));

const mainProfile = "llm-provider-profiles/main";
const secondaryProfile = "llm-provider-profiles/secondary";
const singleProfile = "llm-provider-profiles/single";

function providerProfile(
  name: string,
  title: string,
  models: Array<{ name: string; enabled: boolean }>
): LlmProviderProfile {
  return {
    name,
    title,
    models,
    $typeName: "metaxisdata.v1.LlmProviderProfile",
  } as LlmProviderProfile;
}

function providerProfiles(): LlmProviderProfile[] {
  return [
    providerProfile(mainProfile, "Main", [
      { name: "fast", enabled: true },
      { name: "reasoner", enabled: true },
      { name: "retired", enabled: false },
    ]),
    providerProfile(secondaryProfile, "Secondary", [
      { name: "fast", enabled: true },
      { name: "other", enabled: true },
    ]),
    providerProfile(singleProfile, "Single", [{ name: "only", enabled: true }]),
    providerProfile("llm-provider-profiles/excluded", "Excluded", [
      { name: "x", enabled: true },
    ]),
    providerProfile("llm-provider-profiles/disabled", "Disabled", [
      { name: "idle", enabled: false },
    ]),
  ];
}

function selectById(wrapper: ReturnType<typeof mount>, id: string) {
  return wrapper
    .findAllComponents(Select)
    .find((select) =>
      select
        .findAllComponents(SelectTrigger)
        .some((trigger) => trigger.attributes("id") === id)
    );
}

/** Set a teleported input's value the way a keystroke would. */
function setInput(selector: string, value: string) {
  const element = document.querySelector(selector) as HTMLInputElement;
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )?.set?.call(element, value);
  element.dispatchEvent(new Event("input", { bubbles: true }));
}

function deferred() {
  let resolve!: (value: unknown) => void;
  const promise = new Promise<unknown>((resolved) => {
    resolve = resolved;
  });
  return { promise, resolve };
}

function tokenLimitSaveButton(wrapper: ReturnType<typeof mount>) {
  return wrapper
    .findAll("button")
    .find(
      (button) =>
        button.text().trim() ===
        i18n.global.t("qualityAgents.monthlyTokenLimitSave")
    );
}

/** The value the control renders as chosen. */
function chosen(wrapper: ReturnType<typeof mount>, id: string): unknown {
  return selectById(wrapper, id)?.props("modelValue");
}

/** Pick a value through the select's own event, as the UI would. */
async function choose(
  wrapper: ReturnType<typeof mount>,
  id: string,
  value: string
) {
  selectById(wrapper, id)?.vm.$emit("update:modelValue", value);
  await nextTick();
}

/** Open a select and read the values it offers. */
async function optionValues(
  wrapper: ReturnType<typeof mount>,
  id: string
): Promise<string[]> {
  document
    .querySelector<HTMLElement>(`#${id}`)
    ?.dispatchEvent(
      new MouseEvent("pointerdown", { bubbles: true, button: 0 })
    );
  await flushPromises();
  const items = selectById(wrapper, id)?.findAllComponents(SelectItem) ?? [];
  return items.map((item) => String(item.props("value")));
}

/** Click the checkbox inside the dialog label that carries `text`. */
async function clickDialogCheckbox(text: string) {
  const label = [...(dialog()?.querySelectorAll("label") ?? [])].find(
    (item) => item.textContent?.trim() === text
  );
  await clickCheckboxIn(label);
}

/** Click the checkbox of a label whose long text contains `text`. */
async function clickDialogCheckboxContaining(text: string) {
  const label = [...(dialog()?.querySelectorAll("label") ?? [])].find((item) =>
    item.textContent?.includes(text)
  );
  await clickCheckboxIn(label);
}

async function clickCheckboxIn(label: Element | undefined) {
  (label?.querySelector('[role="checkbox"]') as HTMLElement | null)?.click();
  await flushPromises();
}

function dialog(): HTMLElement | undefined {
  return (
    document.body.querySelector<HTMLElement>('[role="dialog"]') ?? undefined
  );
}

function dialogText(): string {
  return dialog()?.textContent ?? "";
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [...(dialog()?.querySelectorAll("button") ?? [])].find(
    (button) => button.textContent?.trim() === text
  );
}

async function mountPage() {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, {
    name: "users/1",
    email: "admin@example.com",
    state: State.ACTIVE,
    userType: UserType.END_USER,
    permissions: ["metaxisdata.dataQuality.agents.manage"],
  });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/data-quality/agents",
        name: "QualityAgents",
        component: { template: "<div />" },
      },
      {
        path: "/data-quality/agents/:workspace/:agentId",
        name: "QualityAgent",
        component: { template: "<div />" },
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/conversations",
        name: "QualityAgentConversations",
        component: { template: "<div />" },
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/conversations/:conversationId",
        name: "QualityAgentConversation",
        component: { template: "<div />" },
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/channels",
        name: "QualityAgentChannels",
        component: { template: "<div />" },
      },
      { path: "/:pathMatch(.*)*", component: { template: "<div />" } },
    ],
  });
  await router.push("/settings/quality-agents");
  await router.isReady();
  const wrapper = mount(QualityAgentsSettingsPage, {
    global: { plugins: [i18n, pinia, router] },
  });
  await flushPromises();
  return wrapper;
}

async function openCreate(wrapper: ReturnType<typeof mount>) {
  const button = wrapper
    .findAll("button")
    .find(
      (candidate) =>
        candidate.text().trim() === i18n.global.t("qualityAgents.create")
    );
  await button?.trigger("click");
  await flushPromises();
}

async function openEdit(wrapper: ReturnType<typeof mount>) {
  const button = wrapper
    .findAll("button")
    .find(
      (candidate) =>
        candidate.text().trim() === i18n.global.t("qualityAgents.edit")
    );
  await button?.trigger("click");
  await flushPromises();
}

describe("QualityAgentsSettingsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.listQualityAgents.mockResolvedValue([]);
    mocks.listDatabases.mockResolvedValue({
      databases: [{ name: "instances/i/databases/d" }],
      nextPageToken: "",
    });
    mocks.listAllUsers.mockResolvedValue([
      create(UserSchema, {
        name: "users/1",
        email: "owner@example.com",
        state: State.ACTIVE,
        userType: UserType.END_USER,
      }),
      // The system account is listed by ListUsers but cannot own an agent.
      create(UserSchema, {
        name: "users/9",
        email: "support@example.com",
        state: State.ACTIVE,
        userType: UserType.SYSTEM_BOT,
      }),
    ]);
    mocks.listProfiles.mockResolvedValue({ profiles: providerProfiles() });
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        allowedLlmProviderModels: [
          { providerProfile: mainProfile, model: "fast" },
          { providerProfile: secondaryProfile, model: "fast" },
          { providerProfile: singleProfile, model: "only" },
        ],
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentRunnerEnabled: true,
          agentMonthlyTokenLimit: 1_000_000_000n,
        }),
      })
    );
    mocks.createQualityAgent.mockResolvedValue({ agent: undefined });
    mocks.updateQualityAgent.mockResolvedValue(undefined);
    mocks.updateDataQualitySetting.mockImplementation(async (setting) =>
      create(WorkspaceProfileSettingSchema, { dataQuality: setting })
    );
  });

  it("offers every profile that enables a model, ignoring the ExplainSQL allowlist", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);

    // The fixture's allowed_llm_provider_models admits only three profiles, and
    // `excluded` is outside it; it is still offered because that allowlist
    // restricts Explain SQL only and an agent may pin any enabled model.
    expect(await optionValues(wrapper, "qa-provider")).toEqual([
      mainProfile,
      secondaryProfile,
      singleProfile,
      "llm-provider-profiles/excluded",
    ]);
    // An empty pair explains why the primary action is disabled.
    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.providerRequiredHint")
    );
  });

  it("follows the chosen profile's models and sends the pair on create", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);

    await choose(wrapper, "qa-provider", mainProfile);
    // Several enabled models require an explicit choice, because their price and
    // quality differ.
    expect(chosen(wrapper, "qa-model")).toBe("");

    setInput("#qa-name", "Agent A");
    await nextTick();
    await choose(wrapper, "qa-model", "reasoner");
    await clickDialogCheckbox("d");
    const createButton = dialogButton(
      i18n.global.t("qualityAgents.createAction")
    );
    expect(createButton?.disabled).toBe(false);
    createButton?.click();
    await flushPromises();

    expect(mocks.createQualityAgent).toHaveBeenCalledTimes(1);
    const request = mocks.createQualityAgent.mock.calls[0]?.[0];
    expect(request.config).toMatchObject({
      providerProfile: mainProfile,
      providerModel: "reasoner",
    });
    // Per-agent budgets were removed; the workspace limit is the only token
    // control and it is not part of an agent's create payload.
    expect(request.config).not.toHaveProperty("budget");
  });

  it("edits an agent without a per-agent budget section or mask", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/a",
        displayName: "Agent A",
        owner: "users/1",
        providerProfile: mainProfile,
        providerModel: "fast",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.ACTIVE,
      }),
    ]);
    const wrapper = await mountPage();
    await openEdit(wrapper);

    expect(dialogText()).not.toContain("Budget and limits");
    expect(dialogText()).not.toContain("Tokens/hour");

    dialogButton(i18n.global.t("qualityAgents.saveAction"))?.click();
    await flushPromises();
    const [, paths] = mocks.updateQualityAgent.mock.calls[0] ?? [];
    expect(paths).not.toContain("budget");
  });

  it("shows the resolved workspace monthly token limit and saves a new one", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");
    expect((input.element as HTMLInputElement).value).toBe("1000000000");

    // The page mirrors the server-returned limit verbatim; resolving a stored
    // 0 to the default (1,000,000,000) is the server's job, so the input
    // already holds what would be enforced.
    const save = tokenLimitSaveButton(wrapper);
    expect(save?.attributes("disabled")).toBeDefined();

    await input.setValue("2000000000");
    await flushPromises();
    expect(save?.attributes("disabled")).toBeUndefined();
    await save?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(setting.agentMonthlyTokenLimit).toBe(2_000_000_000n);
    // Saving the limit replaces the whole data_quality message; the runner
    // switch read at load goes back untouched.
    expect(setting.agentRunnerEnabled).toBe(true);
    expect((input.element as HTMLInputElement).value).toBe("2000000000");
  });

  it("shows a server-returned zero limit verbatim instead of inventing the default", async () => {
    mocks.getWorkspaceProfileSetting.mockResolvedValue(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentRunnerEnabled: true,
          agentMonthlyTokenLimit: 0n,
        }),
      })
    );
    const wrapper = await mountPage();

    expect(
      (wrapper.find("#qa-monthly-token-limit").element as HTMLInputElement)
        .value
    ).toBe("0");
  });

  it("rejects raw or out-of-range token limits without saving", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");
    const save = tokenLimitSaveButton(wrapper);

    // Raw strings a number input would have normalized away are refused too.
    for (const invalid of ["-5", "1.5", "1,000", " 100 ", "abc", "1e", "1e9"]) {
      await input.setValue(invalid);
      await flushPromises();
      await save?.trigger("click");
      await flushPromises();
      expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
      expect(wrapper.text()).toContain(
        i18n.global.t("qualityAgents.monthlyTokenLimitInvalid")
      );
      expect(input.attributes("aria-invalid")).toBe("true");
    }

    await input.setValue("99999999999999999999");
    await flushPromises();
    await save?.trigger("click");
    await flushPromises();
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgents.monthlyTokenLimitTooLarge")
    );

    await input.setValue("0");
    await flushPromises();
    await save?.trigger("click");
    await flushPromises();
    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    expect(
      mocks.updateDataQualitySetting.mock.calls[0]?.[0]?.agentMonthlyTokenLimit
    ).toBe(0n);
  });

  it("saves a blank limit as 0n instead of refusing it", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");
    const save = tokenLimitSaveButton(wrapper);

    await input.setValue("");
    await flushPromises();
    expect(save?.attributes("disabled")).toBeUndefined();
    await save?.trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    expect(
      mocks.updateDataQualitySetting.mock.calls[0]?.[0]?.agentMonthlyTokenLimit
    ).toBe(0n);
  });

  it("does not save an unchanged limit on Enter", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");

    input.element.dispatchEvent(
      new KeyboardEvent("keyup", { key: "Enter", bubbles: true })
    );
    await flushPromises();

    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
  });

  it("saves a changed limit on Enter", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");

    await input.setValue("2000000000");
    await flushPromises();
    input.element.dispatchEvent(
      new KeyboardEvent("keyup", { key: "Enter", bubbles: true })
    );
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    expect(
      mocks.updateDataQualitySetting.mock.calls[0]?.[0]?.agentMonthlyTokenLimit
    ).toBe(2_000_000_000n);
  });

  it("saves the switch alone when the limit is unchanged", async () => {
    const wrapper = await mountPage();

    await wrapper.find("#qa-runner-enabled").trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(setting.agentRunnerEnabled).toBe(false);
    expect(setting.agentMonthlyTokenLimit).toBe(1_000_000_000n);
    expect(wrapper.find("#qa-runner-enabled").attributes("data-state")).toBe(
      "checked"
    );
  });

  it("merges a dirty valid limit into the switch save and reports one save", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");
    const save = tokenLimitSaveButton(wrapper);

    await input.setValue("2000000000");
    await flushPromises();
    await wrapper.find("#qa-runner-enabled").trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).toHaveBeenCalledTimes(1);
    const setting = mocks.updateDataQualitySetting.mock.calls[0]?.[0];
    expect(setting.agentRunnerEnabled).toBe(false);
    expect(setting.agentMonthlyTokenLimit).toBe(2_000_000_000n);
    // Both fields were written in one message, so both shown states refresh.
    expect(wrapper.find("#qa-runner-enabled").attributes("data-state")).toBe(
      "checked"
    );
    expect((input.element as HTMLInputElement).value).toBe("2000000000");
    expect(save?.attributes("disabled")).toBeDefined();
    expect(notify.success).toHaveBeenCalledWith(
      i18n.global.t("qualityAgents.saved")
    );
  });

  it("stops the switch save when the dirty limit is invalid", async () => {
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");

    await input.setValue("abc");
    await flushPromises();
    await wrapper.find("#qa-runner-enabled").trigger("click");
    await flushPromises();

    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();
    expect(notify.success).not.toHaveBeenCalled();
    expect(notify.error).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgents.monthlyTokenLimitInvalid")
    );
    // The switch stays where the server's value put it.
    expect(wrapper.find("#qa-runner-enabled").attributes("data-state")).toBe(
      "unchecked"
    );
  });

  it("disables the limit controls while the switch save is in flight", async () => {
    const pending = deferred();
    mocks.updateDataQualitySetting.mockReturnValueOnce(pending.promise);
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");
    const save = tokenLimitSaveButton(wrapper);

    await input.setValue("2000000000");
    await flushPromises();
    expect(save?.attributes("disabled")).toBeUndefined();

    await wrapper.find("#qa-runner-enabled").trigger("click");
    await flushPromises();

    expect(input.attributes("disabled")).toBeDefined();
    expect(save?.attributes("disabled")).toBeDefined();

    pending.resolve(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentRunnerEnabled: false,
          agentMonthlyTokenLimit: 2_000_000_000n,
        }),
      })
    );
    await flushPromises();

    expect(input.attributes("disabled")).toBeUndefined();
    expect((input.element as HTMLInputElement).value).toBe("2000000000");
    expect(save?.attributes("disabled")).toBeDefined();
  });

  it("disables the switch while the limit save is in flight", async () => {
    const pending = deferred();
    mocks.updateDataQualitySetting.mockReturnValueOnce(pending.promise);
    const wrapper = await mountPage();
    const input = wrapper.find("#qa-monthly-token-limit");
    const save = tokenLimitSaveButton(wrapper);

    await input.setValue("2000000000");
    await flushPromises();
    await save?.trigger("click");
    await flushPromises();

    expect(
      wrapper.find("#qa-runner-enabled").attributes("disabled")
    ).toBeDefined();
    expect(input.attributes("disabled")).toBeDefined();

    pending.resolve(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentRunnerEnabled: true,
          agentMonthlyTokenLimit: 2_000_000_000n,
        }),
      })
    );
    await flushPromises();

    expect(
      wrapper.find("#qa-runner-enabled").attributes("disabled")
    ).toBeUndefined();
    expect(save?.attributes("disabled")).toBeDefined();
  });

  it("keeps an enabled model, auto-selects a single one and ignores a same-value click", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);

    await choose(wrapper, "qa-provider", mainProfile);
    await choose(wrapper, "qa-model", "reasoner");

    // Clicking the already-selected provider must not silently move the model.
    await choose(wrapper, "qa-provider", mainProfile);
    expect(chosen(wrapper, "qa-model")).toBe("reasoner");

    // A profile that does not enable the current model requires a new choice.
    await choose(wrapper, "qa-provider", secondaryProfile);
    expect(chosen(wrapper, "qa-model")).toBe("");

    // A profile that also enables the current model keeps it.
    await choose(wrapper, "qa-model", "fast");
    await choose(wrapper, "qa-provider", mainProfile);
    expect(chosen(wrapper, "qa-model")).toBe("fast");

    // A profile that enables exactly one model selects it; several require a choice.
    await choose(wrapper, "qa-provider", singleProfile);
    expect(chosen(wrapper, "qa-model")).toBe("only");
  });

  it("keeps an unavailable stored pair, marks it and still saves other edits", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/a",
        displayName: "Agent A",
        owner: "users/1",
        providerProfile: "llm-provider-profiles/gone",
        providerModel: "ghost",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.PAUSED,
      }),
    ]);
    const wrapper = await mountPage();

    // The list marks the pair and does not invent a title it could not load.
    expect(wrapper.text()).toContain(
      "llm-provider-profiles/gone · ghost (unavailable)"
    );

    await openEdit(wrapper);
    // An edit keeps a stored value it can no longer resolve, marked instead of
    // silently cleared.
    expect(chosen(wrapper, "qa-provider")).toBe("llm-provider-profiles/gone");
    expect(chosen(wrapper, "qa-model")).toBe("ghost");
    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.providerUnavailableHint")
    );

    const save = dialogButton(i18n.global.t("qualityAgents.saveAction"));
    // The server accepts an update that leaves the stale pair alone, so an unrelated
    // edit is not a dead end.
    expect(save?.disabled).toBe(false);
    save?.click();
    await flushPromises();

    expect(mocks.updateQualityAgent).toHaveBeenCalledTimes(1);
    const [entity, paths] = mocks.updateQualityAgent.mock.calls[0] ?? [];
    expect(entity.providerProfile).toBe("llm-provider-profiles/gone");
    expect(entity.providerModel).toBe("ghost");
    // An unchanged pair is not rewritten, so a dialog opened earlier cannot revert a
    // provider change made meanwhile.
    expect(paths).not.toContain("provider_profile");
    expect(paths).not.toContain("provider_model");
  });

  it("writes both pair paths when the model changes", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/c",
        displayName: "Agent C",
        owner: "users/1",
        providerProfile: mainProfile,
        providerModel: "fast",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.ACTIVE,
      }),
    ]);
    const wrapper = await mountPage();
    await openEdit(wrapper);

    await choose(wrapper, "qa-model", "reasoner");
    dialogButton(i18n.global.t("qualityAgents.saveAction"))?.click();
    await flushPromises();

    expect(mocks.updateQualityAgent).toHaveBeenCalledTimes(1);
    const [entity, paths] = mocks.updateQualityAgent.mock.calls[0] ?? [];
    expect(entity.providerModel).toBe("reasoner");
    expect(paths).toEqual(
      expect.arrayContaining(["provider_profile", "provider_model"])
    );
  });

  it("reports an unreadable profile list instead of marking pairs unavailable", async () => {
    mocks.listProfiles.mockRejectedValue(new Error("permission denied"));
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/a",
        displayName: "Agent A",
        owner: "users/1",
        providerProfile: mainProfile,
        providerModel: "fast",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.PAUSED,
      }),
    ]);
    const wrapper = await mountPage();

    // The title is unknown when the list failed, but the pair is not called unavailable.
    expect(wrapper.text()).toContain(`${mainProfile} · fast`);
    expect(wrapper.text()).not.toContain(
      i18n.global.t("qualityAgents.providerUnavailable")
    );
    await openEdit(wrapper);
    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.providerProfilesError")
    );
  });

  it("treats a profile outside the ExplainSQL allowlist as available", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/e",
        displayName: "Agent E",
        owner: "users/1",
        // Enabled, but deliberately absent from the workspace allowlist.
        providerProfile: "llm-provider-profiles/excluded",
        providerModel: "x",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.PAUSED,
      }),
    ]);
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Excluded · x");
    expect(wrapper.text()).not.toContain(
      i18n.global.t("qualityAgents.providerUnavailable")
    );

    await openEdit(wrapper);
    // The stored pair resolves against the profile list, so the dialog opens on it.
    expect(chosen(wrapper, "qa-provider")).toBe(
      "llm-provider-profiles/excluded"
    );
    expect(chosen(wrapper, "qa-model")).toBe("x");
    expect(dialogText()).not.toContain(
      i18n.global.t("qualityAgents.providerUnavailableHint")
    );
  });

  it("marks a stored pair whose profile enables no model as unavailable", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/f",
        displayName: "Agent F",
        owner: "users/1",
        providerProfile: "llm-provider-profiles/disabled",
        providerModel: "idle",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.PAUSED,
      }),
    ]);
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      `Disabled · idle (${i18n.global.t("qualityAgents.providerUnavailable")})`
    );

    await openEdit(wrapper);
    // The stale pair is kept, marked, and an unrelated edit can still be saved.
    expect(chosen(wrapper, "qa-provider")).toBe(
      "llm-provider-profiles/disabled"
    );
    expect(chosen(wrapper, "qa-model")).toBe("idle");
    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.providerUnavailableHint")
    );
    expect(
      dialogButton(i18n.global.t("qualityAgents.saveAction"))?.disabled
    ).toBe(false);
  });

  it("shows not-configured for an agent without a pair", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/b",
        displayName: "Agent B",
        owner: "users/1",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.DRAFT,
      }),
    ]);
    const wrapper = await mountPage();
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgents.providerNotConfigured")
    );
  });

  it("round-trips OFF instead of coercing it to PAUSED", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/g",
        displayName: "Agent G",
        owner: "users/1",
        providerProfile: mainProfile,
        providerModel: "fast",
        capabilities: ["suggest", "adopt"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.ACTIVE,
        adoption: create(QualityAgentAdoptionSettingSchema, {
          mode: QualityAgentAdoptionMode.OFF,
        }),
      }),
    ]);
    const wrapper = await mountPage();
    await openEdit(wrapper);

    // The stored OFF is shown as OFF, not silently turned into PAUSED.
    expect(
      wrapper
        .findAllComponents(Select)
        .some((select) => select.props("modelValue") === "off")
    ).toBe(true);
    dialogButton(i18n.global.t("qualityAgents.saveAction"))?.click();
    await flushPromises();
    const [edited] = mocks.updateQualityAgent.mock.calls[0] ?? [];
    expect(edited.adoption.mode).toBe(QualityAgentAdoptionMode.OFF);
  });

  it("sends each adoption mode chosen on create, OFF included", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);
    setInput("#qa-name", "Agent H");
    await nextTick();
    await choose(wrapper, "qa-provider", mainProfile);
    await choose(wrapper, "qa-model", "fast");
    await clickDialogCheckbox("d");
    // Enabling adopt reveals its controls; pick OFF explicitly.
    await clickDialogCheckboxContaining(
      i18n.global.t("qualityAgents.capabilityAdopt")
    );
    const adoption = wrapper
      .findAllComponents(Select)
      .find((select) => select.props("modelValue") === "paused");
    expect(adoption).toBeDefined();
    adoption?.vm.$emit("update:modelValue", "off");
    await nextTick();
    dialogButton(i18n.global.t("qualityAgents.createAction"))?.click();
    await flushPromises();
    expect(
      mocks.createQualityAgent.mock.calls[0]?.[0].config.adoption.mode
    ).toBe(QualityAgentAdoptionMode.OFF);
  });

  it("does not render or save the workspace switch before its setting loads", async () => {
    let resolveSetting!: (value: ReturnType<typeof create>) => void;
    const pending = new Promise((resolve) => {
      resolveSetting = resolve;
    });
    mocks.getWorkspaceProfileSetting.mockReturnValueOnce(pending);
    const wrapper = await mountPage();

    // The switch must not be shown from a default value: a click would write an
    // empty data_quality message over the stored workspace settings.
    expect(wrapper.find("#qa-runner-enabled").exists()).toBe(false);
    expect(wrapper.find("#qa-monthly-token-limit").exists()).toBe(false);
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();

    resolveSetting(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          enableLlmAnalysis: true,
          agentRunnerEnabled: true,
          agentMonthlyTokenLimit: 1_000_000_000n,
        }),
      })
    );
    await flushPromises();

    expect(wrapper.find("#qa-runner-enabled").attributes("data-state")).toBe(
      "unchecked"
    );
    expect(
      (wrapper.find("#qa-monthly-token-limit").element as HTMLInputElement)
        .value
    ).toBe("1000000000");
  });

  it("keeps the workspace switch unavailable after a failed setting read and recovers on retry", async () => {
    mocks.getWorkspaceProfileSetting.mockRejectedValueOnce(new Error("boom"));
    const wrapper = await mountPage();

    expect(wrapper.find("#qa-runner-enabled").exists()).toBe(false);
    expect(wrapper.find("#qa-monthly-token-limit").exists()).toBe(false);
    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgents.settingLoadFailed")
    );
    expect(mocks.updateDataQualitySetting).not.toHaveBeenCalled();

    mocks.getWorkspaceProfileSetting.mockResolvedValueOnce(
      create(WorkspaceProfileSettingSchema, {
        dataQuality: create(DataQualitySettingSchema, {
          agentRunnerEnabled: false,
          agentMonthlyTokenLimit: 1_000_000_000n,
        }),
      })
    );
    const retry = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === i18n.global.t("common.retry"));
    await retry?.trigger("click");
    await flushPromises();

    expect(wrapper.find("#qa-runner-enabled").attributes("data-state")).toBe(
      "checked"
    );
    expect(
      (wrapper.find("#qa-monthly-token-limit").element as HTMLInputElement)
        .value
    ).toBe("1000000000");
  });

  it("defaults the owner to the current member and never offers system accounts", async () => {
    const wrapper = await mountPage();
    await openCreate(wrapper);

    expect(chosen(wrapper, "qa-owner")).toBe("users/1");
    expect(await optionValues(wrapper, "qa-owner")).toEqual(["users/1"]);
    // The hint explains the constraint without exposing the system account.
    expect(dialogText()).toContain(i18n.global.t("qualityAgents.ownerHint"));
  });

  it("asks before permanently disabling an agent", async () => {
    const agent = create(QualityAgentSchema, {
      name: "workspaces/ws/qualityAgents/a",
      displayName: "Agent A",
      owner: "users/1",
      providerProfile: mainProfile,
      providerModel: "fast",
      capabilities: ["suggest"],
      databases: ["instances/i/databases/d"],
      state: QualityAgentState.PAUSED,
    });
    mocks.listQualityAgents.mockResolvedValue([agent]);
    const wrapper = await mountPage();

    const disable = wrapper
      .findAll("button")
      .find(
        (button) =>
          button.text().trim() === i18n.global.t("qualityAgents.disable")
      );
    await disable?.trigger("click");
    await flushPromises();

    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.disableConfirmTitle")
    );
    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.disableConfirm")
    );
    expect(dialogText()).toContain("Agent A");
    expect(mocks.disableQualityAgent).not.toHaveBeenCalled();

    dialogButton(i18n.global.t("common.cancel"))?.click();
    await flushPromises();
    expect(mocks.disableQualityAgent).not.toHaveBeenCalled();
    expect(dialog()).toBeUndefined();

    await disable?.trigger("click");
    await flushPromises();
    dialogButton(i18n.global.t("qualityAgents.disableConfirmAction"))?.click();
    await flushPromises();

    expect(mocks.disableQualityAgent).toHaveBeenCalledTimes(1);
    expect(mocks.disableQualityAgent).toHaveBeenCalledWith(agent.name);
  });

  it("offers Start after creation only while creating, not while editing", async () => {
    mocks.listQualityAgents.mockResolvedValue([
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/a",
        displayName: "Agent A",
        owner: "users/1",
        providerProfile: mainProfile,
        providerModel: "fast",
        capabilities: ["suggest"],
        databases: ["instances/i/databases/d"],
        state: QualityAgentState.PAUSED,
      }),
    ]);
    const wrapper = await mountPage();

    await openEdit(wrapper);
    expect(dialogText()).not.toContain(i18n.global.t("qualityAgents.startNow"));
    dialogButton(i18n.global.t("common.cancel"))?.click();
    await flushPromises();

    await openCreate(wrapper);
    expect(dialogText()).toContain(i18n.global.t("qualityAgents.startNow"));
  });

  it("shows a retryable error instead of the empty state when the list fails", async () => {
    mocks.listQualityAgents.mockRejectedValueOnce(new Error("list failed"));
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain(
      i18n.global.t("qualityAgents.agentsLoadFailed")
    );
    expect(wrapper.text()).not.toContain(
      i18n.global.t("qualityAgents.emptyTitle")
    );

    const retry = wrapper
      .findAll("button")
      .find((button) => button.text().trim() === i18n.global.t("common.retry"));
    await retry?.trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain(i18n.global.t("qualityAgents.emptyTitle"));
  });

  it("reports a database load failure instead of claiming no databases exist", async () => {
    mocks.listDatabases.mockRejectedValueOnce(new Error("db failed"));
    const wrapper = await mountPage();
    await openCreate(wrapper);

    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.databasesLoadFailed")
    );
    expect(dialogText()).not.toContain(
      i18n.global.t("qualityAgents.noDatabases")
    );

    mocks.listDatabases.mockResolvedValueOnce({
      databases: [{ name: "instances/i/databases/d" }],
      nextPageToken: "",
    });
    const retry = dialogButton(i18n.global.t("common.retry"));
    retry?.click();
    await flushPromises();

    expect(dialogText()).toContain("d");
    expect(dialogText()).not.toContain(
      i18n.global.t("qualityAgents.databasesLoadFailed")
    );
  });

  it("filters the database scope and counts selected databases", async () => {
    mocks.listDatabases.mockResolvedValue({
      databases: [
        { name: "instances/i/databases/alpha" },
        { name: "instances/i/databases/beta" },
      ],
      nextPageToken: "",
    });
    const wrapper = await mountPage();
    await openCreate(wrapper);

    setInput("#qa-database-search", "alp");
    await nextTick();
    expect(dialogText()).toContain("alpha");
    expect(dialogText()).not.toContain("beta");

    await clickDialogCheckbox("alpha");
    expect(dialogText()).toContain(
      i18n.global.t("qualityAgents.databasesSelected", { count: 1 })
    );
  });

  it("transfers ownership through the dedicated RPC", async () => {
    const agent = create(QualityAgentSchema, {
      name: "workspaces/ws/qualityAgents/t",
      displayName: "Agent T",
      owner: "users/1",
      databases: ["instances/i/databases/d"],
      state: QualityAgentState.ACTIVE,
      viewerPermissions: create(QualityAgentViewerPermissionsSchema, {
        canTransferOwnership: true,
      }),
    });
    mocks.listQualityAgents.mockResolvedValue([agent]);
    mocks.listAllUsers.mockResolvedValue([
      create(UserSchema, { name: "users/1", email: "owner@example.com" }),
      create(UserSchema, { name: "users/2", email: "new@example.com" }),
    ]);
    mocks.transferQualityAgentOwnership.mockResolvedValue(agent);
    const wrapper = await mountPage();
    const transfer = wrapper
      .findAll("button")
      .find(
        (button) =>
          button.text().trim() ===
          i18n.global.t("qualityAgentChannels.transfer")
      );
    await transfer?.trigger("click");
    await flushPromises();
    await choose(wrapper, "qa-settings-transfer-owner", "users/2");
    dialogButton(
      i18n.global.t("qualityAgentChannels.confirmTransfer")
    )?.click();
    await flushPromises();
    expect(mocks.transferQualityAgentOwnership).toHaveBeenCalledWith(
      "workspaces/ws/qualityAgents/t",
      "users/2"
    );
  });
});
