package agentrunner

import "github.com/Ranxy/metaxisdata/backend/component/agentsandbox"

// Fixed technical limits for quality-agent file delivery. They are not workspace
// settings: the product intentionally exposes no file quota configuration. The
// single-file ceiling is the sandbox's own read limit, so an upload can never
// exceed what the workspace could read, and the count ceilings keep one message or
// wake from flooding the outbox.
const (
	agentFileMaxBytes                 int64 = agentsandbox.MaxUploadBytes
	agentFileMaxAttachmentsPerMessage       = 20
	agentFileMaxUploadsPerWake              = 20
	maxAskQuestions                         = 20
)
