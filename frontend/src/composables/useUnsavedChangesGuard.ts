import { onBeforeUnmount, onMounted, type Ref, ref } from "vue";
import { useRouter } from "vue-router";

export interface UnsavedChangesGuard {
  /** Whether the discard-confirmation dialog is open. */
  open: Ref<boolean>;
  /**
   * Run an action now, or ask first when the form is dirty. Use this for a
   * reload/refetch button that would otherwise replace the draft in place.
   */
  request: (action?: () => void | Promise<void>) => void;
  /** Close the dialog and keep the draft. */
  stay: () => void;
  /** Close the dialog and discard the draft. */
  leave: () => void;
}

/**
 * Protects a dirty settings form from silent loss on route navigation, browser
 * close/reload, and in-place actions such as "Reload". The caller renders
 * UnsavedChangesDialog bound to `open`, `stay` and `leave`; route changes are
 * paused until the user chooses. A browser unload can only show the native
 * prompt, which is why it is still registered for tab close and refresh.
 */
export function useUnsavedChangesGuard(
  isDirty: () => boolean
): UnsavedChangesGuard {
  const open = ref(false);
  let pendingAction: (() => void | Promise<void>) | null = null;
  let pendingRoute: ((leave: boolean) => void) | null = null;
  const router = useRouter();

  function takePending() {
    const action = pendingAction;
    const resolve = pendingRoute;
    pendingAction = null;
    pendingRoute = null;
    return { action, resolve };
  }

  function request(action?: () => void | Promise<void>) {
    if (!isDirty()) {
      if (action) {
        void action();
      }
      return;
    }
    pendingAction = action ?? null;
    open.value = true;
  }

  function stay() {
    open.value = false;
    const { resolve } = takePending();
    resolve?.(false);
  }

  function leave() {
    open.value = false;
    const { action, resolve } = takePending();
    if (action) {
      void action();
    }
    resolve?.(true);
  }

  // A route-level guard registered through the router rather than
  // onBeforeRouteLeave: the composable is also mounted in page tests outside a
  // RouterView, where the latter has no active route record. The guard lives
  // only while the page does, and in-page query changes stay allowed.
  const removeRouteGuard = router.beforeEach((to, from) => {
    if (!isDirty() || to.path === from.path) {
      return true;
    }
    open.value = true;
    return new Promise<boolean>((resolve) => {
      pendingRoute = resolve;
    });
  });

  function handleBeforeUnload(event: BeforeUnloadEvent) {
    if (!isDirty()) {
      return;
    }
    event.preventDefault();
    event.returnValue = "";
  }

  onMounted(() => window.addEventListener("beforeunload", handleBeforeUnload));
  onBeforeUnmount(() => {
    removeRouteGuard();
    window.removeEventListener("beforeunload", handleBeforeUnload);
  });

  return { open, request, stay, leave };
}
