import { onBeforeUnmount, onMounted, type Ref, ref } from "vue";

/**
 * Tracks the rendered width of a container so a chart can lay itself out from
 * real geometry. The fallback covers the first frame; the container's own width
 * and every later window resize replace it.
 */
export function useMeasuredWidth(
  container: Ref<HTMLElement | null>,
  fallbackWidth: number
) {
  const width = ref(fallbackWidth);

  const measure = () => {
    const measured = container.value?.clientWidth ?? 0;
    if (measured > 0) {
      width.value = measured;
    }
  };

  let observer: ResizeObserver | undefined;
  onMounted(() => {
    measure();
    if (container.value && typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(measure);
      observer.observe(container.value);
    }
    window.addEventListener("resize", measure);
  });
  onBeforeUnmount(() => {
    observer?.disconnect();
    window.removeEventListener("resize", measure);
  });

  return { width, measure };
}
