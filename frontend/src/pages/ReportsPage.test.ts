import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { CalendarDate } from "@internationalized/date";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import DateRangePicker from "@/components/common/DateRangePicker.vue";
import { Badge } from "@/components/ui/badge";
import { i18n } from "@/locales";
import { QualityAgentSchema } from "@/types/proto-es/v1/data_quality_service_pb";
import {
  ReportFormatSchema,
  ReportListView,
  ReportSchema,
  ReportSource,
  ReportViewer,
} from "@/types/proto-es/v1/report_service_pb";
import { dateRangeBound, dateRangeEndExclusive } from "@/utils/dateRange";
import ReportsPage from "./ReportsPage.vue";

const mocks = vi.hoisted(() => ({
  listReports: vi.fn(),
  listQualityAgents: vi.fn(),
}));

vi.mock("@/api/report", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/report")>()),
  listReports: mocks.listReports,
}));

vi.mock("@/api/data-quality", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/data-quality")>()),
  listQualityAgents: mocks.listQualityAgents,
}));

const Dummy = { template: "<div />" };
const AGENT = "workspaces/ws/qualityAgents/a1";
const START = new Date("2026-11-07T10:00:00Z");

let activeRouter: ReturnType<typeof createRouter> | undefined;

function report(title: string, id = "r1", sharedWithYou = false) {
  return create(ReportSchema, {
    name: `workspaces/ws/reports/${id}`,
    title,
    format: create(ReportFormatSchema, {
      contentType: "text/markdown",
      viewer: ReportViewer.MARKDOWN,
    }),
    sizeBytes: 2048n,
    source: ReportSource.AGENT,
    ownerDisplayName: "Ada",
    sharedWithYou,
    createTime: timestampFromDate(START),
  });
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "Home", component: Dummy },
      { path: "/reports", name: "Reports", component: Dummy },
      {
        path: "/reports/:workspace/:reportId",
        name: "Report",
        component: Dummy,
      },
    ],
  });
  await router.push("/reports");
  await router.isReady();
  activeRouter = router;
  const wrapper = mount(ReportsPage, {
    global: { plugins: [router, i18n] },
  });
  await flushPromises();
  return wrapper;
}

function tabButton(wrapper: ReturnType<typeof mount>, label: string) {
  return wrapper
    .findAll("button")
    .find((button) => button.text().trim() === label);
}

beforeEach(() => {
  vi.clearAllMocks();
  i18n.global.locale.value = "en-US";
  mocks.listQualityAgents.mockResolvedValue([
    create(QualityAgentSchema, { name: AGENT, displayName: "Ada's agent" }),
  ]);
  mocks.listReports.mockResolvedValue({
    items: [report("Weekly quality")],
    nextPageToken: "",
  });
});

describe("ReportsPage", () => {
  it("lists the reports the caller owns and opens one", async () => {
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("Weekly quality");
    expect(wrapper.text()).toContain("Markdown");
    expect(wrapper.text()).toContain("Ada");
    expect(mocks.listReports).toHaveBeenCalledWith(
      expect.objectContaining({ view: ReportListView.OWNED, agent: "" })
    );

    const card = wrapper.find(
      "button[aria-label='Open report Weekly quality']"
    );
    await card.trigger("click");
    await flushPromises();

    const route = activeRouter?.currentRoute.value;
    expect(route?.name).toBe("Report");
    expect(route?.params).toMatchObject({ workspace: "ws", reportId: "r1" });
    wrapper.unmount();
  });

  it("switches to the agent filter and queries that agent's reports", async () => {
    const wrapper = await mountPage();
    mocks.listReports.mockClear();

    await tabButton(wrapper, "By agent")?.trigger("click");
    await flushPromises();

    expect(mocks.listReports).toHaveBeenCalledWith(
      expect.objectContaining({
        view: ReportListView.AGENT,
        agent: AGENT,
      })
    );
    wrapper.unmount();
  });

  it("lists the reports shared with the caller", async () => {
    const wrapper = await mountPage();
    mocks.listReports.mockClear();

    await tabButton(wrapper, "Shared with me")?.trigger("click");
    await flushPromises();

    expect(mocks.listReports).toHaveBeenCalledWith(
      expect.objectContaining({ view: ReportListView.SHARED, agent: "" })
    );
    wrapper.unmount();
  });

  it("marks a row that reached the caller through a share", async () => {
    mocks.listReports.mockResolvedValue({
      items: [report("Weekly quality", "r1", true)],
      nextPageToken: "",
    });
    const wrapper = await mountPage();

    const shared = wrapper
      .findAllComponents(Badge)
      .filter((badge) => badge.text() === "Shared with you");
    expect(shared).toHaveLength(1);
    wrapper.unmount();
  });

  it("names the next step when the caller has published nothing", async () => {
    mocks.listReports.mockResolvedValue({ items: [], nextPageToken: "" });
    const wrapper = await mountPage();

    expect(wrapper.text()).toContain("No reports yet");
    expect(wrapper.text()).toContain(
      "Reports an agent publishes for you appear here."
    );
    wrapper.unmount();
  });
  it("queries the create time window the reader applies, and says the window is why it is empty", async () => {
    const wrapper = await mountPage();
    mocks.listReports.mockClear();
    mocks.listReports.mockResolvedValue({ items: [], nextPageToken: "" });

    const range = {
      start: new CalendarDate(2026, 11, 1),
      end: new CalendarDate(2026, 11, 7),
    };
    wrapper.findComponent(DateRangePicker).vm.$emit("update:modelValue", range);
    await flushPromises();

    const options = mocks.listReports.mock.lastCall?.[0];
    expect(options?.startTime).toEqual(
      timestampFromDate(new Date(dateRangeBound(range.start, "start")))
    );
    // The server compares `created_at < end`, so the end is the next day's
    // midnight rather than the selected day's last millisecond.
    expect(options?.endTime).toEqual(
      timestampFromDate(new Date(dateRangeEndExclusive(range.end)))
    );
    expect(wrapper.findComponent(DateRangePicker).props("label")).toBe(
      "Created"
    );
    expect(wrapper.text()).toContain("No reports in this range");
    wrapper.unmount();
  });

  it("drops the window when the reader clears the range", async () => {
    const wrapper = await mountPage();
    const picker = wrapper.findComponent(DateRangePicker);
    picker.vm.$emit("update:modelValue", {
      start: new CalendarDate(2026, 11, 1),
      end: new CalendarDate(2026, 11, 7),
    });
    await flushPromises();
    mocks.listReports.mockClear();

    picker.vm.$emit("update:modelValue", {
      start: undefined,
      end: undefined,
    });
    await flushPromises();

    const options = mocks.listReports.mock.lastCall?.[0];
    expect(options?.startTime).toBeUndefined();
    expect(options?.endTime).toBeUndefined();
    wrapper.unmount();
  });
});
