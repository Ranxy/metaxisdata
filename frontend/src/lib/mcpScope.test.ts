import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { MCP_READ_SCOPE } from "./mcpScope";

const here = dirname(fileURLToPath(import.meta.url));

describe("MCP OAuth scope mirror", () => {
  it("matches the Go server's MCPReadScope constant", () => {
    const source = readFileSync(
      resolve(here, "../../../backend/api/oauth/resource.go"),
      "utf8"
    );
    const match = /const MCPReadScope = "([^"]+)"/.exec(source);
    expect(match?.[1]).toBeDefined();
    expect(MCP_READ_SCOPE).toBe(match?.[1]);
  });
});
