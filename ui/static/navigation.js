import { clusterURL } from "./router.js";

export const scopedURL = (path, clusterId) =>
  path + (clusterId ? `?cluster=${encodeURIComponent(clusterId)}` : "");

export function navigationSection(route) {
  if (route.kind === "instance") return "instances";
  if (route.kind === "definition") return "definitions";
  if (route.kind === "sdk-binding") return "sdk-access";
  if (route.kind === "group")
    return route.tab === "tool-gateway" ? "tool-gateways" : "groups";
  if (route.kind === "cluster")
    return (
      {
        instances: "instances",
        definitions: "definitions",
        "agent-groups": "groups",
      }[route.tab] || "clusters"
    );
  return route.kind;
}

export function navigationModel(route, user) {
  const active = navigationSection(route);
  const item = (section, path, title, symbol, scoped = false) => ({
    url: scoped ? scopedURL(path, route.clusterId) : path,
    title,
    symbol,
    active: active === section,
  });
  return {
    workspace: [
      item("overview", "/overview", "Overview", "overview"),
      item("instances", "/instances", "Agents", "agents", true),
      item("definitions", "/definitions", "Agent templates", "catalog", true),
      item("groups", "/agent-groups", "AgentGroups", "agentGroups", true),
    ],
    connections: [
      item("tool-gateways", "/tool-gateways", "Tool gateway", "gateway", true),
      item("sdk-access", "/sdk-access", "SDK access", "code"),
    ],
    platform: [
      item("clusters", "/clusters", "Clusters", "clusters"),
      item(
        "authentication",
        "/authentication",
        "Identity and sign-in",
        "identity",
      ),
      ...(user.platformAdmin
        ? [item("users", "/users", "User management", "users")]
        : []),
      item("settings", "/settings", "Platform information", "settings"),
    ],
  };
}

export function switchScope(route, clusterId) {
  const section = navigationSection(route);
  const collection = {
    groups: "/agent-groups",
    instances: "/instances",
    definitions: "/definitions",
    "tool-gateways": "/tool-gateways",
  }[section];
  if (collection) {
    const path = scopedURL(collection, clusterId);
    return section === "instances" && route.query.q
      ? `${path}${clusterId ? "&" : "?"}q=${encodeURIComponent(route.query.q)}`
      : path;
  }
  return clusterId ? clusterURL(clusterId) : "/overview";
}
