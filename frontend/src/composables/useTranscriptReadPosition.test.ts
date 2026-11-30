import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type EffectScope, effectScope, type Ref, ref } from "vue";
import {
  type TranscriptReadPosition,
  useTranscriptReadPosition,
} from "./useTranscriptReadPosition";

const storageKey = (sessionName: string) =>
  `metaxisdata.qualityAgent.readSeq/${sessionName}`;

const SESSION = "sessions/one";

let hidden = false;
let scopes: EffectScope[] = [];

interface Harness {
  scope: EffectScope;
  position: TranscriptReadPosition;
  sessionName: Ref<string>;
  lastSeq: Ref<bigint>;
}

function setup(
  options: { sessionName?: string; lastSeq?: bigint } = {}
): Harness {
  const sessionName = ref(options.sessionName ?? SESSION);
  const lastSeq = ref(options.lastSeq ?? 0n);
  const scope = effectScope();
  scopes.push(scope);
  const position = scope.run(() =>
    useTranscriptReadPosition({
      sessionName: () => sessionName.value,
      lastSeq: () => lastSeq.value,
    })
  );
  if (!position) {
    throw new Error("effect scope did not run");
  }
  return { scope, position, sessionName, lastSeq };
}

function setVisibility(state: "hidden" | "visible") {
  hidden = state === "hidden";
  document.dispatchEvent(new Event("visibilitychange"));
}

function storedSeq(sessionName = SESSION): string | null {
  return localStorage.getItem(storageKey(sessionName));
}

beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  hidden = false;
  Object.defineProperty(document, "visibilityState", {
    configurable: true,
    get: () => (hidden ? "hidden" : "visible"),
  });
});

afterEach(() => {
  for (const scope of scopes) {
    scope.stop();
  }
  scopes = [];
  vi.useRealTimers();
  vi.restoreAllMocks();
  localStorage.clear();
  delete (document as { visibilityState?: string }).visibilityState;
});

describe("useTranscriptReadPosition", () => {
  it("starts a session with no stored cursor at zero in both refs", () => {
    const { position } = setup();

    expect(position.readSeq.value).toBe(0n);
    expect(position.openedAtSeq.value).toBe(0n);
    expect(localStorage.length).toBe(0);
  });

  it("loads a stored cursor into both the cursor and the open snapshot", () => {
    localStorage.setItem(storageKey(SESSION), "42");

    const { position } = setup();

    expect(position.readSeq.value).toBe(42n);
    expect(position.openedAtSeq.value).toBe(42n);
  });

  it("treats a negative or unparsable stored cursor as zero", () => {
    localStorage.setItem(storageKey("negative"), "-7");
    localStorage.setItem(storageKey("garbage"), "not-a-seq");

    const negative = setup({ sessionName: "negative" });
    const garbage = setup({ sessionName: "garbage" });

    expect(negative.position.readSeq.value).toBe(0n);
    expect(negative.position.openedAtSeq.value).toBe(0n);
    expect(garbage.position.readSeq.value).toBe(0n);
    expect(garbage.position.openedAtSeq.value).toBe(0n);
  });

  it("advances only forward and ignores seqs behind the cursor", () => {
    const { position } = setup();

    position.markVisible([3n, 5n]);
    expect(position.readSeq.value).toBe(5n);

    position.markVisible([4n, 2n]);
    expect(position.readSeq.value).toBe(5n);

    position.markVisible([]);
    expect(position.readSeq.value).toBe(5n);
    expect(position.openedAtSeq.value).toBe(0n);
  });

  it("persists a visible advance only after the debounce", async () => {
    const { position } = setup();

    position.markVisible([5n]);
    expect(storedSeq()).toBeNull();

    await vi.advanceTimersByTimeAsync(249);
    expect(storedSeq()).toBeNull();

    await vi.advanceTimersByTimeAsync(1);
    expect(storedSeq()).toBe("5");
  });

  it("coalesces rapid advances into one write of the newest seq", async () => {
    const setItem = vi.spyOn(Storage.prototype, "setItem");
    const { position } = setup();

    position.markVisible([3n]);
    await vi.advanceTimersByTimeAsync(100);
    position.markVisible([7n]);
    await vi.advanceTimersByTimeAsync(250);

    expect(setItem).toHaveBeenCalledTimes(1);
    expect(setItem).toHaveBeenCalledWith(storageKey(SESSION), "7");
  });

  it("flushes the pending write when the tab is hidden", () => {
    const { position } = setup();

    position.markVisible([8n]);
    setVisibility("hidden");

    expect(storedSeq()).toBe("8");
  });

  it("leaves the pending write armed while the tab stays visible", async () => {
    const { position } = setup();

    position.markVisible([4n]);
    setVisibility("visible");
    expect(storedSeq()).toBeNull();

    await vi.advanceTimersByTimeAsync(250);
    expect(storedSeq()).toBe("4");
  });

  it("flushes the pending write on pagehide, repeatedly and idempotently", () => {
    const { position } = setup();

    position.markVisible([6n]);
    window.dispatchEvent(new Event("pagehide"));
    expect(storedSeq()).toBe("6");

    window.dispatchEvent(new Event("pagehide"));
    expect(storedSeq()).toBe("6");
  });

  it("flushes the session being left and loads the new session's cursor", async () => {
    localStorage.setItem(storageKey("sessions/two"), "2");
    const { position, sessionName } = setup();
    position.markVisible([9n]);

    sessionName.value = "sessions/two";

    expect(storedSeq("sessions/one")).toBe("9");
    expect(position.readSeq.value).toBe(2n);
    expect(position.openedAtSeq.value).toBe(2n);

    await vi.advanceTimersByTimeAsync(250);
    expect(storedSeq("sessions/one")).toBe("9");
    expect(storedSeq("sessions/two")).toBe("2");
  });

  it("forgets the cursor and the line when the session name empties", () => {
    localStorage.setItem(storageKey(SESSION), "5");
    const { position, sessionName } = setup();

    sessionName.value = "";

    expect(position.readSeq.value).toBe(0n);
    expect(position.openedAtSeq.value).toBe(0n);
  });

  it("moves caught up to the newest seq and persists immediately", () => {
    localStorage.setItem(storageKey(SESSION), "5");
    const { position } = setup({ lastSeq: 12n });
    expect(position.openedAtSeq.value).toBe(5n);

    position.markCaughtUp();

    expect(position.readSeq.value).toBe(12n);
    // The line re-anchors at the caught-up watermark, so a reply that arrives
    // afterwards is new again.
    expect(position.openedAtSeq.value).toBe(12n);
    expect(storedSeq()).toBe("12");
  });

  it("never moves the cursor back when the newest seq is stale", () => {
    localStorage.setItem(storageKey(SESSION), "9");
    const { position } = setup({ lastSeq: 4n });

    position.markCaughtUp();

    expect(position.readSeq.value).toBe(9n);
    expect(storedSeq()).toBe("9");
  });

  it("keeps working when storage reads throw", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("storage blocked");
    });

    const { position } = setup();

    expect(position.readSeq.value).toBe(0n);
    expect(position.openedAtSeq.value).toBe(0n);
  });

  it("keeps working when storage writes throw", async () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota exceeded");
    });
    const { position } = setup({ lastSeq: 3n });

    position.markVisible([2n]);
    await vi.advanceTimersByTimeAsync(250);
    expect(position.readSeq.value).toBe(2n);

    expect(() => position.markCaughtUp()).not.toThrow();
    expect(position.readSeq.value).toBe(3n);
    expect(position.openedAtSeq.value).toBe(3n);
  });

  it("keeps working when the storage object itself is unavailable", () => {
    const original = Object.getOwnPropertyDescriptor(
      globalThis,
      "localStorage"
    );
    Object.defineProperty(globalThis, "localStorage", {
      configurable: true,
      get() {
        throw new Error("site data blocked");
      },
    });
    try {
      const { position } = setup();

      expect(position.readSeq.value).toBe(0n);
      expect(() => position.markCaughtUp()).not.toThrow();
      expect(position.readSeq.value).toBe(0n);
    } finally {
      if (original) {
        Object.defineProperty(globalThis, "localStorage", original);
      } else {
        delete (globalThis as { localStorage?: Storage }).localStorage;
      }
    }
  });

  it("writes nothing while no session is open", async () => {
    const setItem = vi.spyOn(Storage.prototype, "setItem");
    const { position } = setup({ sessionName: "", lastSeq: 6n });

    position.markVisible([4n]);
    position.markCaughtUp();
    await vi.advanceTimersByTimeAsync(250);

    expect(setItem).not.toHaveBeenCalled();
    expect(localStorage.length).toBe(0);
    expect(position.readSeq.value).toBe(6n);
  });

  it("flushes the pending write and removes its listeners on scope disposal", () => {
    const removeFromDocument = vi.spyOn(document, "removeEventListener");
    const removeFromWindow = vi.spyOn(window, "removeEventListener");
    const { scope, position } = setup();
    position.markVisible([6n]);

    scope.stop();

    expect(storedSeq()).toBe("6");
    expect(removeFromDocument).toHaveBeenCalledWith(
      "visibilitychange",
      expect.any(Function)
    );
    expect(removeFromWindow).toHaveBeenCalledWith(
      "pagehide",
      expect.any(Function)
    );

    // A listener left behind would rewrite the cursor on the next pagehide.
    localStorage.setItem(storageKey(SESSION), "1");
    window.dispatchEvent(new Event("pagehide"));
    expect(storedSeq()).toBe("1");
  });
});
