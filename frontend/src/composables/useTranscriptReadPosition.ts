import { getCurrentScope, onScopeDispose, type Ref, ref, watch } from "vue";

/** The browser-local read cursor of one quality-agent work session. */
const STORAGE_PREFIX = "metaxisdata.qualityAgent.readSeq/";
/** A transcript scroll reports visible rows continuously; writes coalesce. */
const PERSIST_DELAY_MS = 250;

export interface TranscriptReadPositionOptions {
  /** The session whose transcript is open; empty while none is resolved. */
  sessionName: () => string;
  /** The newest transcript seq the reader could have reached. */
  lastSeq: () => bigint;
}

export interface TranscriptReadPosition {
  /**
   * The last seq the reader has seen. It advances monotonically while a session
   * is open and is the cursor the next visit resumes from.
   */
  readSeq: Ref<bigint>;
  /**
   * The watermark the "new messages" line starts from. It is the cursor captured
   * when the session opened, and it only moves when the reader catches up — so the
   * line stays where their previous visit stopped while they read forward, and a
   * reply that arrives afterwards is marked as new again without a reload.
   */
  openedAtSeq: Ref<bigint>;
  /** Advance the cursor to the newest of `seqs`, persisting after a pause. */
  markVisible: (seqs: readonly bigint[]) => void;
  /** The reader reached the newest message: persist now and drop the line. */
  markCaughtUp: () => void;
}

/**
 * Reads one session's persisted cursor. A cursor left by another tab is a
 * decimal string; anything else (an older format, a hand-edited value) is an
 * unknown starting point rather than a parse error the page would show.
 */
function readStoredReadSeq(sessionName: string): bigint {
  const store = storage();
  if (!store) {
    return 0n;
  }
  try {
    const raw = store.getItem(`${STORAGE_PREFIX}${sessionName}`);
    if (raw === null) {
      return 0n;
    }
    const stored = BigInt(raw);
    return stored > 0n ? stored : 0n;
  } catch {
    return 0n;
  }
}

function writeStoredReadSeq(sessionName: string, seq: bigint): void {
  const store = storage();
  if (!store) {
    return;
  }
  try {
    store.setItem(`${STORAGE_PREFIX}${sessionName}`, seq.toString());
  } catch {
    // A private-mode or full-quota write fails silently: the cursor is a
    // convenience, not state the page can depend on.
  }
}

/**
 * `localStorage` can throw on the property access itself when site data is
 * blocked, before any read or write is attempted.
 */
function storage(): Storage | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

/**
 * The reading position of one transcript: the last seq this browser has seen in
 * a quality-agent work session, persisted per session so a revisit draws the
 * "new messages" line at the previous position and counts what arrived since.
 *
 * The open snapshot and the live cursor are deliberately separate: `openedAtSeq`
 * is immutable for the visit (until the reader catches up), while `readSeq` moves
 * as rows scroll into view and is what gets persisted. The composable owns no
 * transcript semantics: the page decides when a row is visible and when the
 * reader reached the newest message.
 */
export function useTranscriptReadPosition(
  options: TranscriptReadPositionOptions
): TranscriptReadPosition {
  const readSeq = ref(0n);
  const openedAtSeq = ref(0n);

  // The session the refs describe. A write armed for one session must never
  // land after the reader switched to another.
  let currentSession = "";
  let persistTimer: ReturnType<typeof setTimeout> | undefined;

  function clearPersistTimer(): void {
    if (persistTimer !== undefined) {
      clearTimeout(persistTimer);
      persistTimer = undefined;
    }
  }

  /** Write the current cursor now; every flush boundary goes through here. */
  function persist(): void {
    clearPersistTimer();
    if (!currentSession) {
      return;
    }
    writeStoredReadSeq(currentSession, readSeq.value);
  }

  function schedulePersist(): void {
    if (!currentSession) {
      return;
    }
    clearPersistTimer();
    persistTimer = setTimeout(() => {
      persistTimer = undefined;
      persist();
    }, PERSIST_DELAY_MS);
  }

  function openSession(sessionName: string): void {
    // Flush first: a timer armed a moment ago still belongs to the session
    // being left, and must not be written against the new key.
    persist();
    currentSession = sessionName;
    if (!sessionName) {
      // No session resolved: nothing may be read or written, and the previous
      // session's line must not survive the switch.
      readSeq.value = 0n;
      openedAtSeq.value = 0n;
      return;
    }
    const stored = readStoredReadSeq(sessionName);
    readSeq.value = stored;
    openedAtSeq.value = stored;
  }

  // Synchronous so a visible-row callback that runs in the same tick as the
  // session switch already sees the new session's cursor.
  watch(options.sessionName, openSession, { immediate: true, flush: "sync" });

  function markVisible(seqs: readonly bigint[]): void {
    let newest = readSeq.value;
    for (const seq of seqs) {
      if (seq > newest) {
        newest = seq;
      }
    }
    if (newest === readSeq.value) {
      return;
    }
    readSeq.value = newest;
    schedulePersist();
  }

  function markCaughtUp(): void {
    const newest = options.lastSeq();
    // A page can report caught-up before the newest transcript page has loaded
    // (or when the server's newest is behind this browser's cursor); only ever
    // move the cursor forward.
    if (newest > readSeq.value) {
      readSeq.value = newest;
    }
    // The line re-anchors at the caught-up watermark instead of disappearing: the
    // owner who scrolls away again must see the next reply marked as new.
    if (readSeq.value > openedAtSeq.value) {
      openedAtSeq.value = readSeq.value;
    }
    persist();
  }

  function onVisibilityChange(): void {
    if (document.visibilityState === "hidden") {
      persist();
    }
  }

  function onPageHide(): void {
    persist();
  }

  document.addEventListener("visibilitychange", onVisibilityChange);
  window.addEventListener("pagehide", onPageHide);

  if (getCurrentScope()) {
    onScopeDispose(() => {
      persist();
      document.removeEventListener("visibilitychange", onVisibilityChange);
      window.removeEventListener("pagehide", onPageHide);
    });
  }

  return { readSeq, openedAtSeq, markVisible, markCaughtUp };
}
