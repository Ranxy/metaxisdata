import { readonly, ref } from "vue";
import { getDebugConfig } from "@/api/setting";
import { useAuthStore } from "@/store/modules/auth";

/**
 * The workspace runtime debug switch, as the SPA needs it.
 *
 * The debug view of a quality agent is a developer surface, so this composable is
 * deliberately narrow: reading the switch itself needs `settings.get` (an
 * administrator permission), and a caller without it is answered `false` without
 * a request — the view is hidden from them anyway, and a guaranteed
 * PermissionDenied on every agent page would be noise.
 *
 * The state is per call site on purpose: the tab strip and the debug page each
 * read it once, and no module-level cache means one test cannot leak a resolved
 * switch into the next. A failed read is `false`: the view is an enhancement, and
 * an unavailable switch must not turn into a page error.
 */
export function useDebugMode() {
  const authStore = useAuthStore();
  const enabled = ref(false);
  const loaded = ref(false);

  async function refresh(): Promise<void> {
    if (!authStore.hasPermission("metaxisdata.settings.get")) {
      enabled.value = false;
      loaded.value = true;
      return;
    }
    try {
      enabled.value = (await getDebugConfig()).enabled;
    } catch {
      enabled.value = false;
    } finally {
      loaded.value = true;
    }
  }

  return {
    enabled: readonly(enabled),
    loaded: readonly(loaded),
    refresh,
  };
}
