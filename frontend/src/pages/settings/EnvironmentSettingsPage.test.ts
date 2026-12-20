import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { notify } from "@/lib/notify";
import { i18n } from "@/locales";
import { useAuthStore } from "@/store/modules/auth";
import {
  type Environment,
  EnvironmentSchema,
} from "@/types/proto-es/v1/environment_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import EnvironmentSettingsPage from "./EnvironmentSettingsPage.vue";

const mocks = vi.hoisted(() => ({
  listAllEnvironments: vi.fn(),
  createEnvironment: vi.fn(),
  updateEnvironment: vi.fn(),
  deleteEnvironment: vi.fn(),
}));

vi.mock("@/api/environment", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/environment")>();
  return {
    ...actual,
    listAllEnvironments: mocks.listAllEnvironments,
    createEnvironment: mocks.createEnvironment,
    updateEnvironment: mocks.updateEnvironment,
    deleteEnvironment: mocks.deleteEnvironment,
  };
});

vi.mock("@/lib/notify", () => ({
  notify: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
    info: vi.fn(),
  },
}));

const PERMISSIONS = [
  "metaxisdata.environments.list",
  "metaxisdata.settings.get",
  "metaxisdata.settings.update",
];

function environment(
  name: string,
  title: string,
  instanceCount: number,
  color = ""
): Environment {
  return create(EnvironmentSchema, { name, title, instanceCount, color });
}

function defaultEnvironments() {
  return [
    environment("environments/test", "Test", 2),
    environment("environments/prod", "Prod", 1),
    environment("environments/scratch", "Scratch", 0, "blue"),
  ];
}

function mountPage(permissions = PERMISSIONS) {
  const pinia = createPinia();
  setActivePinia(pinia);
  useAuthStore().user = create(UserSchema, { permissions });
  return mount(EnvironmentSettingsPage, {
    global: { plugins: [i18n, pinia] },
    attachTo: document.body,
  });
}

function buttonsByText(
  text: string,
  root: ParentNode = document
): HTMLButtonElement[] {
  return Array.from(root.querySelectorAll("button")).filter(
    (button) => button.textContent?.trim() === text
  );
}

/** Row actions are icon-only; their accessible name comes from aria-label. */
function actionButtons(label: string): HTMLButtonElement[] {
  return Array.from(
    document.querySelectorAll<HTMLButtonElement>(
      `button[aria-label="${label}"]`
    )
  );
}

/** The dialog is teleported out of the wrapper, so its buttons are queried in the document. */
function dialogButtonsByText(text: string): HTMLButtonElement[] {
  const dialog = document.querySelector('[role="dialog"]');
  return dialog ? buttonsByText(text, dialog) : [];
}

function dialogElement(): HTMLElement {
  const dialog = document.querySelector('[role="dialog"]');
  if (!(dialog instanceof HTMLElement)) {
    throw new Error("dialog not open");
  }
  return dialog;
}

function inputByLabel(label: string): HTMLInputElement | null {
  const field = Array.from(document.querySelectorAll("label")).find(
    (element) =>
      element.getAttribute("for") &&
      element.textContent?.trim().startsWith(label)
  );
  const id = field?.getAttribute("for");
  return id ? (document.getElementById(id) as HTMLInputElement | null) : null;
}

async function setInput(input: HTMLInputElement | null, value: string) {
  if (!input) {
    throw new Error("input not found");
  }
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
  await flushPromises();
}

function deleteButtonFor(title: string): HTMLButtonElement {
  const row = Array.from(document.querySelectorAll("tbody tr")).find((tr) =>
    tr.textContent?.includes(title)
  );
  const button = row?.querySelector<HTMLButtonElement>(
    'button[title="Delete"], button[title*="in use"]'
  );
  if (!button) {
    throw new Error(`delete button not found for ${title}`);
  }
  return button;
}

beforeEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
  mocks.listAllEnvironments.mockResolvedValue(defaultEnvironments());
  mocks.createEnvironment.mockImplementation(
    async (title: string, color = "") =>
      environment("environments/scratch", title, 0, color)
  );
  mocks.updateEnvironment.mockImplementation(
    async (target: Environment) => target
  );
  mocks.deleteEnvironment.mockResolvedValue({});
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("EnvironmentSettingsPage", () => {
  it("renders environments with plural usage and keeps row actions apart", async () => {
    mountPage();
    await flushPromises();

    const table = document.querySelector("tbody");
    expect(table?.textContent).toContain("Test");
    expect(table?.textContent).toContain("2 instances");
    expect(table?.textContent).toContain("1 instance");
    expect(table?.textContent).toContain("0 instances");
    // The id is visible both as its own desktop column and under the name on
    // narrow screens, where the column is hidden.
    expect(table?.textContent).toContain("scratch");

    const actionsHeader = Array.from(
      document.querySelectorAll("thead th")
    ).find((th) => th.textContent?.trim() === "Actions");
    expect(actionsHeader).toBeDefined();
    expect(actionButtons("Edit")).toHaveLength(3);
  });

  it("explains a disabled delete through a hoverable wrapper", async () => {
    mountPage();
    await flushPromises();

    const disabled = deleteButtonFor("Test");
    expect(disabled.disabled).toBe(true);
    expect(disabled.getAttribute("aria-label")).toContain(
      "in use by instances"
    );
    // The Button primitive disables pointer events on a disabled button, so the
    // tooltip has to live on a wrapper the pointer can hit. A disabled button
    // would otherwise make its own title unreachable.
    expect(disabled.parentElement?.getAttribute("title")).toContain(
      "in use by instances"
    );
    expect(disabled.parentElement?.className).toContain("cursor-not-allowed");
    expect(deleteButtonFor("Scratch").disabled).toBe(false);
  });

  it("hides the actions column and names the permission, not a role, when read-only", async () => {
    mountPage(["metaxisdata.environments.list", "metaxisdata.settings.get"]);
    await flushPromises();

    expect(buttonsByText("New environment")).toHaveLength(0);
    expect(actionButtons("Edit")).toHaveLength(0);
    expect(actionButtons("Delete")).toHaveLength(0);
    const headers = Array.from(document.querySelectorAll("thead th")).map(
      (th) => th.textContent?.trim()
    );
    expect(headers).not.toContain("Actions");
    expect(document.body.textContent).toContain(
      "You do not have permission to manage the environment list."
    );
    // A custom role can hold settings.update, so the copy must not claim only
    // workspace admins can manage environments.
    expect(document.body.textContent).not.toContain(
      "Only workspace admins can manage the environment list."
    );
  });

  it("renders a failed read with a retry instead of an empty workspace", async () => {
    mocks.listAllEnvironments.mockRejectedValueOnce(
      new ConnectError("unavailable", Code.Unavailable)
    );
    mountPage();
    await flushPromises();

    expect(document.body.textContent).toContain("Failed to load environments");
    expect(document.body.textContent).toContain(
      "The service is temporarily unavailable, please retry."
    );
    expect(document.body.textContent).not.toContain(
      "No environments configured yet."
    );
    expect(notify.error).not.toHaveBeenCalled();
    expect(buttonsByText("Retry")).toHaveLength(1);

    mocks.listAllEnvironments.mockResolvedValueOnce(defaultEnvironments());
    buttonsByText("Retry")[0]?.click();
    await flushPromises();

    expect(mocks.listAllEnvironments).toHaveBeenCalledTimes(2);
    expect(document.body.textContent).toContain("Test");
    expect(document.body.textContent).not.toContain(
      "Failed to load environments"
    );
  });

  it("keeps the empty state explanatory and offers the header action", async () => {
    mocks.listAllEnvironments.mockResolvedValue([]);
    mountPage();
    await flushPromises();

    expect(document.body.textContent).toContain(
      "No environments configured yet."
    );
    expect(document.body.textContent).toContain(
      "Add an environment to group instances by stage or team."
    );
    expect(buttonsByText("New environment")).toHaveLength(1);
  });

  it("clears the required error as soon as the name is valid and saves on Enter with the chosen colour", async () => {
    mocks.listAllEnvironments.mockResolvedValue(defaultEnvironments());
    mountPage();
    await flushPromises();

    buttonsByText("New environment")[0]?.click();
    await flushPromises();
    const dialog = dialogElement();
    expect(dialog.textContent).toContain(
      "Environments group instances by lifecycle stage."
    );

    dialogButtonsByText("Save")[0]?.click();
    await flushPromises();
    expect(dialog.textContent).toContain("Environment name is required");
    const nameInput = inputByLabel("Environment name");
    expect(nameInput?.getAttribute("aria-invalid")).toBe("true");

    await setInput(nameInput, "Scratch");
    expect(dialog.textContent).not.toContain("Environment name is required");
    expect(nameInput?.getAttribute("aria-invalid")).toBeNull();

    // The palette is a labelled radio group: a swatch has a localised name and
    // exposes which colour is selected.
    const radios = Array.from(
      dialog.querySelectorAll<HTMLButtonElement>('[role="radio"]')
    );
    expect(radios).toHaveLength(8);
    expect(radios.map((radio) => radio.getAttribute("aria-label"))).toContain(
      "Slate"
    );
    expect(
      dialog
        .querySelector('[role="radio"][aria-label="Slate"]')
        ?.getAttribute("aria-checked")
    ).toBe("true");
    dialog
      .querySelector<HTMLButtonElement>('[role="radio"][aria-label="Blue"]')
      ?.click();
    await flushPromises();
    expect(
      dialog
        .querySelector('[role="radio"][aria-label="Blue"]')
        ?.getAttribute("aria-checked")
    ).toBe("true");
    expect(
      dialog
        .querySelector('[role="radio"][aria-label="Slate"]')
        ?.getAttribute("aria-checked")
    ).toBe("false");

    nameInput?.dispatchEvent(
      new KeyboardEvent("keyup", { key: "Enter", bubbles: true })
    );
    await flushPromises();
    await flushPromises();

    expect(mocks.createEnvironment).toHaveBeenCalledTimes(1);
    expect(mocks.createEnvironment).toHaveBeenCalledWith("Scratch", "blue");
    expect(notify.success).toHaveBeenCalledWith("Environment created");
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it("edits the title and colour and explains the immutable id in the dialog description", async () => {
    mountPage();
    await flushPromises();

    actionButtons("Edit")[0]?.click();
    await flushPromises();
    const dialog = dialogElement();
    expect(dialog.textContent).toContain("Edit environment");
    expect(dialog.textContent).toContain(
      "The environment ID is derived from the name and cannot be changed."
    );
    expect(inputByLabel("Environment name")?.value).toBe("Test");

    await setInput(inputByLabel("Environment name"), "Testing");
    dialog
      .querySelector<HTMLButtonElement>('[role="radio"][aria-label="Red"]')
      ?.click();
    await flushPromises();
    dialogButtonsByText("Save")[0]?.click();
    await flushPromises();

    expect(mocks.updateEnvironment).toHaveBeenCalledTimes(1);
    const [updated, mask] = mocks.updateEnvironment.mock.calls[0] as [
      Environment,
      string[],
    ];
    expect(updated.name).toBe("environments/test");
    expect(updated.title).toBe("Testing");
    expect(updated.color).toBe("red");
    expect(mask).toEqual(["title", "color"]);
    expect(notify.success).toHaveBeenCalledWith("Environment updated");
  });

  it("confirms deleting an unused environment and cancels safely", async () => {
    mountPage();
    await flushPromises();

    deleteButtonFor("Scratch").click();
    await flushPromises();
    let dialog = dialogElement();
    expect(dialog.textContent).toContain("Delete environment");
    expect(dialog.textContent).toContain('Delete the environment "Scratch"?');
    dialogButtonsByText("Cancel")[0]?.click();
    await flushPromises();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(mocks.deleteEnvironment).not.toHaveBeenCalled();

    deleteButtonFor("Scratch").click();
    await flushPromises();
    dialog = dialogElement();
    dialogButtonsByText("Delete")[0]?.click();
    await flushPromises();
    expect(mocks.deleteEnvironment).toHaveBeenCalledWith(
      "environments/scratch"
    );
    expect(notify.success).toHaveBeenCalledWith("Environment deleted");
  });
});
