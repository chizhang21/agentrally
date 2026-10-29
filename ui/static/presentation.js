import { t } from "./i18n.js";
import { card, code, details, escape, link, notice, table } from "./widgets.js";
import { conditionState, instanceState } from "./agent-form.js";
import { clusterURL, groupURL, instanceURL } from "./router.js";
import { summarizeCluster } from "./inventory.js";

// Keep reader state across status updates, but never carry it to another route.
const rendered = new WeakMap();
export function updateContent(node, html, scope) {
  const previous = rendered.get(node);
  if (
    previous?.html === html &&
    previous.scope === scope &&
    previous.firstChild === node.firstChild
  )
    return;
  const preserve = previous?.scope === scope;
  const expanded = preserve
    ? new Map(
        [...node.querySelectorAll("details[id]")].map((item) => [
          item.id,
          item.open,
        ]),
      )
    : new Map();
  const scrolls = preserve
    ? [...node.querySelectorAll(".table-scroll, .tabs")].map(
        (item) => item.scrollLeft,
      )
    : [];
  const focused =
    preserve && node.contains(document.activeElement)
      ? document.activeElement.id
      : null;
  node.innerHTML = html;
  for (const item of node.querySelectorAll("details[id]"))
    if (expanded.has(item.id)) item.open = expanded.get(item.id);
  [...node.querySelectorAll(".table-scroll, .tabs")].forEach((item, index) => {
    item.scrollLeft = scrolls[index] || 0;
  });
  if (focused) document.getElementById(focused)?.focus({ preventScroll: true });
  rendered.set(node, { html, scope, firstChild: node.firstChild });
}

export const technicalDetails = (
  body,
  id = "technical-details",
  title = "Technical details",
) =>
  `<details id="${id}" class="detail-options"><summary>${escape(t(title))}</summary>${body}</details>`;
export const revisionLabel = (revision) =>
  revision
    ? `<code title="${escape(revision)}">${escape(revision.slice(0, 12))}</code>`
    : code();

export function resourceSummary(resource) {
  const conditions = (resource.status?.conditions || []).filter(
    (c) => c.observedGeneration === resource.metadata.generation,
  );
  const blocker =
    conditions.find((c) => c.type === "Ready" && c.status === "False") ||
    conditions.find(
      (c) =>
        c.status === "False" &&
        (c.type !== "Prepared" || resource.spec?.prewarming?.replicas > 0),
    );
  const latest = conditions
    .map((c) => c.lastTransitionTime)
    .filter(Boolean)
    .sort()
    .at(-1);
  return `<div class="resource-health">${blocker ? notice([blocker.reason, blocker.message].filter(Boolean).join(": "), conditionState(resource, "Suspended") === "True" ? "info" : "warn") : conditionState(resource) === "Unknown" ? notice(t("Waiting for Operator to observe the current configuration.")) : ""}${latest ? `<p class="muted">${escape(t("Last status change"))}: <time datetime="${escape(latest)}">${escape(new Date(latest).toLocaleString())}</time></p>` : ""}</div>`;
}

export function prewarmingSummary(definition) {
  if (!definition.spec.prewarming && !definition.status?.prewarming) return "";
  const observed = definition.status?.prewarming;
  const current =
    observed?.observedGeneration === definition.metadata.generation;
  return card(
    t("Prewarming"),
    details([
      [
        t("Requested warm Agents"),
        code(String(definition.spec.prewarming?.replicas ?? 0)),
      ],
      [
        t("Allocated warm capacity"),
        code(current ? String(observed.desiredReplicas) : undefined),
      ],
      [
        t("Ready warm Agents"),
        code(current ? String(observed.readyReplicas) : undefined),
      ],
    ]) +
      notice(
        t(
          "Prepared capacity is separate from template readiness. Warm Agents consume resources before assignment.",
        ),
      ),
  );
}

export function renderOverview(state) {
  const summary = summarizeCluster(state);
  const partial = !summary.agents.complete;
  const metric = (title, value, href) =>
    `<div class="metric"><span class="metric-label">${link(href, t(title))}</span><strong>${escape(value)}</strong></div>`;
  const prefix = partial ? "≥" : "";
  const attention = state.clusters
    .filter((c) => c.connectionState !== "Online")
    .map((c) => [
      link(clusterURL(c.id), c.name),
      escape(t("Cluster")),
      escape(c.reason || t("Unavailable")),
    ]);
  for (const issue of state.instanceIssues || []) {
    if (
      !issue.groupName &&
      state.clusters.some(
        (c) => c.id === issue.clusterId && c.connectionState !== "Online",
      )
    )
      continue;
    attention.push([
      link(
        issue.groupName
          ? groupURL(issue.clusterId, issue.groupName)
          : clusterURL(issue.clusterId),
        issue.groupName ||
          state.clusters.find((c) => c.id === issue.clusterId)?.name ||
          issue.clusterId,
      ),
      escape(t("Inventory")),
      escape(issue.message),
    ]);
  }
  for (const { resource, clusterId } of state.groups)
    if (
      conditionState(resource) !== "True" ||
      resource.metadata.deletionTimestamp
    )
      attention.push([
        link(
          groupURL(clusterId, resource.metadata.name),
          resource.metadata.name,
        ),
        escape(t("AgentGroup")),
        escape(
          t(resource.metadata.deletionTimestamp ? "Deleting" : "Not ready"),
        ),
      ]);
  for (const { resource, clusterId } of state.instances) {
    const status = instanceState(resource);
    if (["Running", "Suspended", "Not started"].includes(status)) continue;
    const condition = resource.status?.conditions?.find(
      (c) =>
        c.type === "Ready" &&
        c.observedGeneration === resource.metadata.generation,
    );
    attention.push([
      link(
        instanceURL(
          clusterId,
          resource.spec.agentGroupRef.name,
          resource.metadata.name,
        ),
        resource.metadata.name,
      ),
      escape(t("Agent")),
      escape(
        [t(status), condition?.message || condition?.reason]
          .filter(Boolean)
          .join(" · "),
      ),
    ]);
  }
  return (
    `<div class="metrics overview-metrics">${metric("AgentGroups", `${prefix}${summary.groups.total}`, "/agent-groups")}${metric("Agents", `${prefix}${summary.agents.total}`, "/instances")}${metric("Ready Agents", `${prefix}${summary.agents.states.ready}`, "/instances?status=Running")}${metric("Suspended", partial ? "—" : summary.agents.states.suspended, "/instances?status=Suspended")}</div>` +
    (partial
      ? notice(
          t(
            "Partial inventory. Counts include only resources that could be read.",
          ),
          "warn",
        )
      : "") +
    card(
      t("Needs attention"),
      attention.length
        ? table(["Name", "Resource", "Status"], attention)
        : notice(t("No issues in the current observations.")),
    )
  );
}
