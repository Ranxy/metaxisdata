import { mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, nextTick, type PropType } from "vue";
import { i18n } from "@/locales";
import StickySaveBar from "./StickySaveBar.vue";

interface FakeObserverInstance {
  callback: IntersectionObserverCallback;
  observed: Element[];
  disconnected: number;
}

let instances: FakeObserverInstance[] = [];

class FakeIntersectionObserver {
  private readonly instance: FakeObserverInstance;

  constructor(callback: IntersectionObserverCallback) {
    this.instance = { callback, observed: [], disconnected: 0 };
    instances.push(this.instance);
  }

  observe = (element: Element) => {
    this.instance.observed.push(element);
  };

  unobserve = () => undefined;

  disconnect = () => {
    this.instance.disconnected += 1;
  };

  takeRecords = () => [];
}

function mountBar(
  props: {
    disabled?: boolean;
    saving?: boolean;
    anchor?: "page" | "parent";
  } = {}
) {
  const save = vi.fn();
  const wrapper = mount(
    defineComponent({
      components: { StickySaveBar },
      props: {
        disabled: { type: Boolean, default: false },
        saving: { type: Boolean, default: false },
        anchor: {
          type: String as PropType<"page" | "parent">,
          default: "parent",
        },
      },
      setup: () => ({ save }),
      template: `
        <div>
          <div data-save-anchor>Header</div>
          <StickySaveBar
            hint="Unsaved changes"
            :disabled="disabled"
            :saving="saving"
            :anchor="anchor"
            @save="save"
          />
        </div>
      `,
    }),
    { props, global: { plugins: [i18n] } }
  );
  return { wrapper, save };
}

function report(instance: FakeObserverInstance, intersecting: boolean) {
  instance.callback(
    [
      {
        isIntersecting: intersecting,
        target: instance.observed[0],
      } as IntersectionObserverEntry,
    ],
    {} as IntersectionObserver
  );
}

describe("StickySaveBar", () => {
  beforeEach(() => {
    instances = [];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("appears only after its anchor scrolls out of view", async () => {
    const { wrapper } = mountBar();
    await nextTick();

    const bar = wrapper.find("[data-sticky-save-bar]");
    const instance = instances[0];
    expect(bar.exists()).toBe(true);
    expect(instance.observed[0]).toBe(
      wrapper.find("[data-save-anchor]").element
    );
    expect((bar.element as HTMLElement).style.display).toBe("none");

    report(instance, false);
    await nextTick();
    expect((bar.element as HTMLElement).style.display).not.toBe("none");

    report(instance, true);
    await nextTick();
    expect((bar.element as HTMLElement).style.display).toBe("none");

    wrapper.unmount();
    expect(instance.disconnected).toBe(1);
  });

  it("emits save and honors the disabled and saving states", async () => {
    const { wrapper, save } = mountBar();
    await nextTick();
    report(instances[0], false);
    await nextTick();

    await wrapper.find("button").trigger("click");
    expect(save).toHaveBeenCalledTimes(1);

    await wrapper.setProps({ disabled: true });
    expect(wrapper.find("button").attributes("disabled")).toBeDefined();
    await wrapper.setProps({ disabled: false, saving: true });
    expect(wrapper.find("button").attributes("disabled")).toBeDefined();
  });

  it("stays available when IntersectionObserver is unavailable", async () => {
    vi.stubGlobal("IntersectionObserver", undefined);
    const { wrapper } = mountBar();
    await nextTick();

    expect(
      (wrapper.find("[data-sticky-save-bar]").element as HTMLElement).style
        .display
    ).not.toBe("none");
  });
});
