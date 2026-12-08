import { describe, expect, it } from "vitest";
import {
  isKnownSpaRouteName,
  resolveSignInTarget,
  type SignInRoute,
  sanitizeRedirect,
  signInRouteFacts,
} from "@/lib/signInRedirect";

describe("sanitizeRedirect", () => {
  it("accepts a same-origin absolute path", () => {
    expect(sanitizeRedirect("/instances/3")).toBe("/instances/3");
  });

  it("keeps a query string", () => {
    expect(sanitizeRedirect("/openlineage/tasks/7?tab=events")).toBe(
      "/openlineage/tasks/7?tab=events"
    );
  });

  it.each([
    ["an absolute URL", "https://evil.example.com/"],
    ["a protocol-relative path", "//evil.example.com/"],
    ["a backslash smuggled past the prefix check", "/\\evil.example.com/"],
    // The URL parser strips these before parsing, so `/\t/evil.com` would
    // become the off-origin `//evil.com` at the point it is navigated to.
    ["a tab the URL parser would strip", "/\t/evil.example.com/"],
    ["a line feed the URL parser would strip", "/\n/evil.example.com/"],
    ["a carriage return the URL parser would strip", "/\r/evil.example.com/"],
    ["a NUL byte", "/\u0000/evil.example.com/"],
    ["a relative path", "instances"],
    ["an empty value", ""],
    ["nothing", undefined],
    ["nothing at all", null],
  ])("rejects %s", (_label, value) => {
    expect(sanitizeRedirect(value)).toBeUndefined();
  });
});

describe("isKnownSpaRouteName", () => {
  it("accepts a route the router matched", () => {
    expect(isKnownSpaRouteName("MetadataDetail")).toBe(true);
  });

  it.each([
    ["the catch-all", "NotFound"],
    ["a path no record matched", undefined],
    ["a symbol name", Symbol("route")],
  ])("rejects %s", (_label, name) => {
    expect(isKnownSpaRouteName(name)).toBe(false);
  });
});

describe("signInRouteFacts", () => {
  it("reads a route the session is needed for", () => {
    expect(
      signInRouteFacts({ name: "MetadataDetail", meta: { requiresAuth: true } })
    ).toEqual({ known: true, needsSession: true });
  });

  // The guard treats an undeclared flag as needing the session, so a redirect
  // has to agree: otherwise the two disagree about which pages are public.
  it("treats a route that never declared the flag as needing the session", () => {
    expect(signInRouteFacts({ name: "MetadataDetail", meta: {} })).toEqual({
      known: true,
      needsSession: true,
    });
  });

  it("recognises a page a signed-out visitor can open", () => {
    expect(
      signInRouteFacts({ name: "SharedReport", meta: { requiresAuth: false } })
    ).toEqual({ known: true, needsSession: false });
  });

  it("does not count the catch-all as a route", () => {
    expect(
      signInRouteFacts({ name: "NotFound", meta: { requiresAuth: false } })
    ).toEqual({ known: false, needsSession: false });
  });
});

describe("resolveSignInTarget", () => {
  const known = (routes: Record<string, SignInRoute>) => {
    return (path: string): SignInRoute =>
      routes[path] ?? { known: false, needsSession: true };
  };

  const appRoutes = known({
    "/settings/users": { known: true, needsSession: true },
    "/share/7fJt0Q-token": { known: true, needsSession: false },
    "/login": { known: true, needsSession: false },
  });

  it("falls back to home for a redirect the URL parser would reinterpret", () => {
    expect(resolveSignInTarget("/\t/evil.example.com/", appRoutes)).toEqual({
      kind: "home",
    });
  });

  it("falls back to home when there is no redirect", () => {
    expect(resolveSignInTarget(undefined, appRoutes)).toEqual({ kind: "home" });
    expect(resolveSignInTarget("https://evil.example.com/", appRoutes)).toEqual(
      { kind: "home" }
    );
  });

  it("navigates inside the app for a route the session is needed for", () => {
    expect(resolveSignInTarget("/settings/users", appRoutes)).toEqual({
      kind: "spa",
      path: "/settings/users",
    });
  });

  // The MCP client's browser sign-in: `/oauth/authorize` is served by the server,
  // and the router's catch-all would otherwise swallow it and show a 404.
  it("loads a path the router does not own from the server", () => {
    expect(
      resolveSignInTarget("/oauth/authorize?client_id=abc&state=xyz", appRoutes)
    ).toEqual({
      kind: "server",
      path: "/oauth/authorize?client_id=abc&state=xyz",
    });
  });

  // The reported bug: the public link renders the same read-only copy to a
  // signed-in reader, so honouring it looked like the sign-in did nothing.
  it("lands a public page's own link on the workspace default", () => {
    expect(resolveSignInTarget("/share/7fJt0Q-token", appRoutes)).toEqual({
      kind: "home",
    });
  });

  // A redirect naming the form itself would loop the guard's two branches.
  it("lands a redirect naming the login form on the workspace default", () => {
    expect(resolveSignInTarget("/login", appRoutes)).toEqual({ kind: "home" });
  });
});
