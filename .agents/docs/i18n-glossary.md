# i18n glossary — Reference

> Maintenance reference for the one accepted rendering of every professional term per locale.
> The data is [frontend/glossary.json](../../frontend/glossary.json) (the single source of truth);
> this file is its generated, human- and agent-readable table plus the rules behind it.
> Related: [frontend/AGENTS.md](../../frontend/AGENTS.md) (i18n workflow and gates),
> [check-i18n-glossary.mjs](../../frontend/scripts/check-i18n-glossary.mjs) (gate, generator, lookup).

## What it is

A table that freezes the professional terminology: each term has exactly one accepted rendering per
locale, and people and agents consult it when **translating i18n copy**, **writing documentation** and
**naming code and comments**. It turns "reached for a synonym" drift into a CI failure instead of a
review comment someone has to catch by eye.

Terms are grouped into nine categories: Data, Lineage, OpenLineage, Ingestion, Access, Identity,
Integration, Platform, Conventions. Conventions also governs English casing and spelling
(`cancelled` -> `canceled`, `Signup` -> `sign-up`, `Openlineage` -> `OpenLineage`), because the English
copy is part of the product language too, not just the translation source.

## Data and generated artifacts

| Location | Role | Who edits it |
| --- | --- | --- |
| `frontend/glossary.json` | The single source of truth: terms, definitions, `scope`, `when`, `avoid` | A person, through a reviewed PR |
| The generated table in this file | The table people read; agents read exactly this block | The script only |
| `frontend/scripts/check-i18n-glossary.mjs` | The gate, the generator and the lookup tool | Changed together with the term rules |

The generated table sits between the `BEGIN GENERATED GLOSSARY` and `END GENERATED GLOSSARY` HTML
comment markers. **Never edit the table by hand**: `pnpm --dir frontend i18n` fails when it disagrees
with the JSON. The term data lives in the `frontend/` root rather than under `src/locales/` because
every `*.json` there is treated as a locale catalog by ESLint's `no-unused-keys` rule and by
`sort_i18n_keys.mjs`; a glossary is not a catalog, and mixing it in would read as a pile of unused keys.

## A term entry

```jsonc
{
  "id": "job",                       // lower-kebab-case, unique
  "category": "OpenLineage",         // must be declared in categories
  "definition": "...",               // one sentence, to disambiguate (the noun "view" vs the verb)
  "translations": { "en-US": "job", "zh-CN": "作业" },
  "scope": ["openlineage.", "openlineageSettings.", "home."],
  "when": { "en-US": "/\\bjobs?\\b/i" },
  "avoid": { "zh-CN": ["任务"] }
}
```

| Field | Meaning |
| --- | --- |
| `translations` | The fixed rendering. Every locale in `locales` must have a non-empty value |
| `definition` | The term's boundary: what counts as this term and what does not. Shown to people and agents |
| `scope` | i18n key prefixes that bound the `avoid` check. **Absent = every key** |
| `when` | An extra condition: the rule fires only on keys whose value in a named locale matches the pattern. Usually "the English source really uses this term" |
| `avoid` | Forbidden variants per locale. A string not wrapped in `/` is a literal substring; `/regex/flags` is a regular expression |

`scope` and `when` exist because one word often has several senses (`view` is a page view and a
database view; the Chinese `列` appears inside "arrange", "list" and "sequence"). Forbidding a variant
globally would misfire; pinning the rule to the key prefixes where the term really applies, and
requiring that the English source actually uses it, makes the rule strict without being noisy — the
`column` entry is written exactly that way.

## The gate

`pnpm --dir frontend i18n` runs three scripts in order, with `check-i18n-glossary.mjs` last:

1. **Integrity** — ids are unique and lower-kebab-case, every category is declared, every locale has a
   translation, every `scope` prefix exists in the catalog, and every pattern compiles.
2. **Drift** — any catalog value that matches an `avoid` variant fails, and the message names the
   locale, the key, the matched pattern and the rendering to use instead.
3. **Document sync** — the generated table must match the JSON byte for byte; duplicate or missing
   markers fail too.

A drift error looks like this:

```
  - zh-CN openlineage.searchJobsPlaceholder: contains "任务", but glossary "job" fixes "作业" — "搜索作业名称、…"
```

## Lookup

```bash
pnpm --dir frontend i18n:glossary                 # run the gate
pnpm --dir frontend i18n:glossary --show job      # look one term up
pnpm --dir frontend i18n:glossary --show lineage  # either locale's wording matches
pnpm --dir frontend i18n:glossary --write-doc     # rewrite the generated table
```

`--show` with no argument prints the whole table — one call before writing new copy, cheaper for an
agent than reading the JSON.

## Decisions

| Decision | Why |
| --- | --- |
| The JSON is the single source of truth; the Markdown table is generated | Two hand-maintained lists always drift; generating and gating removes "is the table right" as a question |
| Freeze terms, not whole sentences | Word order, tone and punctuation belong to the translator; locking whole sentences produces translationese and unmaintainable templates |
| Narrow rules by key-prefix `scope` and require the source to match `when` | Globally forbidding a variant of an ambiguous word (`view`, `run`, `column`) misfires; narrowed, the rule can be strict |
| The English side is governed too | The product has one set of language conventions; `cancelled`, `signin` and `Openlineage` have all appeared in real copy |
| Chinese keeps the Latin words in `Schema`, `SQL` and `API 密钥` | It is the project's existing habit (`README_zh.md` writes schema too); forcing a translation reduces readability |
| A `scope` prefix must match a real key | a term dies with the feature; the gate forces the maintainer to delete the dead rule instead of keeping decoration |
| The glossary lives in `frontend/glossary.json`, not `src/locales/` | Every `*.json` there is treated as a catalog (ESLint unused keys, the sorting script); a glossary is not a catalog |
| `--show` is allowed | People and agents have different entry points: a person reads the table, an agent spends one call to get a term's boundary |

## The generated table

<!-- BEGIN GENERATED GLOSSARY -->
| en-US | zh-CN | Category | Definition | Scope | Do not use |
| --- | --- | --- | --- | --- | --- |
| instance | 实例 | Data | A registered connection to one database server whose schemas are synced. | all keys | — |
| database | 数据库 | Data | A database inside an instance. | all keys | — |
| schema | Schema | Data | The namespace holding a database's tables, views and sequences. Kept in Latin script in Chinese copy. | manualSqlManagement., metadataBrowser., openlineage., explainSQL., instanceDetail., oauthConsent., home. | zh-CN: `/(?<!\{)schema/`, `模式` |
| table | 表 | Data | A relation in a schema; its definition is synced and analyzed for lineage. | all keys | — |
| column | 字段 | Data | A field of a table or view, and the unit of column-level lineage. | applicationSql., home., metadataBrowser., lineageGraph., openlineage., oauthConsent., manualSqlManagement., instanceDetail., explainSQL., databaseManagement. | when en-US ~ `/\bcolumns?\b/i`; zh-CN: `/列(?!级\|表)/` |
| sequence | 序列 | Data | A database sequence object the metadata browser tracks. | all keys | — |
| view | 视图 | Data | A database view, as opposed to the verb "view" (查看). | all keys | — |
| materialized view | 物化视图 | Data | A materialized view; its definition is analyzed for lineage like a view's. | all keys | — |
| DDL | DDL | Data | The DDL statement that defines a database object. | all keys | — |
| metadata | 元数据 | Data | The registry's record of an object's structure and attributes. | all keys | — |
| Metadata Browser | 元数据浏览器 | Data | The page that walks instance → database → schema → table → column. | all keys | — |
| Manual SQL | 手动 SQL | Data | A hand-written SQL definition stored with an object so it takes part in lineage analysis. | all keys | — |
| lineage | 血缘 | Lineage | The derivation of one object or field from another. | all keys | — |
| table-level lineage | 表级血缘 | Lineage | Lineage between whole tables or views. | all keys | — |
| column-level lineage | 列级血缘 | Lineage | Lineage between individual columns; the phrase is fixed, whatever the noun used for a column elsewhere. | lineageGraph., openlineage. | en-US: `/field[- ]?(level )?lineage/i`; zh-CN: `字段血缘`, `字段级血缘` |
| lineage graph | 血缘图 | Lineage | The canvas that draws lineage nodes and edges. | lineageGraph., openlineage. | zh-CN: `图谱` |
| upstream | 上游 | Lineage | The side a lineage edge comes from. | all keys | — |
| downstream | 下游 | Lineage | The side a lineage edge points to. | all keys | — |
| field trail | 字段轨迹 | Lineage | The chain of column-level hops followed from one field. | all keys | — |
| node | 节点 | Lineage | One object drawn on the lineage canvas. | all keys | — |
| edge | 边 | Lineage | One lineage relation drawn between two nodes. | all keys | — |
| OpenLineage | OpenLineage | OpenLineage | The OpenLineage event standard, and the feature that ingests its events. One word, capital O and L. | all keys | en-US: `/Openlineage/`; zh-CN: `/Openlineage/` |
| job | 作业 | OpenLineage | A unit of work named by an OpenLineage producer; its runs carry the lineage. | openlineage., openlineageSettings., home. | zh-CN: `任务` |
| run | 运行记录 | OpenLineage | One execution of a job, with the events it reported. In Chinese copy the noun is 运行记录, not the bare English word. | lineageGraph., openlineage., generalSettings. | zh-CN: `/\bruns?\b/i` |
| event | 事件 | OpenLineage | A single reported OpenLineage event. | all keys | — |
| dataset | 数据集 | OpenLineage | An input or output asset named by an OpenLineage event. | all keys | — |
| external dataset | 外部数据集 | OpenLineage | A dataset that resolves to no registered instance. | notifications., openlineage., openlineageSettings. | zh-CN: `external dataset` |
| namespace | 命名空间 | OpenLineage | The OpenLineage namespace that scopes job and dataset names. | notifications., openlineage., openlineageSettings. | zh-CN: `/(?<!\{)namespace(?!\})/i` |
| producer | 生产者 | OpenLineage | The OpenLineage producer URI that identifies the emitting integration. | all keys | — |
| integration | 集成 | OpenLineage | A tool that posts OpenLineage events to the ingestion endpoint. | all keys | — |
| ingest | 接入 | OpenLineage | Receiving OpenLineage events into the workspace. | notifications., generalSettings., openlineageSettings., home. | zh-CN: `摄取` |
| retention | 保留时长 | OpenLineage | How long persisted OpenLineage runs are kept. | all keys | — |
| application | 应用 | Ingestion | A registered application that reports the SQL it runs. | all keys | — |
| statement | 语句 | Ingestion | A sanitized SQL statement an application reported. | all keys | — |
| report | 上报 | Ingestion | What an application does with the SQL it runs. | all keys | — |
| API key | API 密钥 | Ingestion | The credential an application or an OpenLineage producer authenticates with. | all keys | zh-CN: `/API [Kk]ey/`, `/OpenLineage key/`, `/\bKey\b/` |
| fingerprint | 指纹 | Ingestion | The stable hash of a sanitized statement that identifies it across reports. | all keys | — |
| sanitize | 脱敏 | Ingestion | Replacing literals and stripping comments before a statement is stored. | all keys | — |
| workspace | 工作区 | Access | The single tenant a deployment serves; every member sees its data. | all keys | — |
| member | 成员 | Access | An account that can read the workspace. | all keys | — |
| user | 用户 | Access | An account the server knows; every user is a workspace member. | all keys | — |
| group | 用户组 | Access | Several users merged into one IAM subject. | all keys | — |
| role | 角色 | Access | A named set of permissions granted to users and groups. | all keys | — |
| permission | 权限 | Access | One allowed action inside the workspace. | all keys | — |
| audit log | 审计日志 | Access | The append-only ledger of auditable actions. | all keys | — |
| revoke | 撤销 | Access | Ending a credential's or an authorization's validity. The Chinese rendering is 撤销, matching the API key pages; never 吊销. | applicationManagement., connectedApps., openlineageSettings. | when en-US ~ `/\brevok/i`; zh-CN: `吊销`, `回收`, `作废`, `取消授权` |
| SSO | SSO | Identity | Single sign-on through a configured identity provider. | all keys | — |
| identity provider | 身份提供商 | Identity | An OAuth2/OIDC provider configured for browser login. | all keys | — |
| provider | 提供商 | Identity | A vendor that supplies something (an identity, an LLM); 提供商, never 提供方. | identityProviderSettings., generalSettings., llmProvider., explainSQL., home., login., ssoCallback. | zh-CN: `提供方`, `/(?<!\{)[Pp]rovider(?!\})/` |
| sign in | 登录 | Identity | Authenticating. Verb "sign in"; noun and adjective "sign-in". | generalSettings., login., ssoCallback., oauthConsent., deviceLogin., identityProviderSettings. | en-US: `/\bsignin\b/i` |
| sign up | 注册 | Identity | Creating an account. Verb "sign up"; noun and adjective "sign-up". | generalSettings., register., login. | en-US: `/\bsignup\b/i` |
| password | 密码 | Identity | The local credential of a user account. | all keys | — |
| session | 会话 | Identity | A signed-in browser session, and the token it carries. | all keys | — |
| MCP | MCP | Integration | The Model Context Protocol endpoint the server exposes when enabled. | all keys | — |
| OAuth 2.1 | OAuth 2.1 | Integration | The OAuth 2.1 authorization server that backs MCP clients. | all keys | — |
| connected app | 已连接应用 | Integration | An MCP client a user authorized to act on their behalf; one record per user and client authorization. Not a browser session. | connectedApps., menu. | when en-US ~ `/\bconnected apps?\b/i`; zh-CN: `已连接的应用`, `关联应用`, `连接的应用`, `第三方应用` |
| external URL | 外部地址 | Integration | The address this deployment is reached at, which MCP tokens are bound to. | generalSettings., openlineageSettings. | zh-CN: `external URL`, `external url` |
| environment | 环境 | Platform | A catalogue label instances can be assigned to. | all keys | — |
| time zone | 时区 | Platform | The IANA zone a stored clock time is interpreted in; empty means UTC. | dataQuality., dataQualitySettings., notificationSettings. | en-US: `/\btimezone\b/i` |
| sync | 同步 | Platform | Pulling a source's schema into the registry. | all keys | — |
| LLM provider | LLM 提供商 | Platform | A configured model endpoint that the model-backed features can call: Explain SQL explanations, the data quality analyses and the quality agents. | all keys | — |
| Explain SQL | 解释 SQL | Platform | The LLM-assisted SQL explanation feature. | all keys | — |
| sandbox | 沙箱 | Platform | The temporary private workspace a quality agent drafts a report in before publishing it. It is not a data source, holds no durable state and is never backed up. | all keys | — |
| canceled | 已取消 | Conventions | American English spelling, one l: canceled. | error., common., environment. | en-US: `cancelled` |
| email | 邮箱 | Conventions | One word, no hyphen. | all keys | en-US: `e-mail` |
| filter | 筛选 | Conventions | Narrowing a list. The noun and the verb are 筛选. | manualSqlManagement., metadataBrowser., auditLogs., applicationSql., home. | zh-CN: `过滤` |
| SQL | SQL | Conventions | Always upper case, including inside Chinese copy. | all keys | en-US: `/\bSql\b/`; zh-CN: `/\bSql\b/` |
| create | 创建 | Conventions | A button that opens a blank form is 新建; the imperative and the past tense are 创建 (创建时间). | all keys | — |
| refresh | 刷新 | Conventions | Refresh is 刷新. Reloading a stored definition is 重新加载; Regenerate is 重新生成. | all keys | — |
| data quality | 数据质量 | Data Quality | The correctness and completeness of the data itself, as opposed to the registry's record of it. | dataQuality., menu. | — |
| coverage | 覆盖率 | Data Quality | The share of the monitorable tables and columns that enabled checks watch. | dataQuality. | zh-CN: `覆盖度` |
| quality score | 质量分 | Data Quality | The 0-100 weighted health of a target or the workspace over its judged checks; unset, not 100, while nothing has been judged. | dataQuality. | zh-CN: `质量评分`, `质量得分` |
| pass rate | 通过率 | Data Quality | The share of a target's recent completed executions that passed. | dataQuality. | zh-CN: `合格率` |
| superseded | 已失效 | Data Quality | The server closed a proposal because its fact now exists; it was never a person's decision, and the same proposal may be queued again later. | dataQuality. | zh-CN: `已取代`, `已作废` |
| withdrawn | 已撤回 | Data Quality | The proposing agent retracted its own undecided proposal; it was never a person's decision, and the same proposal may be queued again later. | dataQuality. | zh-CN: `已撤销` |
| check | 检查 | Data Quality | One typed check over one target table or column, run on a schedule or on demand, authored inside its target contract. | dataQuality., menu. | — |
| check type | 检查类型 | Data Quality | The category a check belongs to; it decides which configuration the check carries and how its verdict is read. | dataQuality. | en-US: `/\brule types?/i`; zh-CN: `规则类型`, `规则种类` |
| check result | 检查结果 | Data Quality | The verdict of an execution. | dataQuality. | — |
| execution | 执行 | Data Quality | One rule checked once, manually or on a schedule, with its verdict and the evidence behind it; the Chinese noun is 执行, never 运行记录 (that is an OpenLineage run). | dataQuality., menu. | zh-CN: `运行记录` |
| issue | 质量问题 | Data Quality | A persistent problem behind a rule's failing executions that needs attention. | dataQuality. | — |
| dimension | 维度 | Data Quality | The quality aspect a rule measures, e.g. completeness or timeliness. | dataQuality. | zh-CN: `度量` |
| timeliness | 及时性 | Data Quality | The quality dimension for whether the data is up to date; the freshness rule measures it, but Chinese copy names the dimension 及时性 and the rule type 时效性. | dataQuality.dimension. | zh-CN: `时效性` |
| severity | 严重级别 | Data Quality | How much an issue on a rule matters. | dataQuality. | zh-CN: `严重程度`, `严重性` |
| threshold | 阈值 | Data Quality | The bound an observed value is compared with. | dataQuality. | zh-CN: `阀值`, `门槛` |
| observed value | 实际值 | Data Quality | What a rule measured in one execution. | dataQuality. | zh-CN: `观测值`, `实测值` |
| failure sample | 失败样本 | Data Quality | A failed row kept as evidence, already truncated. | dataQuality. | zh-CN: `失败样例` |
| freshness | 时效性 | Data Quality | How recently the data was updated. | dataQuality. | zh-CN: `新鲜度` |
| uniqueness | 唯一性 | Data Quality | Whether values, or tuples of values, occur only once. | dataQuality. | — |
| accepted values | 允许值 | Data Quality | The rule that every value of a column comes from an accepted set: a fixed list, another column of the same target, or a query. | dataQuality. | zh-CN: `枚举值` |
| referential integrity | 引用完整性 | Data Quality | Whether a child row's value has a matching parent row. | dataQuality. | zh-CN: `参照完整性` |
| schema drift | 结构漂移 | Data Quality | The rule that compares the target's live column list with the snapshot taken when the rule was saved. | dataQuality. | zh-CN: `表结构一致性`, `表结构漂移`, `字段结构漂移`, `模式漂移` |
| grouped row count | 分组行数 | Data Quality | The rule that groups rows by columns and bounds each group's row count. | dataQuality. | zh-CN: `分组检查` |
| passing rows | 通过行 | Data Quality | The rows a failed or warned check counted as passing, kept beside the failed rows so a reviewer can compare the two populations. | dataQuality. | — |
| segment check | 分片检查 | Data Quality | The rule that groups rows into segments and fails the segments the check's recent runs observed but the current run no longer has. | dataQuality. | zh-CN: `分段检查`, `维度检查` |
| aggregate value | 聚合值 | Data Quality | The rule that bounds one column's aggregate value (sum, average, extremes, standard deviation or percentile). | dataQuality. | zh-CN: `聚合检查`, `聚合校验` |
| reference table | 参考表 | Data Quality | The relation a cross-table reconciliation compares the target against. It is a registry target, so it may live in any instance, database or schema and may be a table, external table, view or materialized view. | dataQuality. | zh-CN: `右侧表`, `引用表`, `对照表` |
| cross-table reconciliation | 跨表对账 | Data Quality | The rule that compares one aggregate of the target table with one of another table and bounds their difference. | dataQuality. | zh-CN: `跨表校验`, `跨表比较` |
| dry run | 干跑 | Data Quality | Compiling and probing a rule without saving it or creating an execution. | dataQuality. | — |
| sampled | 采样 | Data Quality | Judged from a sample of rows rather than every row. | dataQuality. | zh-CN: `抽样` |
| sampling | 采样 | Data Quality | Reading part of a target in one execution — a share of the rows or a bounded row count — instead of every row the filter selects. | dataQuality. | zh-CN: `抽样` |
| time variable | 时间变量 | Data Quality | A placeholder such as ${today} in a filter value or custom SQL that the server resolves per execution in the workspace's check time zone; the browser never resolves it. | dataQuality., dataQualitySettings. | when en-US ~ `/\btime variables?\b/i` |
| timeout | 超时 | Data Quality | How long one check's query may run, in seconds; zero or blank means the server default. | dataQuality. | — |
| suggestion | 建议 | Data Quality | A model-proposed rule draft or column label waiting for a person to accept or reject it. | dataQuality., menu. | zh-CN: `提议`, `意见` |
| semantic label | 语义标注 | Data Quality | The accepted meaning of a column, such as email address or business key, chosen from the semantic type catalog. | dataQuality. | zh-CN: `语义标签`, `语意标注` |
| column profile | 字段画像 | Data Quality | The measured facts about a column's values — null rate, distinct count, extremes, lengths — without reading the rows. | dataQuality. | zh-CN: `列画像`, `字段剖析` |
| owner | 负责人 | Data Quality | The workspace member responsible for a rule. | dataQuality. | zh-CN: `所有者`, `拥有人` |
| channel | 渠道 | Notifications | An administrator-configured outbound destination for workspace notifications. | notificationSettings. | zh-CN: `通道`, `信道` |
| delivery | 投递 | Notifications | One queued attempt to post one notification event to one channel. | notificationSettings. | zh-CN: `推送记录`, `发送记录` |
| Webhook | Webhook | Notifications | A generic HTTP endpoint that receives a signed JSON body. | notificationSettings. | zh-CN: `网络钩子`, `回调地址`, `钩子` |
| DingTalk | 钉钉 | Notifications | A DingTalk group robot that receives notification text. | notificationSettings. | zh-CN: `钉钉机器人`, `钉钉群机器人` |
| WeCom | 企业微信 | Notifications | A WeCom group robot whose key is part of the webhook URL. | notificationSettings. | zh-CN: `企微`, `企业微信号` |
| Feishu | 飞书 | Notifications | A Feishu custom bot that receives notification text. | notificationSettings. | zh-CN: `飞书机器人`, `飞书群机器人` |
| SMTP | SMTP | Notifications | The mail transport the workspace email setting points at. | notificationSettings. | — |
| quiet hours | 静默时段 | Notifications | A workspace schedule during which outbound notifications are held instead of delivered. | notificationSettings. | zh-CN: `免打扰时段`, `安静时段` |
| maintenance window | 维护窗口 | Notifications | A one-off absolute quiet window, for planned maintenance. | notificationSettings. | zh-CN: `维护时段` |
| routing rule | 路由规则 | Notifications | An owner or team rule that sends matching events to the channels it names. | notificationSettings. | zh-CN: `路由策略`, `分发规则` |
| not monitored | 未监控 | Data Quality | The state of a registry object that no live check watches. It is not a health verdict: it never renders as green or as 100%. | dataQuality. | — |
| all checks paused | 检查已全部暂停 | Data Quality | The state of a target whose checks all exist but none is enabled. Nothing is verified, so it is not a health verdict. | dataQuality. | — |
| last run | 最近运行 | Data Quality | When a target's checks last produced a verdict, rendered as a relative time and never as a raw timestamp in a list. | dataQuality. | — |
| trend | 趋势 | Data Quality | A check's judged values over its recent executions, plotted oldest to newest. | dataQuality. | zh-CN: `走势` |
| baseline | 基线 | Data Quality | The previous measurement a row-count-change check compares its current count with. | dataQuality. | — |
| cron expression | cron 表达式 | Data Quality | A standard five-field expression (minute hour day-of-month month day-of-week) a target's schedule can run on instead of a fixed interval, evaluated in an IANA time zone. | dataQuality. | — |
| run cadence | 运行频率 | Data Quality | How often one check needs to run inside its target's schedule: follow the target, or at most once an hour, a day or a week. The target's tick is the floor, and a manual run ignores it. | dataQuality. | — |
| downstream impact | 下游影响 | Data Quality | What a target's data reaches downstream, read from recorded lineage; it is evidence of consumers, never a complete list of them. | dataQuality.impact. | — |
| root cause candidate | 根因候选 | Data Quality | An upstream target whose failing checks or changed structure may explain a failure; a candidate is evidence to check, not a cause proven. | dataQuality.impact. | — |
| consumption coverage | 消费覆盖率 | Data Quality | The share of recorded consumer assets — assets another object's lineage reads — that have an enabled check. Its denominator is not the coverage card's, which counts every monitorable object. | dataQuality.overview.consumption | — |
| code table | 代码表 | Data Quality | A workspace-defined list of accepted codes a standard-code check validates against when the code set is not bundled with the server. | dataQuality., dataQualitySettings. | — |
| standard code | 标准编码 | Data Quality | A check that validates one column against a national or industry code standard. | all keys | — |
| rule template | 规则模板 | Data Quality | A ready-made check configuration a reader can start from in the rule composer. | all keys | — |
| unified social credit code | 统一社会信用代码 | Data Quality | The 18-character national identifier issued to organizations in China. | all keys | — |
| organization code | 组织机构代码 | Data Quality | The nine-character national identifier for an organization, with a check digit. | all keys | — |
| resident ID card | 居民身份证 | Data Quality | An 18-character Chinese resident identity card number, with a check digit. | all keys | — |
| administrative division code | 行政区划代码 | Data Quality | A code from the national administrative division table identifying a region. | all keys | — |
| industry classification code | 行业分类代码 | Data Quality | A code from the national industry classification table identifying an economic activity. | all keys | — |
| contract | 契约 | Data Quality | The target-level layer above the checks: the shared filter, the default severity, the declared intent and the published version history. | dataQuality. | zh-CN: `合同` |
| intent | 意图 | Data Quality | What a target promises above its checks: how critical it is, the properties it commits to and the requirements it has explicitly waived. | dataQuality. | — |
| plan | 计划 | Data Quality | The declared coverage a target promises plus the enabled checks that implement it; a target with checks but no contract has no plan. | dataQuality. | — |
| coverage declaration | 覆盖声明 | Data Quality | One property and scope a plan promises to monitor, whether from the criticality template or from an explicit intent statement. | dataQuality. | zh-CN: `覆盖要求` |
| coverage gap | 覆盖缺口 | Data Quality | A declared requirement that no enabled check satisfies and that no valid exemption waives. It is not the same number as the coverage rate. | dataQuality. | — |
| context window | 上下文窗口 | Platform | The largest combined request and response context one model accepts, in tokens. The quality agent uses it to decide when to compact a conversation. | llmProvider. | — |
| max output tokens | 最大输出 token 数 | Platform | The output-token ceiling one model call requests from a model. | llmProvider. | — |
| file | 文件 | Data Quality | One stored artifact a quality agent hands to a person; it is fetched by name and saved under its display name. | qualityAgent., dataQualitySettings. | zh-CN: `档案`, `文檔` |
| attachment | 附件 | Data Quality | A delivered file carried by one owner-visible agent message. | qualityAgent., dataQualitySettings. | zh-CN: `附带文件`, `附档` |
| download | 下载 | Data Quality | The act of streaming a delivered file's bytes into the browser. | qualityAgent., dataQualitySettings. | zh-CN: `下載` |
| citation number | 编号 | Data Quality | The public number an owner cites as #125 for a quality issue, execution, check or draft; it is not the resource id or a run's row id, and the app resolves it into a link. | dataQuality. | — |
| report | 报告 | Data Quality | The durable document an agent publishes to its owner, or a quality export saved as one; it has its own URL, sharing and comments. | all keys | — |
<!-- END GENERATED GLOSSARY -->
