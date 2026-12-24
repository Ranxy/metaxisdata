/**
 * The OAuth scope the MCP endpoint requires. The server owns this string as
 * `oauth.MCPReadScope`; the consent page renders it, so the two must agree (the
 * drift test in mcpScope.test.ts reads the Go constant).
 */
export const MCP_READ_SCOPE = "metaxisdata.mcp.read";
