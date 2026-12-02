import { create } from "@bufbuild/protobuf";
import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it } from "vitest";
import { i18n } from "@/locales";
import {
  type ReportAnchor,
  ReportAnchorSchema,
  type ReportComment,
  ReportCommentSchema,
} from "@/types/proto-es/v1/report_service_pb";
import ReportCommentsAside from "./ReportCommentsAside.vue";

const ROOT = "workspaces/ws/reports/r1/comments/c1";
const REPLY = "workspaces/ws/reports/r1/comments/c2";

interface CommentInit {
  name: string;
  parent?: string;
  author?: string;
  authorDisplayName?: string;
  messageBody?: string;
  quotedText?: string;
  anchor?: ReportAnchor;
  viewerPermissions?: string[];
  resolved?: boolean;
}

function comment(fields: CommentInit): ReportComment {
  return create(ReportCommentSchema, {
    report: "workspaces/ws/reports/r1",
    author: "users/1",
    authorDisplayName: "Ada",
    messageBody: "A note",
    viewerPermissions: ["comment", "edit", "delete", "resolve"],
    ...fields,
  });
}

const rootComment = comment({
  name: ROOT,
  quotedText: "ten percent",
  anchor: create(ReportAnchorSchema, {
    kind: "markdown",
    quote: "ten percent",
    sectionId: "md-2-details",
    sectionLabel: "§ 2 Details",
  }),
});

const replyComment = comment({
  name: REPLY,
  parent: ROOT,
  author: "users/2",
  authorDisplayName: "Grace",
  messageBody: "Agreed",
  viewerPermissions: ["comment", "edit", "delete"],
});

function mountAside(overrides: Record<string, unknown> = {}) {
  return mount(ReportCommentsAside, {
    props: {
      comments: [rootComment, replyComment],
      canComment: true,
      ...overrides,
    },
    global: { plugins: [i18n] },
  });
}

function button(wrapper: ReturnType<typeof mountAside>, text: string) {
  return wrapper.findAll("button").find((item) => item.text().trim() === text);
}

beforeEach(() => {
  i18n.global.locale.value = "en-US";
});

describe("ReportCommentsAside", () => {
  it("renders threads with their replies and quotes", () => {
    const wrapper = mountAside();
    expect(wrapper.text()).toContain("A note");
    expect(wrapper.text()).toContain("Agreed");
    expect(wrapper.text()).toContain("ten percent");
    expect(wrapper.text()).toContain("Ada");
    expect(wrapper.text()).toContain("Grace");
  });

  it("shows the filter the host owns and reports a change", async () => {
    const wrapper = mountAside({ showResolved: false });
    expect(button(wrapper, "Open")?.attributes("aria-pressed")).toBe("true");
    await button(wrapper, "All")?.trigger("click");
    expect(wrapper.emitted("filterChange")).toEqual([[true]]);
    // The pill is controlled: it cannot claim a filter the host did not query.
    expect(button(wrapper, "Open")?.attributes("aria-pressed")).toBe("true");
    await wrapper.setProps({ showResolved: true });
    expect(button(wrapper, "All")?.attributes("aria-pressed")).toBe("true");
  });

  it("counts a single thread in the singular", () => {
    const wrapper = mountAside({ comments: [rootComment] });
    expect(wrapper.text()).toContain("1 comment");
    expect(wrapper.text()).not.toContain("1 comments");
  });

  it("shows the composer for a pending selection and sends the body", async () => {
    const wrapper = mountAside({ pendingQuote: "ten percent" });
    const textarea = wrapper.get("textarea");
    await textarea.setValue("Please explain this.");
    await button(wrapper, "Send")?.trigger("click");
    expect(wrapper.emitted("create")).toEqual([["Please explain this."]]);
  });

  it("replies to the thread that was chosen", async () => {
    const wrapper = mountAside();
    await button(wrapper, "Reply")?.trigger("click");
    expect(wrapper.text()).toContain("Replying to Ada");
    await wrapper.get("textarea").setValue("Following up.");
    await button(wrapper, "Send")?.trigger("click");
    expect(wrapper.emitted("reply")).toEqual([["Following up.", ROOT]]);
  });

  it("shows only the actions the server allowed", () => {
    const wrapper = mountAside({
      comments: [
        comment({
          name: ROOT,
          quotedText: "ten percent",
          viewerPermissions: ["comment"],
        }),
      ],
    });
    expect(button(wrapper, "Reply")).toBeDefined();
    expect(button(wrapper, "Edit")).toBeUndefined();
    expect(button(wrapper, "Delete")).toBeUndefined();
    expect(button(wrapper, "Resolve")).toBeUndefined();
  });

  it("explains that commenting is off instead of offering a composer", () => {
    const wrapper = mountAside({ canComment: false });
    expect(wrapper.text()).toContain("Commenting is turned off");
  });
});
