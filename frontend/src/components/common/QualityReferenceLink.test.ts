import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { i18n } from "@/locales";
import QualityReferenceLink from "./QualityReferenceLink.vue";

// The hover card and the preview are Radix-driven; this test pins the link
// selection the panel actually makes, with the primitives flattened.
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

async function mountLink(href: string, text: string) {
  return mount(QualityReferenceLink, {
    props: { node: { href, text } },
    global: {
      plugins: [i18n],
      stubs: {
        RouterLink: {
          props: ["to"],
          template: `<a class="router-link" :href="to"><slot /></a>`,
        },
      },
    },
  });
}

describe("QualityReferenceLink", () => {
  it("opens a citation through the router and previews it on hover", async () => {
    const wrapper = await mountLink(
      "/data-quality/issues/workspaces/ws/qualityIssues/r125",
      "#125"
    );

    const link = wrapper.find("a.router-link");
    expect(link.exists()).toBe(true);
    expect(link.text()).toBe("#125");
    expect(link.attributes("href")).toBe(
      "/data-quality/issues/workspaces/ws/qualityIssues/r125"
    );
    expect(wrapper.find(".preview").text()).toBe("#125");
  });

  it("opens every internal route through the router", async () => {
    const wrapper = await mountLink(
      "/data-quality/targets/inst;db;public;orders",
      "orders"
    );

    expect(wrapper.find("a.router-link").text()).toBe("orders");
    expect(wrapper.find(".card").exists()).toBe(false);
  });

  it("leaves an external link as a new-tab anchor", async () => {
    const wrapper = await mountLink("https://example.com/docs", "docs");

    const link = wrapper.find("a");
    expect(link.attributes("href")).toBe("https://example.com/docs");
    expect(link.attributes("target")).toBe("_blank");
    expect(link.attributes("rel")).toBe("noopener noreferrer");
  });

  it("does not preview a citation marker that points at a non-entity route", async () => {
    const wrapper = await mountLink("/explain-sql", "#125");

    expect(wrapper.find(".preview").exists()).toBe(false);
    expect(wrapper.find("a.router-link").text()).toBe("#125");
  });
});
