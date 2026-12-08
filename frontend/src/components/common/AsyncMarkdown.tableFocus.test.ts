import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick } from "vue";

// The renderer is replaced by a component that emits the part of its DOM this
// test is about: a table plus the column drag handle it draws into every table.
// `markstream-vue` itself needs a real browser to lay the table out, and the
// defect under test is which elements end up in the tab order.
const state = vi.hoisted(() => ({ handles: 1 }));

vi.mock("markstream-vue", () => ({
  LinkNode: defineComponent({ setup: () => () => h("span") }),
  setCustomComponents: vi.fn(),
  default: defineComponent({
    setup: () => () =>
      h("div", { class: "markstream-vue" }, [
        h("h1", "Quality report"),
        h("h2", "Findings"),
        h("h6", "Appendix"),
        h("table", [
          h("thead", [h("tr", [h("th", "target"), h("th", "rules")])]),
          h("tbody", [h("tr", [h("td", "orders"), h("td", "4")])]),
        ]),
        ...Array.from({ length: state.handles }, (_, index) =>
          h("button", {
            type: "button",
            class: "table-node__resize-handle",
            "aria-label": `Resize columns ${index + 1} and ${index + 2}`,
          })
        ),
      ]),
  }),
}));
vi.mock("markstream-vue/index.css", () => ({}));

const { AsyncMarkdown } = await import("./AsyncMarkdown");

function mountMarkdown(
  props: { mode?: string; demoteHeadings?: boolean } = {}
) {
  const Host = defineComponent({
    setup: () => () =>
      h(AsyncMarkdown, {
        content: "| target | rules |\n| --- | --- |\n| orders | 4 |",
        mode: "chat",
        ...props,
        final: true,
      }),
  });
  return mount(Host, { attachTo: document.body });
}

beforeEach(() => {
  state.handles = 1;
  // Each case mounts into the document, so start from an empty one.
  document.body.innerHTML = "";
});

const handles = () =>
  Array.from(
    document.querySelectorAll<HTMLButtonElement>(
      "button.table-node__resize-handle"
    )
  );

describe("AsyncMarkdown table handles", () => {
  it("takes the renderer's column drag handles out of the tab order", async () => {
    const wrapper = mountMarkdown();
    await expect.poll(() => handles().length, { timeout: 5_000 }).toBe(1);

    const [handle] = handles();
    expect(handle?.tabIndex).toBe(-1);
    expect(handle?.getAttribute("aria-hidden")).toBe("true");

    wrapper.unmount();
  });

  it("applies the rule to tables that arrive later in a streamed reply", async () => {
    state.handles = 1;
    const wrapper = mountMarkdown();
    await expect.poll(() => handles().length, { timeout: 5_000 }).toBe(1);

    // A second table streams in after the pane has already been cleaned once.
    state.handles = 3;
    const pane = document.querySelector(".markstream-vue");
    pane?.appendChild(
      Object.assign(document.createElement("button"), {
        className: "table-node__resize-handle",
        type: "button",
      })
    );
    await nextTick();
    await expect.poll(() => handles().length, { timeout: 5_000 }).toBe(2);
    const late = handles()[1];
    await expect
      .poll(() => late?.getAttribute("tabindex"), { timeout: 5_000 })
      .toBe("-1");

    wrapper.unmount();
  });
});

describe("AsyncMarkdown headings in a chat bubble", () => {
  it("moves reply headings one level down when the surface asks for it", async () => {
    const wrapper = mountMarkdown({ demoteHeadings: true });
    const heading = await vi.waitFor(
      () => {
        const found = document.querySelector<HTMLElement>(".markstream-vue h1");
        expect(found?.getAttribute("aria-level")).toBe("2");
        return found as HTMLElement;
      },
      { timeout: 3_000 }
    );

    // The tag keeps its size and its heading role; only the level moves.
    expect(heading.tagName).toBe("H1");
    expect(heading.getAttribute("role")).toBe("heading");
    expect(
      document.querySelector(".markstream-vue h2")?.getAttribute("aria-level")
    ).toBe("3");
    // The deepest heading cannot go past level 6.
    expect(
      document.querySelector(".markstream-vue h6")?.getAttribute("aria-level")
    ).toBe("6");
    wrapper.unmount();
  }, 20_000);

  it("leaves a document surface at the levels it prepared itself", async () => {
    // A report body is demoted by `prepareReportMarkdown` before it reaches the
    // renderer, so the renderer must not shift it again.
    const wrapper = mountMarkdown();
    await expect
      .poll(
        () =>
          document
            .querySelector(".markstream-vue h1")
            ?.getAttribute("aria-level") ?? null,
        { timeout: 3_000 }
      )
      .toBe(null);
    wrapper.unmount();
  }, 20_000);
});
