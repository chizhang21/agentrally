const dnsLabel = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/;
const dnsName =
  /^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$/;
export function clusterURL(cluster, tab = "overview") {
  return `/clusters/${encodeURIComponent(cluster)}${tab === "overview" ? "" : `/${tab}`}`;
}
export function groupURL(cluster, group, tab = "overview") {
  return `${clusterURL(cluster)}/agent-groups/${encodeURIComponent(group)}${tab === "overview" ? "" : `/${tab}`}`;
}
export function definitionURL(cluster, group, definition) {
  return `${groupURL(cluster, group)}/definitions/${encodeURIComponent(definition)}`;
}
export function instanceURL(cluster, group, instance) {
  return `${groupURL(cluster, group)}/instances/${encodeURIComponent(instance)}`;
}
export function parseRoute(value) {
  const url = new URL(value, "http://localhost");
  const path = url.pathname.replace(/\/$/, "") || "/overview";
  const parts = path.split("/").slice(1);
  const base = {
    kind: "unknown",
    path,
    query: Object.fromEntries(url.searchParams),
  };
  const collection = {
    "/agent-groups": "groups",
    "/instances": "instances",
    "/definitions": "definitions",
    "/tool-gateways": "tool-gateways",
  }[path];
  if (collection) {
    const clusterId = url.searchParams.get("cluster");
    if (
      clusterId !== null &&
      (!dnsLabel.test(clusterId) || clusterId.length > 63)
    )
      return base;
    return { ...base, kind: collection, ...(clusterId ? { clusterId } : {}) };
  }
  if (
    /^\/sdk-access\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(
      path,
    )
  )
    return { ...base, kind: "sdk-binding", bindingId: parts[1] };
  if (
    [
      "overview",
      "clusters",
      "settings",
      "login",
      "register",
      "users",
      "password",
      "authentication",
      "sdk-access",
    ].includes(parts[0]) &&
    parts.length === 1
  )
    return { ...base, kind: parts[0] };
  if (
    parts[0] !== "clusters" ||
    !dnsLabel.test(parts[1] || "") ||
    parts[1].length > 63
  )
    return base;
  const clusterId = parts[1];
  if (
    parts.length === 2 ||
    (parts.length === 3 &&
      [
        "capabilities",
        "events",
        "agent-groups",
        "definitions",
        "instances",
      ].includes(parts[2]))
  )
    return { ...base, kind: "cluster", clusterId, tab: parts[2] || "overview" };
  if (
    parts[2] !== "agent-groups" ||
    !dnsName.test(parts[3] || "") ||
    parts[3].length > 253
  )
    return base;
  const groupName = parts[3];
  if (
    parts.length === 4 ||
    (parts.length === 5 &&
      [
        "definitions",
        "instances",
        "secrets",
        "pvcs",
        "members",
        "tool-gateway",
      ].includes(parts[4]))
  )
    return {
      ...base,
      kind: "group",
      clusterId,
      groupName,
      tab: parts[4] || "overview",
    };
  if (
    parts.length === 6 &&
    ["instances", "definitions"].includes(parts[4]) &&
    dnsName.test(parts[5] || "") &&
    parts[5].length <= 253
  )
    return {
      ...base,
      kind: parts[4] === "definitions" ? "definition" : "instance",
      clusterId,
      groupName,
      instanceName: parts[5],
      ...(parts[4] === "definitions" ? { definitionName: parts[5] } : {}),
    };
  return base;
}
