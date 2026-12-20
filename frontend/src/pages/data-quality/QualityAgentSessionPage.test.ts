import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { i18n } from "@/locales";
import {
  QualityAgentMessageOrigin,
  QualityAgentMessageRole,
  QualityAgentSchema,
  type QualityAgentSession,
  type QualityAgentSessionContextUsage,
  QualityAgentSessionContextUsageSchema,
  QualityAgentSessionMessageSchema,
  QualityAgentSessionSchema,
  QualityAgentSessionState,
  QualityTargetPathSchema,
  QualityTargetSchema,
  QualityToolCallSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import QualityAgentSessionPage from "./QualityAgentSessionPage.vue";

const mocks = vi.hoisted(() => ({
  getQualityAgent: vi.fn(),
  getQualityAgentSession: vi.fn(),
  listQualityAgentSessionMessages: vi.fn(),
  resumeQualityAgentSession: vi.fn(),
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  getQualityAgent: mocks.getQualityAgent,
  getQualityAgentSession: mocks.getQualityAgentSession,
  listQualityAgentSessionMessages: mocks.listQualityAgentSessionMessages,
  resumeQualityAgentSession: mocks.resumeQualityAgentSession,
}));

// Keep the lazy Markdown renderer (and its ~1MB chunk) out of the test process.
vi.mock("@/components/common/AsyncMarkdown", () => ({
  AsyncMarkdown: {
    props: ["content"],
    template: '<div class="markdown">{{ content }}</div>',
  },
  preloadMarkdown: () => Promise.resolve(),
}));

interface FakeObserver {
  rootMargin: string;
  callback: IntersectionObserverCallback;
  observed: Element[];
}

let observers: FakeObserver[] = [];

class FakeIntersectionObserver {
  readonly root = null;
  readonly thresholds = [];
  private readonly entry: FakeObserver;
  constructor(
    callback: IntersectionObserverCallback,
    options?: IntersectionObserverInit
  ) {
    this.entry = {
      rootMargin: options?.rootMargin ?? "",
      callback,
      observed: [],
    };
    observers.push(this.entry);
  }
  observe = (element: Element) => {
    this.entry.observed.push(element);
  };
  unobserve = () => undefined;
  disconnect = () => undefined;
  takeRecords = () => [];
}

/** The top-of-pane observer that pages older history; the transcript adds its own. */
function earlierObserver(): FakeObserver | undefined {
  return observers.find((observer) => observer.rootMargin.includes("200px"));
}

const Dummy = { template: "<div />" };
const SESSION = "workspaces/ws/qualityAgentSessions/session-1";
const READ_STORAGE_KEY = `metaxisdata.qualityAgent.readSeq/${SESSION}`;
const START = new Date("2026-11-07T10:00:00Z");

function sessionFixture(
  contextUsage?: QualityAgentSessionContextUsage,
  name = SESSION
): QualityAgentSession {
  return create(QualityAgentSessionSchema, {
    name,
    target: create(QualityTargetSchema, {
      metaGuid: "inst-1;shop;public;orders",
      metaType: MetaType.TABLE,
      path: create(QualityTargetPathSchema, {
        instance: "inst-1",
        database: "shop",
        schema: "public",
        object: "orders",
      }),
    }),
    database: "instances/inst-1/databases/shop",
    state: QualityAgentSessionState.ARCHIVED,
    running: false,
    wakeCount: 4,
    lastActivityTime: timestampFromDate(START),
    contextUsage,
  });
}

function messagesFixture() {
  const call = create(QualityToolCallSchema, {
    id: "call-1",
    name: "get_target_summary",
    arguments: '{"target":"inst-1;shop;public;orders"}',
  });
  return [
    create(QualityAgentSessionMessageSchema, {
      name: `${SESSION}/messages/1`,
      seq: 1n,
      wake: 1,
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.WAKE,
      content: "scheduled wake",
      createTime: timestampFromDate(START),
    }),
    create(QualityAgentSessionMessageSchema, {
      name: `${SESSION}/messages/2`,
      seq: 2n,
      wake: 1,
      role: QualityAgentMessageRole.ASSISTANT,
      origin: QualityAgentMessageOrigin.MODEL,
      content: "The table is healthy.",
      reasoning: "look at the latest execution",
      toolCalls: [call],
      createTime: timestampFromDate(START),
    }),
    create(QualityAgentSessionMessageSchema, {
      name: `${SESSION}/messages/3`,
      seq: 3n,
      wake: 1,
      role: QualityAgentMessageRole.TOOL,
      origin: QualityAgentMessageOrigin.MODEL,
      toolCallId: "call-1",
      toolName: "get_target_summary",
      content: '{"ruleCount":2}',
      createTime: timestampFromDate(START),
    }),
  ];
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/data-quality/agents",
        name: "QualityAgents",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId",
        name: "QualityAgent",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/conversations",
        name: "QualityAgentConversations",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/conversations/:conversationId",
        name: "QualityAgentConversation",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/channels",
        name: "QualityAgentChannels",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/sessions",
        name: "QualityAgentSessions",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/drafts",
        name: "QualityAgentDrafts",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/approvals",
        name: "QualityAgentApprovals",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/usage",
        name: "QualityAgentUsage",
        component: Dummy,
      },
      {
        path: "/data-quality/agents/:workspace/:agentId/sessions/:sessionId",
        name: "QualityAgentSession",
        component: QualityAgentSessionPage,
      },
      {
        path: "/data-quality/targets/:targetGuid+",
        name: "DataQualityTarget",
        component: Dummy,
      },
    ],
  });
  await router.push("/data-quality/agents/ws/agent-1/sessions/session-1");
  await router.isReady();
  const wrapper = mount(QualityAgentSessionPage, {
    // The pane must be in the document: the landing loop only positions an
    // element that is still connected, exactly as the browser's does.
    attachTo: document.body,
    global: {
      plugins: [router, i18n],
    },
  });
  await flushPromises();
  return wrapper;
}

interface Layout {
  scrollTop: number;
  scrollHeight: number;
  clientHeight: number;
}

/**
 * jsdom lays nothing out, so the pane's geometry is supplied here: the anchor
 * row sits 900px down the content and moves with the scroll, which is what the
 * landing loop probes while it settles.
 */
function stubLayout(
  wrapper: Awaited<ReturnType<typeof mountPage>>,
  anchorSeq: bigint
): Layout {
  const layout: Layout = {
    scrollTop: 0,
    scrollHeight: 2000,
    clientHeight: 400,
  };
  const pane = wrapper.get('[role="region"]').element as HTMLElement;
  Object.defineProperty(pane, "scrollHeight", {
    configurable: true,
    get: () => layout.scrollHeight,
  });
  Object.defineProperty(pane, "clientHeight", {
    configurable: true,
    get: () => layout.clientHeight,
  });
  Object.defineProperty(pane, "scrollTop", {
    configurable: true,
    get: () => layout.scrollTop,
    set: (value: number) => {
      layout.scrollTop = value;
    },
  });
  pane.getBoundingClientRect = () => ({ top: 0, bottom: 0 }) as DOMRect;
  const anchor = wrapper.find(`[data-seq="${anchorSeq}"]`)
    .element as HTMLElement;
  anchor.getBoundingClientRect = () =>
    ({ top: 900 - layout.scrollTop, bottom: 0 }) as DOMRect;
  return layout;
}

describe("QualityAgentSessionPage", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  beforeEach(() => {
    setActivePinia(createPinia());
    i18n.global.locale.value = "en-US";
    observers = [];
    localStorage.clear();
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    mocks.getQualityAgent.mockReset();
    mocks.getQualityAgentSession.mockReset();
    mocks.listQualityAgentSessionMessages.mockReset();
    mocks.getQualityAgent.mockResolvedValue(
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/agent-1",
        displayName: "rece",
      })
    );
    mocks.getQualityAgentSession.mockImplementation((name: string) =>
      Promise.resolve(sessionFixture(undefined, name))
    );
    mocks.listQualityAgentSessionMessages.mockResolvedValue({
      messages: messagesFixture(),
      nextPageToken: "",
    });
  });

  it("loads older history by seq anchor rather than a shifting page token", async () => {
    const newer = create(QualityAgentSessionMessageSchema, {
      name: `${SESSION}/messages/100`,
      seq: 100n,
      wake: 1,
      role: QualityAgentMessageRole.ASSISTANT,
      origin: QualityAgentMessageOrigin.MODEL,
      content: "newest message",
      createTime: timestampFromDate(START),
    });
    mocks.listQualityAgentSessionMessages
      .mockResolvedValueOnce({ messages: [newer], nextPageToken: "offset:1" })
      .mockResolvedValueOnce({ messages: [], nextPageToken: "" });
    const wrapper = await mountPage();

    const loadEarlier = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Load earlier"));
    expect(loadEarlier).toBeDefined();
    await loadEarlier?.trigger("click");
    await flushPromises();

    expect(mocks.listQualityAgentSessionMessages).toHaveBeenLastCalledWith(
      SESSION,
      expect.objectContaining({ beforeSeq: 100n })
    );
    wrapper.unmount();
  });

  it("renders the archived session, its transcript and the folded reasoning", async () => {
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("orders");
    expect(wrapper.text()).toContain("Archived; the transcript is read-only.");
    expect(wrapper.text()).toContain("get_target_summary");
    expect(wrapper.text()).toContain("Thinking");
    expect(wrapper.text()).not.toContain("look at the latest execution");
    expect(wrapper.text()).not.toContain("Load earlier");
    expect(wrapper.text()).toContain("Start of the transcript");
    wrapper.unmount();
  });

  it("renders the model context sample in the run state", async () => {
    mocks.getQualityAgent.mockResolvedValue(
      create(QualityAgentSchema, {
        name: "workspaces/ws/qualityAgents/agent-1",
        displayName: "rece",
        providerModel: "new-model",
      })
    );
    mocks.getQualityAgentSession.mockResolvedValue(
      sessionFixture(
        create(QualityAgentSessionContextUsageSchema, {
          usedTokens: 1000,
          contextWindow: 4000,
          maxOutputTokens: 1000,
          compactionTriggerTokens: 3000,
          model: "old-model",
          wake: 2,
          measuredAt: timestampFromDate(START),
          estimated: false,
        })
      )
    );
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("1,000 / 4,000");
    expect(wrapper.text()).toContain("wake 2");
    expect(wrapper.text()).toContain("The agent model changed to new-model");
    expect(wrapper.text()).not.toContain("No model input measured yet.");
    wrapper.unmount();
  });

  it("loads older history when the reader reaches the top of the pane", async () => {
    const older = create(QualityAgentSessionMessageSchema, {
      name: `${SESSION}/messages/0`,
      seq: 0n,
      wake: 0,
      role: QualityAgentMessageRole.ASSISTANT,
      origin: QualityAgentMessageOrigin.MODEL,
      content: "an older answer",
      createTime: timestampFromDate(START),
    });
    mocks.listQualityAgentSessionMessages
      .mockResolvedValueOnce({
        messages: messagesFixture(),
        nextPageToken: "offset:1",
      })
      .mockResolvedValueOnce({ messages: [older], nextPageToken: "" });
    // Drive the initial landing loop to its early stop, then scroll. Timers are
    // fake from mount on, so every step below is ordered, not timed.
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    await vi.advanceTimersByTimeAsync(200);
    const layout = stubLayout(wrapper, 2n);
    layout.scrollHeight = 1000;
    layout.scrollTop = 100;
    await wrapper.get('[role="region"]').trigger("scroll");

    const observer = earlierObserver();
    expect(observer).toBeDefined();
    observer?.callback(
      [{ isIntersecting: true } as IntersectionObserverEntry],
      {} as IntersectionObserver
    );
    await vi.advanceTimersByTimeAsync(0);

    expect(mocks.listQualityAgentSessionMessages).toHaveBeenLastCalledWith(
      SESSION,
      expect.objectContaining({ beforeSeq: 1n })
    );
    expect(wrapper.text()).toContain("an older answer");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("offers a jump back to the newest message after scrolling up", async () => {
    // Drive the initial landing loop to its early stop; it owns the scroll
    // position until then.
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();
    stubLayout(wrapper, 2n);
    const region = wrapper.get('[role="region"]');
    const pane = region.element as HTMLElement;
    pane.scrollTop = 0;

    await region.trigger("scroll");
    expect(wrapper.text()).toContain("Jump to latest");

    const jump = wrapper
      .findAll("button")
      .find((button) => button.text().includes("Jump to latest"));
    await jump?.trigger("click");
    await vi.advanceTimersByTimeAsync(0);

    expect(pane.scrollTop).toBe(2000);
    expect(wrapper.text()).not.toContain("Jump to latest");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("resumes at the first message the reader had not read", async () => {
    localStorage.setItem(READ_STORAGE_KEY, "1");
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    const layout = stubLayout(wrapper, 2n);
    // The loop probes the anchor's position until it stops moving.
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();

    expect(wrapper.text()).toContain("New messages");
    // 900px down the content, with the 16px gap the page keeps above it.
    expect(layout.scrollTop).toBe(884);
    // The reader is inside the unread block, not at the newest message.
    expect(wrapper.text()).toContain("1 new message");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("drops a page read for a session the reader already left", async () => {
    const OTHER = "workspaces/ws/qualityAgentSessions/session-2";
    const otherMessage = create(QualityAgentSessionMessageSchema, {
      name: `${OTHER}/messages/9`,
      seq: 9n,
      wake: 1,
      role: QualityAgentMessageRole.ASSISTANT,
      origin: QualityAgentMessageOrigin.MODEL,
      content: "the other session's answer",
      createTime: timestampFromDate(START),
    });
    let resolveStale: ((page: unknown) => void) | undefined;
    mocks.listQualityAgentSessionMessages
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveStale = resolve;
          })
      )
      .mockResolvedValue({ messages: [otherMessage], nextPageToken: "" });
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;

    // The reader opens another session before the first page arrives.
    const router = (
      wrapper.vm as unknown as {
        $router: { push: (location: unknown) => Promise<unknown> };
      }
    ).$router;
    await router.push({
      name: "QualityAgentSession",
      params: { workspace: "ws", agentId: "agent-1", sessionId: "session-2" },
    });
    await flushPromises();
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();
    expect(wrapper.text()).toContain("the other session's answer");

    // The abandoned session's page arrives late; it must not overwrite the new one.
    resolveStale?.({ messages: messagesFixture(), nextPageToken: "" });
    await flushPromises();
    await vi.advanceTimersByTimeAsync(0);

    expect(wrapper.text()).toContain("the other session's answer");
    expect(wrapper.text()).not.toContain("The table is healthy.");
    vi.useRealTimers();
    wrapper.unmount();
  });

  it("remembers how far the reader got", async () => {
    vi.useFakeTimers();
    const pending = mountPage();
    await vi.advanceTimersByTimeAsync(0);
    const wrapper = await pending;
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();

    // Landing at the newest message is the read gesture, and the cursor is what
    // the next visit resumes from.
    expect(localStorage.getItem(READ_STORAGE_KEY)).toBe("3");
    vi.useRealTimers();
    wrapper.unmount();
  });
});
