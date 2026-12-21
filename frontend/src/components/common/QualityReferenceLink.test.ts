import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, type PropType } from "vue";
import { i18n } from "@/locales";
import QualityReferenceLink from "./QualityReferenceLink.vue";

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  resolve: vi.fn((href: string) => ({
    name: href.startsWith("/v1/") ? "NotFound" : "DataQualityIssueDetail",
  })),
}));

// The component asks the router whether a path is a route the SPA owns, and pushes
// the ones it is; the renderer's own link node is replaced by a stub that renders
// the node the way the real one does (rich inline children, not raw text).
vi.mock("vue-router", () => ({
  useRouter: () => ({ resolve: mocks.resolve, push: mocks.push }),
  RouterLink: {
    props: ["to"],
    template: `<a class="router-link" :href="to"><slot /></a>`,
  },
}));

vi.mock("@/components/ui/hover-card", () => ({
  HoverCard: { template: "<div><slot /></div>" },
  HoverCardTrigger: { template: "<div><slot /></div>" },
  HoverCardContent: { template: "<div class='card'><slot /></div>" },
}));

vi.mock("@/components/data-quality/QualityReferenceCard.vue", () => ({
  default: {
    props: ["number"],
    template: "<div class='preview'>#{{ number }}</div>",
  },
}));

const FallbackLink = defineComponent({
  name: "FallbackLink",
  props: {
    node: {
      type: Object as PropType<{ href: string; text: string }>,
      required: true,
    },
  },
  emits: ["click"],
  setup(props, { emit }) {
    return () =>
      h(
        "a",
        {
          class: "fallback-link",
          href: props.node.href,
          onClick: (event: MouseEvent) => emit("click", event),
        },
        props.node.text
      );
  },
});

async function mountLink(href: string, text: string, fallback = true) {
  return mount(QualityReferenceLink, {
    props: {
      node: { href, text },
      ...(fallback ? { fallback: FallbackLink } : {}),
    },
    global: { plugins: [i18n] },
  });
}

beforeEach(() => {
  mocks.push.mockReset();
  mocks.resolve.mockClear();
});

describe("QualityReferenceLink", () => {
  it("opens a citation through the router and previews it on hover", async () => {
    const wrapper = await mountLink(
      "/data-quality/issues/workspaces/ws/qualityIssues/r125",
      "#125",
      false
    );

    const link = wrapper.find("a.router-link");
    expect(link.exists()).toBe(true);
    expect(link.text()).toBe("#125");
    expect(link.attributes("href")).toBe(
      "/data-quality/issues/workspaces/ws/qualityIssues/r125"
    );
    expect(wrapper.find(".preview").text()).toBe("#125");
  });

  it("previews a citation whose link text carries a short title", async () => {
    const wrapper = await mountLink(
      "/data-quality/issues/workspaces/ws/qualityIssues/r125",
      "#125 · Null rate",
      false
    );

    const link = wrapper.find("a.router-link");
    expect(link.text()).toBe("#125 · Null rate");
    expect(wrapper.find(".preview").text()).toBe("#125");
  });

  it("keeps the renderer's link node for other links and keeps them in the SPA", async () => {
    const wrapper = await mountLink(
      "/data-quality/targets/inst;db;public;orders",
      "orders"
    );

    const link = wrapper.find("a.fallback-link");
    expect(link.text()).toBe("orders");
    expect(wrapper.find(".card").exists()).toBe(false);

    await link.trigger("click");
    expect(mocks.push).toHaveBeenCalledWith(
      "/data-quality/targets/inst;db;public;orders"
    );
  });

  it("leaves an external link to the browser", async () => {
    const wrapper = await mountLink("https://example.com/docs", "docs");

    await wrapper.find("a.fallback-link").trigger("click");
    expect(mocks.push).not.toHaveBeenCalled();
  });

  it("does not route a server-owned absolute path through the SPA", async () => {
    const wrapper = await mountLink("/v1/workspaces/-/qualityIssues", "api");

    await wrapper.find("a.fallback-link").trigger("click");
    expect(mocks.push).not.toHaveBeenCalled();
  });

  it("does not preview a citation marker that points at a non-entity route", async () => {
    const wrapper = await mountLink("/explain-sql", "#125");

    expect(wrapper.find(".preview").exists()).toBe(false);
    expect(wrapper.find("a.fallback-link").text()).toBe("#125");
  });
});
