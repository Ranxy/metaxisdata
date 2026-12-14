# Agent documentation

The few references an agent needs before changing a subsystem. Operator- and integrator-facing documentation lives in [docs/](../../docs/README.md).

The code, the tests and the nested `AGENTS.md` files beside a package are the primary source; a page belongs here only for what they cannot state — a defect in the pinned upstream dependency, or an open risk or debt whose absence would hide a real problem. Do not grow this tree back into a description of shipped code: a restated behavior is a second copy that drifts, and a drifted reference is worse than none. The same rules apply as in [AGENTS.md](../../AGENTS.md).

| Reference | Covers | Read when |
| --- | --- | --- |
| [i18n-glossary.md](i18n-glossary.md) | The one accepted rendering of each professional term per locale, and the table generated from `frontend/glossary.json` | Writing user-facing copy, translating `src/locales/*.json`, or renaming a concept |
| [omni-upstream-defects.md](omni-upstream-defects.md) | Defects in the pinned `bytebase/omni` parser/AST, with the evidence and the deliberate no-patch policy | Debugging a parser or AST surprise, or considering a dependency bump |
| [omni-grammar-support.md](omni-grammar-support.md) | How much of each engine's grammar the pinned omni reads, what a bump gained and lost, and what the analyzer does with the newly readable syntax | Asking why a statement is refused or mis-analysed, or re-measuring after a bump |
| [gohive-upstream-defects.md](gohive-upstream-defects.md) | Defects and gaps in the pinned `beltran/gohive/v2` Hive client — the status rendering, the missing dial hook, the absent transaction and bind variables — with the workaround each one forces | Debugging a Hive connection or error message, or considering a dependency bump |
| [security-open-items.md](security-open-items.md) | Security findings that are still open, each verified against the current code | Touching auth, credentials, outbound connections, pprof or the audit ledger |
| [backend-open-items.md](backend-open-items.md) | Open engineering debt that no other page owns | Touching `store`, `runner`, the request path or test infrastructure |

Deliberate, accepted decisions are in [docs/security-posture.md](../../docs/security-posture.md), the only authority for a knowing trade-off. The two open lists are current state rather than shipped behavior: re-verify a row before acting on it.
