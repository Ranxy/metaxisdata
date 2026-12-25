# Documentation

Documentation for running and integrating with a Metaxisdata deployment. The maintenance references an agent needs before changing code live in [.agents/docs/](../.agents/docs/README.md) (English only).

Only the two onboarding guides — the deployment guide and the local trial — are maintained in both languages; every other document here is English-only, so a translated copy cannot drift out of date.

| Doc | Covers |
| --- | --- |
| [deploy.md](deploy.md) ([中文](deploy_zh.md)) | Building and running the container image, the prebuilt release binary, and every environment variable it reads. |
| [local-trial.md](local-trial.md) ([中文](local-trial_zh.md)) | The compose stack, for a throwaway instance on your own machine. |
| [mcp.md](mcp.md) | Connecting an MCP client to this deployment: the two workspace settings it needs, the client configuration, the authorization flow, the read-only tools it exposes and the operational notes. |
| [application-sql-reporting.md](application-sql-reporting.md) | Letting an application report the SQL it runs: registering it, issuing a key, the report format, the response and its reason codes, retry semantics, and what the deployment stores. |
| [notifications.md](notifications.md) | The inbox, outbound channels: configuring a webhook, what it receives, the delivery body and signature, retries, and the permission and credential rules. |
| [data-quality.md](data-quality.md) | Running data quality checks: the read-only data source a query rule needs, writing and scheduling rules, the six result statuses, issues and notifications, profiles/labels/suggestions, the model-analysis switch and its data-egress defaults, retention, and troubleshooting. |
| [quality-agents.md](quality-agents.md) | Running the built-in quality agents: where they live, enabling the runtime, creating an agent, what it does, the workspace token limit and blocks, the settings and file limits, and troubleshooting. |
| [quality-agent-im.md](quality-agent-im.md) | Connecting a quality agent to an IM provider (Feishu today): the app and scopes, channel settings, linked external accounts and identity resolution (OAuth sign-in and Agent recognition), owner direct messages, read-only and collaborating group chats, action approvals, report sharing, outbound retries, retention, ownership transfer and troubleshooting. |
| [quality-agent-im-runbook.md](quality-agent-im-runbook.md) | Operating the IM integration and OAuth identity providers: application setup, provider configuration and tests, linking and managing accounts, rollout, action-approval smoke tests, monitoring and alerts, rollback and known limits. |
| [feishu-link-preview.md](feishu-link-preview.md) | Showing inline titles for Data Quality Issue and report links in Feishu: the workspace-level preview application and its identity provider, the External URL and URL rules, viewer identity and access, refresh, rollout, troubleshooting and rollback. |
| [reports.md](reports.md) | Durable agent and quality reports: the list and reading page, sharing, public links, comments, deleting, retention and backups, saved quality reports, and troubleshooting. |
| [security-posture.md](security-posture.md) | The deliberate, accepted security and deployment decisions — each one a trade-off chosen for a self-hosted, single-database deployment. Read it before "fixing" behavior it describes. |
