package agentrunner

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// maxDisplayNameRunes bounds the name a person sees and the download filename
	// the browser builds. A longer model-supplied name is cut at rune granularity,
	// keeping the extension.
	maxDisplayNameRunes = 120
	// maxContentTypeSniffBytes is the head http.DetectContentType reads.
	maxContentTypeSniffBytes = 512
	// fallbackDisplayName is the name an upload gets when sanitization leaves
	// nothing readable behind.
	fallbackDisplayName = "file"
	// agentFileBlobStore is the filestore backend v1 registers. The row carries it
	// so a later backend can be added without migrating existing files.
	agentFileBlobStore = "pg"
)

// contentTypesByExtension is the small explicit whitelist of the formats a quality
// agent's workspace actually holds. It is a display hint, never an authorization:
// the bytes are downloaded as an attachment, whatever the type says.
var contentTypesByExtension = map[string]string{
	".md":   "text/markdown",
	".csv":  "text/csv",
	".tsv":  "text/tab-separated-values",
	".txt":  "text/plain",
	".json": "application/json",
	".yml":  "text/yaml",
	".yaml": "text/yaml",
	".xml":  "application/xml",
	".sql":  "text/plain",
	".html": "text/html",
	".pdf":  "application/pdf",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".zip":  "application/zip",
}

// sanitizeDisplayName turns a model-supplied name or workspace basename into the
// name a person sees. It is a display value, never a path: the bytes live under
// the file row's blob key, so this only has to be readable and safe as a download
// filename.
func sanitizeDisplayName(name string) string {
	if index := strings.LastIndexAny(name, `/\`); index >= 0 {
		name = name[index+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) {
			return -1
		}
		return r
	}, name)
	stem, extension := splitDisplayNameExtension(name)
	stem = strings.Trim(stem, " .")
	extension = strings.Trim(extension, " .")
	if stem == "" {
		stem = fallbackDisplayName
	}
	if extension == "" {
		return truncateDisplayNameStem(stem, maxDisplayNameRunes)
	}
	limit := maxDisplayNameRunes - len([]rune(extension)) - 1
	if limit < 1 {
		// The extension alone fills the budget; drop it rather than deliver a name
		// that is all suffix.
		extension = ""
		limit = maxDisplayNameRunes
	}
	return truncateDisplayNameStem(stem, limit) + "." + extension
}

// splitDisplayNameExtension splits a display name at its last dot. A leading dot
// (a hidden file) and a trailing dot are not extensions.
func splitDisplayNameExtension(name string) (string, string) {
	index := strings.LastIndex(name, ".")
	if index <= 0 || index == len(name)-1 {
		return name, ""
	}
	return name[:index], name[index+1:]
}

// truncateDisplayNameStem cuts a display name at rune granularity. Unlike
// truncateRunes it adds no ellipsis: the ellipsis would be part of the filename.
func truncateDisplayNameStem(stem string, limit int) string {
	runes := []rune(stem)
	if len(runes) <= limit {
		return stem
	}
	return string(runes[:limit])
}

// deriveContentType picks the content type of an upload from its display name's
// extension, then the workspace path's, then the bytes themselves.
func deriveContentType(displayName, workspacePath string, data []byte) string {
	for _, candidate := range []string{displayName, workspacePath} {
		extension := strings.ToLower(path.Ext(candidate))
		if contentType, ok := contentTypesByExtension[extension]; ok {
			return contentType
		}
	}
	head := data
	if len(head) > maxContentTypeSniffBytes {
		head = head[:maxContentTypeSniffBytes]
	}
	return http.DetectContentType(head)
}

// qualityAgentFileResourceID reduces an address the model names a delivered file
// by — the full resource name the upload tool returned, or its bare id — to the
// id the store row carries.
func qualityAgentFileResourceID(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", errors.New("a file id is required")
	}
	if index := strings.LastIndex(address, common.QualityAgentFilePrefix); index >= 0 {
		address = strings.TrimPrefix(address[index+len(common.QualityAgentFilePrefix):], "/")
	}
	if address == "" || strings.Contains(address, "/") {
		return "", fmt.Errorf("%q is not the id of a quality agent file", address)
	}
	return address, nil
}

// deliverableFilesParameters is the shared schema of a delivery tool's files list.
// The hard ceiling is the store's, not the workspace setting: the setting can only
// lower the number the tool enforces at call time.
func deliverableFilesParameters(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"maxItems":    dataquality.MaxAgentFileMaxAttachments,
		"description": description,
	}
}

// uploadedFileResult is the model-visible result of one upload: the id to attach
// and the metadata the owner will see. It deliberately carries no bytes.
type uploadedFileResult struct {
	File        string `json:"file"`
	DisplayName string `json:"display_name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// uploadedFileResultOf renders the result of one stored file row.
func uploadedFileResultOf(session *store.QualityAgentSessionMessage, file *store.QualityAgentFile) uploadedFileResult {
	return uploadedFileResult{
		File:        common.FormatQualityAgentFile(session.WorkspaceID, file.ResourceID),
		DisplayName: file.DisplayName,
		ContentType: file.ContentType,
		SizeBytes:   file.SizeBytes,
	}
}
