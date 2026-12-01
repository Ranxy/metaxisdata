import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import type { WindowedRows } from "@/composables/useWindowedRows";
import { i18n } from "@/locales";
import {
  QualityAgentFileSchema,
  QualityAgentMessageOrigin,
  QualityAgentMessageRole,
  QualityAgentSessionMessageSchema,
  QualityToolCallSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  ReportFormatSchema,
  ReportSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import { buildAgentTranscriptRows } from "@/utils/qualityAgentTranscript";
import QualityAgentTranscript from "./QualityAgentTranscript.vue";

// Keep the lazy Markdown renderer (and its chunk) out of the test process: the
// async component would render a comment placeholder until it resolves.
vi.mock("@/components/common/AsyncMarkdown", () => ({
  AsyncMarkdown: {
    props: ["content"],
    template: '<div class="markdown">{{ content }}</div>',
  },
  preloadMarkdown: () => Promise.resolve(),
}));

const START = new Date("2026-11-07T10:00:00Z");
const SESSION = "workspaces/ws/qualityAgentSessions/1";
let seq = 0;

interface ObserverEntry {
  callback: IntersectionObserverCallback;
  observed: Element[];
}

let observerEntries: ObserverEntry[] = [];

class FakeIntersectionObserver {
  readonly root = null;
  readonly rootMargin = "";
  readonly thresholds = [];
  private readonly entry: ObserverEntry;
  constructor(callback: IntersectionObserverCallback) {
    this.entry = { callback, observed: [] };
    observerEntries.push(this.entry);
  }
  observe = (element: Element) => {
    this.entry.observed.push(element);
  };
  unobserve = () => undefined;
  disconnect = () => undefined;
  takeRecords = () => [];
}

function message(
  overrides: Parameters<
    typeof create<typeof QualityAgentSessionMessageSchema>
  >[1]
) {
  seq += 1;
  return create(QualityAgentSessionMessageSchema, {
    name: `${SESSION}/messages/${seq}`,
    seq: BigInt(seq),
    wake: 1,
    role: QualityAgentMessageRole.ASSISTANT,
    origin: QualityAgentMessageOrigin.MODEL,
    createTime: timestampFromDate(START),
    ...overrides,
  });
}

function fullWindow(): WindowedRows {
  return {
    range: ref({ start: 0, end: Number.MAX_SAFE_INTEGER }),
    engaged: ref(false),
    rowRef: () => () => undefined,
    heightOf: () => 96,
    measure: () => undefined,
  };
}

const Dummy = { template: "<div />" };
let activeRouter: ReturnType<typeof createRouter> | undefined;

function mountTranscript(
  messages: ReturnType<typeof message>[],
  options: {
    windowed?: WindowedRows;
    openedAtSeq?: bigint;
    tracking?: boolean;
  } = {}
) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "Home", component: Dummy },
      {
        path: "/reports/:workspace/:reportId",
        name: "Report",
        component: Dummy,
      },
      { path: "/data-quality/agents", name: "Reports", component: Dummy },
    ],
  });
  activeRouter = router;
  const wrapper = mount(QualityAgentTranscript, {
    props: {
      rows: buildAgentTranscriptRows(messages),
      windowed: options.windowed ?? fullWindow(),
      root: null,
      openedAtSeq: options.openedAtSeq ?? 0n,
      tracking: options.tracking ?? false,
      sessionName: SESSION,
    },
    global: {
      plugins: [router, i18n],
      stubs: {
        RouterLink: { template: "<a><slot /></a>" },
      },
    },
  });
  return wrapper;
}

describe("QualityAgentTranscript", () => {
  beforeEach(() => {
    i18n.global.locale.value = "en-US";
    seq = 0;
    observerEntries = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
  });

  it("renders the answer, the tool call with its arguments and the paired result", async () => {
    const call = create(QualityToolCallSchema, {
      id: "call-1",
      name: "get_target_summary",
      arguments: '{"target":"inst1;db1;public;orders"}',
    });
    const assistant = message({
      content: "Checking the target.",
      toolCalls: [call],
    });
    const result = message({
      role: QualityAgentMessageRole.TOOL,
      origin: QualityAgentMessageOrigin.MODEL,
      toolCallId: "call-1",
      toolName: "get_target_summary",
      content: '{"ruleCount":2}',
    });
    const wrapper = mountTranscript([assistant, result]);

    expect(wrapper.text()).toContain("get_target_summary");
    expect(wrapper.text()).toContain("target: inst1;db1;public;orders");

    const trigger = wrapper
      .findAll("button")
      .find((button) => button.text().includes("get_target_summary"));
    expect(trigger).toBeDefined();
    await trigger?.trigger("click");
    expect(wrapper.text()).toContain('{"ruleCount":2}');
    wrapper.unmount();
  });

  it("folds the model reasoning behind a Thinking trigger", async () => {
    const assistant = message({
      content: "The table is healthy.",
      reasoning: "check the row count before answering",
    });
    const wrapper = mountTranscript([assistant]);

    expect(wrapper.text()).toContain("Thinking");
    expect(wrapper.text()).not.toContain("check the row count");

    const trigger = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Thinking"));
    await trigger?.trigger("click");
    expect(wrapper.text()).toContain("check the row count before answering");
    wrapper.unmount();
  });

  it("hides the Thinking block when the provider returned no reasoning", () => {
    const wrapper = mountTranscript([
      message({ content: "No reasoning here." }),
    ]);
    expect(wrapper.text()).not.toContain("Thinking");
    wrapper.unmount();
  });

  it("folds a wake's runner notes into one disclosure with its last note as preview", async () => {
    const detail = "wake finished: " + "detail ".repeat(40);
    const turn = message({
      role: QualityAgentMessageRole.ENGINE,
      origin: QualityAgentMessageOrigin.RUNNER,
      content: "model turn 1 started",
    });
    const finished = message({
      role: QualityAgentMessageRole.ENGINE,
      origin: QualityAgentMessageOrigin.RUNNER,
      content: detail,
    });
    const wrapper = mountTranscript([turn, finished]);
    expect(wrapper.text()).toContain("2 runner notes");
    expect(wrapper.text()).toContain("detail detail");
    expect(wrapper.text()).not.toContain(detail.trim());

    const trigger = wrapper
      .findAll("button")
      .find((button) => button.text().includes("runner notes"));
    await trigger?.trigger("click");
    expect(wrapper.text()).toContain("model turn 1 started");
    expect(wrapper.text()).toContain(detail.trim());
    wrapper.unmount();
  });

  it("shows a tool result whose call row is missing", () => {
    const orphan = message({
      role: QualityAgentMessageRole.TOOL,
      origin: QualityAgentMessageOrigin.RUNNER,
      toolCallId: "lost-call",
      toolName: "get_memory",
      content: "no fact",
    });
    const wrapper = mountTranscript([orphan]);
    expect(wrapper.text()).toContain("get_memory");
    wrapper.unmount();
  });

  it("renders the files an assistant row delivered", () => {
    const assistant = message({
      content: "",
      attachments: [
        create(QualityAgentFileSchema, {
          name: "workspaces/ws/qualityAgentFiles/f1",
          displayName: "appendix.md",
          contentType: "text/markdown",
          sizeBytes: 2048n,
        }),
      ],
    });
    const wrapper = mountTranscript([assistant]);

    expect(wrapper.text()).toContain("appendix.md");
    expect(wrapper.text()).toContain("2.0 KB · text/markdown");
    expect(
      wrapper.find("button[aria-label='Download appendix.md']").exists()
    ).toBe(true);
    wrapper.unmount();
  });

  it("renders the reports an assistant row delivered and opens the report page", async () => {
    const report = create(ReportSchema, {
      name: "workspaces/ws/reports/r1",
      title: "Quarterly quality report",
      format: create(ReportFormatSchema, {
        contentType: "text/markdown",
        viewer: ReportViewer.MARKDOWN,
      }),
      sizeBytes: 4096n,
      source: ReportSource.SYSTEM,
      createTime: timestampFromDate(START),
    });
    const assistant = message({ content: "Published.", reports: [report] });
    const wrapper = mountTranscript([assistant]);

    expect(wrapper.text()).toContain("Quarterly quality report");
    expect(wrapper.text()).toContain("4.0 KB");
    expect(wrapper.text()).toContain("System");

    const card = wrapper.find(
      "button[aria-label='Open report Quarterly quality report']"
    );
    expect(card.exists()).toBe(true);
    await card.trigger("click");
    await flushPromises();

    const route = activeRouter?.currentRoute.value;
    expect(route?.name).toBe("Report");
    expect(route?.params).toMatchObject({ workspace: "ws", reportId: "r1" });
    wrapper.unmount();
  });

  it("marks the block that arrived since the previous visit", () => {
    const read = message({ content: "read last time" });
    const arrived = message({ content: "arrived since" });
    const wrapper = mountTranscript([read, arrived], {
      openedAtSeq: read.seq,
    });

    expect(wrapper.text()).toContain("New messages");
    const arrivedRow = wrapper.find(`[data-seq="${arrived.seq}"]`);
    expect(arrivedRow.classes()).toContain("border-l-2");
    const readRow = wrapper.find(`[data-seq="${read.seq}"]`);
    expect(readRow.classes()).not.toContain("border-l-2");
    wrapper.unmount();
  });

  it("draws no line and tints nothing when the reader had read everything", () => {
    const first = message({ content: "one" });
    const second = message({ content: "two" });
    const wrapper = mountTranscript([first, second], {
      openedAtSeq: second.seq,
    });

    expect(wrapper.text()).not.toContain("New messages");
    expect(wrapper.find(`[data-seq="${second.seq}"]`).classes()).not.toContain(
      "border-l-2"
    );
    wrapper.unmount();
  });

  it("renders a row outside the window as a height placeholder", () => {
    const wake = message({
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.WAKE,
      content: "wake one",
    });
    const answer = message({ content: "kept in the window" });
    const windowed: WindowedRows = {
      ...fullWindow(),
      range: ref({ start: 2, end: 3 }),
      heightOf: () => 200,
    };
    const wrapper = mountTranscript([wake, answer], { windowed });

    expect(wrapper.text()).not.toContain("Wake 1");
    expect(wrapper.text()).not.toContain("wake one");
    expect(wrapper.text()).toContain("kept in the window");
    const placeholder = wrapper.find('div[aria-hidden="true"]');
    expect(placeholder.attributes("style")).toContain("height: 200px");
    wrapper.unmount();
  });

  it("reports each message as visible once", () => {
    const first = message({ content: "one" });
    const second = message({ content: "two" });
    const wrapper = mountTranscript([first, second], { tracking: true });

    const observer = observerEntries[0];
    expect(observer).toBeDefined();
    const element = wrapper.find(`[data-seq="${second.seq}"]`).element;
    observer?.callback(
      [
        { isIntersecting: true, target: element },
        { isIntersecting: true, target: element },
      ] as unknown as IntersectionObserverEntry[],
      {} as IntersectionObserver
    );
    expect(wrapper.emitted("visible")).toEqual([[[second.seq]]]);

    // A smaller seq never moves the reader's watermark backwards.
    const firstElement = wrapper.find(`[data-seq="${first.seq}"]`).element;
    observer?.callback(
      [
        { isIntersecting: true, target: firstElement },
      ] as unknown as IntersectionObserverEntry[],
      {} as IntersectionObserver
    );
    expect(wrapper.emitted("visible")).toHaveLength(1);
    wrapper.unmount();
  });
});
