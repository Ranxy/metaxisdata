import {
  type Component,
  defineAsyncComponent,
  defineComponent,
  h,
  onBeforeUnmount,
  onMounted,
  ref,
} from "vue";
import { useI18n } from "vue-i18n";

/** A quiet placeholder while the renderer's chunk downloads. */
const MarkdownLoading = defineComponent({
  name: "MarkdownLoading",
  setup: () => () =>
    h("div", {
      class:
        "h-4 w-4 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground",
      "aria-hidden": "true",
    }),
});

/**
 * A lazy chunk can fail (an old tab after a deploy asks for a file that no
 * longer exists); the panel says so instead of staying blank forever.
 */
const MarkdownFailure = defineComponent({
  name: "MarkdownFailure",
  setup() {
    const { t } = useI18n();
    return () =>
      h("p", { class: "text-sm text-destructive" }, t("error.unknown"));
  },
});

/**
 * The markdown renderer, loaded with the first panel that shows an explanation.
 *
 * `markstream-vue` is about a megabyte of renderer plus its CSS. It used to be a
 * static dependency of the data-quality workbench and the ExplainSQL page, so
 * opening a rule workspace downloaded it even for a reader who never asked for
 * an AI explanation. Monaco is kept out of the static graph the same way
 * (`monaco-editor/lazy-editor.ts`); the stylesheet travels with this chunk
 * instead of `main.ts` so a page that never renders markdown never pays for it.
 */
interface MarkdownLinkNode {
  href: string;
  text: string;
  title?: string | null;
}

interface MarkdownModule {
  default: Component;
  LinkNode: Component;
  setCustomComponents: (id: string, mapping: { link: Component }) => void;
}

/**
 * One load per tab: the session page warms the chunk and the first transcript
 * render resolves the same promise, so the override is registered once instead of
 * being rebuilt on every mount.
 */
let rendererPromise: Promise<Component> | null = null;

async function buildMarkdownRenderer(): Promise<Component> {
  await import("markstream-vue/index.css");
  const [markdownModule, qualityLink] = await Promise.all([
    import("markstream-vue"),
    import("@/components/common/QualityReferenceLink.vue"),
  ]);
  const markdown = markdownModule as unknown as MarkdownModule;

  // The link override is registered under a scoped id so it cannot leak into any
  // other renderer instance. It is defined here, not in a sibling module, because
  // this file is the only one allowed to import the renderer at all (see the
  // bundle-shape test): the app's own link node stays out of the static graph.
  const QualityLink = defineComponent({
    name: "QualityMarkdownLink",
    inheritAttrs: false,
    props: {
      node: { type: Object as () => MarkdownLinkNode, required: true },
    },
    setup(props, { attrs }) {
      return () =>
        h(qualityLink.default, {
          ...attrs,
          node: props.node,
          fallback: markdown.LinkNode,
        });
    },
  });
  markdown.setCustomComponents("quality-reference", { link: QualityLink });

  // The renderer gets one id-scoped override, so every markdown surface (agent
  // messages, ask cards, reports, SQL explanations) renders links the same way.
  return defineComponent({
    name: "QualityMarkdown",
    inheritAttrs: false,
    props: {
      content: { type: String, default: "" },
      final: { type: Boolean, default: false },
      mode: { type: String, default: undefined },
      // Opt-in: a reply is content inside a page that already has its own
      // heading, so its headings move one level down. A document surface (a
      // report body) prepares its own levels and must not be shifted again.
      demoteHeadings: { type: Boolean, default: false },
    },
    setup(props, { attrs }) {
      const root = ref<{ $el?: Element } | null>(null);
      let observer: MutationObserver | null = null;

      // markstream-vue renders, for every column boundary of every table, a
      // transparent 8x44 `<button class="table-node__resize-handle"
      // aria-label="Resize columns N and N+1">` that only appears on hover and
      // only responds to pointer events. It is a mouse affordance, but it is
      // focusable: a transcript with a few tables put dozens of invisible stops
      // between the page and the composer (measured: 39 stops, composer 149th
      // of 165). The renderer offers no switch for it and the handles are its
      // own DOM, so the subtree it produced is marked as decoration instead —
      // by class name, which a bump could rename; `tableFocus.test.ts` renders
      // a real table so the rename fails a test rather than silently returning
      // the stops.
      // In a chat bubble the reply is content inside the page, not the page: a
      // report that starts with "# Heading" would otherwise contribute a second
      // h1 and a flat outline to the screen. `aria-level` shifts the announced
      // level one step down while the element keeps its size and its heading
      // semantics, so the reply is still navigable by heading.
      const demoteHeadings = (element: Element) => {
        for (const heading of element.querySelectorAll(
          "h1, h2, h3, h4, h5, h6"
        )) {
          const level = Number(heading.tagName.slice(1));
          heading.setAttribute("role", "heading");
          heading.setAttribute("aria-level", String(Math.min(level + 1, 6)));
        }
      };

      const decorateRenderedTree = () => {
        const element = root.value?.$el;
        if (!(element instanceof Element)) {
          return;
        }
        for (const handle of element.querySelectorAll(
          "button.table-node__resize-handle"
        )) {
          handle.setAttribute("tabindex", "-1");
          handle.setAttribute("aria-hidden", "true");
        }
        if (props.demoteHeadings) {
          demoteHeadings(element);
        }
      };

      onMounted(() => {
        decorateRenderedTree();
        const element = root.value?.$el;
        if (!(element instanceof Element)) {
          return;
        }
        observer = new MutationObserver(decorateRenderedTree);
        // Attribute changes are not observed, so the marking below cannot
        // re-trigger the observer.
        observer.observe(element, { childList: true, subtree: true });
      });
      onBeforeUnmount(() => observer?.disconnect());

      return () =>
        h(markdown.default, {
          ...attrs,
          ref: root,
          content: props.content,
          final: props.final,
          mode: props.mode,
          customId: "quality-reference",
        });
    },
  });
}

function loadMarkdownRenderer(): Promise<Component> {
  if (rendererPromise === null) {
    rendererPromise = buildMarkdownRenderer();
  }
  return rendererPromise;
}

/**
 * Downloads the renderer without rendering anything.
 *
 * A transcript opens scrolled to its newest message. That message is rendered by
 * this lazy chunk, so a pane that lands before the chunk arrives has to jump
 * again when the placeholder is replaced by real content — briefly showing the
 * wrong scroll position. Warming the chunk while the first page of messages is
 * still in flight shortens that window; the landing loop still covers a cold
 * cache. Failure is swallowed: the component has its own error state, and a
 * preload that could not run must not surface anywhere.
 */
export function preloadMarkdown(): Promise<void> {
  return loadMarkdownRenderer().then(
    () => undefined,
    () => undefined
  );
}

export const AsyncMarkdown = defineAsyncComponent({
  loader: loadMarkdownRenderer,
  delay: 200,
  timeout: 15_000,
  loadingComponent: MarkdownLoading,
  errorComponent: MarkdownFailure,
});
