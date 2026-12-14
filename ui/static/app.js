import { t, getLanguage, setLanguage, localizeShell } from "./i18n.js";
import { ConsoleAuth } from "./auth.js";
import { AgentRallyClient } from "./client.js";
import {
  escape,
  icon,
  link,
  card,
  details,
  code,
  notice,
  empty,
  tabs,
  table,
} from "./widgets.js";
import {
  clusterURL,
  groupURL,
  instanceURL,
  definitionURL,
  parseRoute,
} from "./router.js";
import {
  instanceSpec,
  definitionSpec,
  instanceState,
  replacement,
  conditionState,
  groupSpec,
  upgradeSpec,
} from "./agent-form.js";
import { createSecret } from "./secret-dialog.js";
import {
  updateContent,
  technicalDetails,
  revisionLabel,
  resourceSummary,
  prewarmingSummary,
  renderOverview,
} from "./presentation.js";
import {
  DefinitionSettingsEditor,
  InstanceSettingsEditor,
  GroupSettingsEditor,
} from "./settings-editor.js";
import { loadGroups, loadInstances, summarizeCluster } from "./inventory.js";
import { renderDiscoveryEvents } from "./discovery-events.js";
import { renderToolGateway, toolGatewayAction } from "./tool-gateway.js";
import {
  navigationModel,
  navigationSection,
  scopedURL,
  switchScope,
} from "./navigation.js";
import {
  renderAuthentication,
  renderToolDirectory,
  renderPlatformInformation,
} from "./integrations.js";
import { renderSDKAccess, sdkAction } from "./sdk-access.js";
import {
  renderDefinitionStorage,
  renderInstanceStorage,
  storageClassName,
} from "./storage.js";

const $ = (id) => document.getElementById(id);
const api = new AgentRallyClient();
let route = parseRoute(location.href);
let state = {
  clusters: [],
  groups: [],
  instances: [],
  definitions: [],
  references: [],
};
let requestAbort,
  generation = 0,
  navigationEpoch = 0,
  onSave,
  settingsEditor,
  loading = false;
let pageActions = "",
  lastRefresh = 0,
  refreshFailures = 0,
  bootstrapAt = 0;
let pendingPath = ["login", "register"].includes(route.kind)
  ? "/overview"
  : location.pathname + location.search;
const auth = new ConsoleAuth(api, async (signedIn) => {
  requestAbort?.abort();
  state = {
    clusters: [],
    groups: [],
    instances: [],
    definitions: [],
    references: [],
  };
  bootstrapAt = 0;
  await navigate(signedIn ? pendingPath : "/login", true);
});
const field = (name, title, value = "", extra = "") =>
  `<label for="field-${name}">${escape(t(title))}</label><input id="field-${name}" name="${name}" value="${escape(value)}" ${extra}>`;
const option = (value, title, selected = false) =>
  `<option value="${escape(value)}" ${selected ? "selected" : ""}>${escape(title)}</option>`;
const select = (name, title, options) =>
  `<label for="field-${name}">${escape(t(title))}</label><select id="field-${name}" name="${name}">${options}</select>`;
const button = (action, title, name = "") =>
  `<button type="button" class="${action.startsWith("delete-") ? "danger" : action.startsWith("create-") || action === "resume" ? "primary" : ""}" data-action="${action}" data-name="${escape(name)}">${escape(t(title))}</button>`;
const moreActions = (html) =>
  `<details id="more-actions" class="action-menu"><summary>${escape(t("More actions"))}</summary><div>${html}</div></details>`;
const settingsTabs = () =>
  tabs(
    [
      ["settings", "/settings", t("Installation")],
      ["authentication", "/authentication", t("Identity and sign-in")],
      ...(auth.session.user.platformAdmin
        ? [["users", "/users", t("User management")]]
        : []),
    ],
    route.kind,
  );
const navigationLink = (url, title, symbol, active) =>
  `<a href="${escape(url)}" data-link class="nav-link${active ? " active" : ""}" title="${escape(t(title))}" aria-label="${escape(t(title))}"${active ? ' aria-current="page"' : ""}>${icon(symbol)}<span>${escape(t(title))}</span></a>`;
const json = (value) =>
  `<pre class="native-json"><code>${escape(JSON.stringify(value, null, 2))}</code></pre>`;
function ready(resource) {
  const value = conditionState(resource);
  return `<span class="status ${value === "True" ? "good" : value === "False" ? "warn" : "neutral"}">${escape(t(value === "True" ? "Ready" : value === "False" ? "Not ready" : "Unknown"))}</span>`;
}
function applicationLink(value) {
  try {
    const url = new URL(value);
    if (
      ["http:", "https:"].includes(url.protocol) &&
      !url.username &&
      !url.password
    )
      return `<a href="${escape(url.href)}" target="_blank" rel="noopener noreferrer">${escape(t("Open application"))} ${icon("external")}</a>`;
  } catch {
    /* Show no link for an invalid application endpoint. */
  }
  return code();
}
function conditions(resource) {
  return table(
    ["Condition", "Status", "Reason", "Message"],
    (resource.status?.conditions || []).map((item) => {
      const current = item.observedGeneration === resource.metadata.generation;
      return [
        code(item.type),
        escape(conditionState(resource, item.type)) +
          (current
            ? ""
            : `<span class="subtext">${escape(t("Observed generation {observed} / current {current}", { observed: item.observedGeneration ?? "—", current: resource.metadata.generation ?? "—" }))}</span>`),
        escape(item.reason),
        escape(item.message),
      ];
    }),
  );
}
function problem(error) {
  $("alert").textContent = error.message || String(error);
  $("alert").hidden = false;
}
function toast(message) {
  $("toast").textContent = t(message);
  $("toast").hidden = false;
  setTimeout(() => {
    $("toast").hidden = true;
  }, 5000);
}
function renderShell() {
  document.body.classList.remove("signed-out");
  $("global-search").hidden = navigationSection(route) !== "instances";
  const navigation = navigationModel(route, auth.session.user, state.platform);
  $("cluster-switcher").closest(".agentGroup-context").hidden = [
    "authentication",
    "sdk-access",
    "sdk-binding",
    "users",
    "settings",
  ].includes(route.kind);
  for (const [id, entries] of [
    ["platform-nav", navigation.workspace],
    ["admin-nav", navigation.platform],
  ])
    updateContent(
      $(id),
      entries
        .map((entry) =>
          navigationLink(entry.url, entry.title, entry.symbol, entry.active),
        )
        .join(""),
      "navigation",
    );
  updateContent(
    $("cluster-switcher"),
    option("", t("All clusters")) +
      state.clusters
        .map((cluster) =>
          option(cluster.id, cluster.name, cluster.id === route.clusterId),
        )
        .join(""),
    "scope",
  );
  const collectionTitle = {
    instances: "Agents",
    definitions: "Agent templates",
    "tool-gateways": "Tool gateway",
  }[route.kind];
  const trail = collectionTitle
    ? [[t(collectionTitle), route.path]]
    : route.clusterId || route.kind === "clusters"
      ? [[t("Clusters"), "/clusters"]]
      : [
          [
            t(
              {
                overview: "Overview",
                groups: "AgentGroups",
                users: "User management",
                settings: "Settings",
                authentication: "Identity and sign-in",
                "sdk-access": "SDK access",
                "sdk-binding": "SDK access",
                password: "Change password",
              }[route.kind] || "Overview",
            ),
            route.path,
          ],
        ];
  if (route.clusterId && !collectionTitle)
    trail.push([
      state.clusters.find((c) => c.id === route.clusterId)?.name ||
        route.clusterId,
      clusterURL(route.clusterId),
    ]);
  if (route.groupName)
    trail.push([route.groupName, groupURL(route.clusterId, route.groupName)]);
  if (route.instanceName) trail.push([route.instanceName, route.path]);
  $("breadcrumbs").innerHTML = trail
    .map(([title, url]) => link(url, title))
    .join(" / ");
  pageActions = button("refresh", "Refresh");
  $("data-warning").hidden = true;
  $("content").setAttribute("aria-busy", "false");
}
function groupTable(groups, allClusters = false) {
  return table(
    ["AgentGroup", ...(allClusters ? ["Cluster"] : []), "Status", "Role"],
    groups.map((view) => {
      const object = view.resource;
      const clusterId = view.clusterId || route.clusterId;
      return [
        link(groupURL(clusterId, object.metadata.name), object.metadata.name),
        ...(allClusters
          ? [
              link(
                clusterURL(clusterId),
                state.clusters.find((cluster) => cluster.id === clusterId)
                  ?.name || clusterId,
              ),
            ]
          : []),
        ready(object),
        escape(view.role),
      ];
    }),
  );
}
function instanceTable(views, allClusters = false) {
  const q = (route.query.q || "").trim().toLowerCase();
  const matches = views.filter(
    ({ resource, clusterId = route.clusterId }) =>
      (!route.query.status || instanceState(resource) === route.query.status) &&
      (!route.query.group ||
        `${clusterId}/${resource.spec.agentGroupRef?.name}` ===
          route.query.group) &&
      (!q ||
        `${resource.metadata.name} ${resource.spec.agentGroupRef?.name || ""} ${resource.spec.definitionRef?.name || ""}`
          .toLowerCase()
          .includes(q)),
  );
  if ((q || route.query.status || route.query.group) && !matches.length)
    return empty(
      t("No matching AgentInstances"),
      t("Search by Agent, Agent Group or template name."),
      button("clear-search", "Clear search"),
    );
  return table(
    [
      "Name",
      ...(allClusters ? ["Cluster"] : []),
      "AgentGroup",
      "AgentDefinition",
      "Status",
    ],
    matches.map(({ resource, clusterId = route.clusterId }) => {
      const groupName = resource.spec.agentGroupRef?.name || route.groupName;
      return [
        groupName
          ? link(
              instanceURL(clusterId, groupName, resource.metadata.name),
              resource.metadata.name,
            )
          : code(resource.metadata.name),
        ...(allClusters
          ? [
              link(
                clusterURL(clusterId),
                state.clusters.find((c) => c.id === clusterId)?.name ||
                  clusterId,
              ),
            ]
          : []),
        groupName ? link(groupURL(clusterId, groupName), groupName) : code(),
        link(
          definitionURL(
            clusterId,
            groupName,
            resource.spec.definitionRef?.name,
          ),
          resource.spec.definitionRef?.name || "—",
        ),
        escape(t(instanceState(resource))),
      ];
    }),
  );
}
function instanceFilters(views) {
  const groups = [
    ...new Set(
      views.map(
        ({ resource, clusterId = route.clusterId }) =>
          `${clusterId}/${resource.spec.agentGroupRef?.name}`,
      ),
    ),
  ].sort();
  return `<div class="inventory-filters"><label for="agent-status-filter">${escape(t("Status"))}</label><select id="agent-status-filter" data-filter="status">${option("", t("All statuses"))}${["Running", "Starting", "Not ready", "Not started", "Suspended", "Suspending", "Resuming", "Expired", "Deleting"].map((status) => option(status, t(status), route.query.status === status)).join("")}</select>${!route.groupName ? `<label for="agent-group-filter">${escape(t("AgentGroup"))}</label><select id="agent-group-filter" data-filter="group">${option("", t("All groups"))}${groups.map((group) => option(group, group, route.query.group === group)).join("")}</select>` : ""}</div>`;
}
function definitionTable(views = [], allClusters = false) {
  return card(
    t("AgentDefinitions"),
    table(
      [
        "Name",
        ...(allClusters ? ["Cluster"] : []),
        "AgentGroup",
        "Image / template",
        "Published revision",
        "Status",
      ],
      views.map(({ resource, clusterId = route.clusterId }) => [
        link(
          definitionURL(
            clusterId,
            resource.spec.agentGroupRef?.name || route.groupName,
            resource.metadata.name,
          ),
          resource.metadata.name,
        ),
        ...(allClusters
          ? [
              link(
                clusterURL(clusterId),
                state.clusters.find((c) => c.id === clusterId)?.name ||
                  clusterId,
              ),
            ]
          : []),
        link(
          groupURL(
            clusterId,
            resource.spec.agentGroupRef?.name || route.groupName,
          ),
          resource.spec.agentGroupRef?.name || route.groupName,
        ),
        code(resource.spec.container?.image || resource.spec.templateRef?.name),
        revisionLabel(resource.status?.currentRevision),
        ready(resource),
      ]),
    ),
    "",
    "definitions-card",
  );
}
function inventoryWarnings(issues = []) {
  return issues
    .map(({ clusterId, groupName, message }) =>
      notice(
        t("Unable to load {scope}: {message}", {
          scope: [
            state.clusters.find((cluster) => cluster.id === clusterId)?.name ||
              clusterId,
            groupName,
          ]
            .filter(Boolean)
            .join(" / "),
          message,
        }),
        "warn",
      ),
    )
    .join("");
}
function clusterInstances() {
  return (
    inventoryWarnings(state.instanceIssues) +
    card(
      t("Agents"),
      state.instanceIssues?.length && !state.instances.length
        ? notice(
            t(
              "Agent inventory is unavailable. Check the AgentGroup messages above.",
            ),
            "warn",
          )
        : instanceFilters(state.instances) + instanceTable(state.instances),
      "",
      "instances-card",
    )
  );
}
function clusterOverview() {
  const cluster = state.clusters.find((item) => item.id === route.clusterId);
  const summary = summarizeCluster(state);
  const count = (value, complete) =>
    complete ? String(value) : value ? `≥${value}` : "—";
  const metric = (name, label, value, note, url) => {
    const content = `<span class="metric-label">${escape(t(label))}${url ? icon("arrow") : ""}</span><strong>${escape(value)}</strong><span class="metric-note">${escape(note)}</span>`;
    return url
      ? `<a href="${escape(url)}" data-link class="metric" data-summary-metric="${name}">${content}</a>`
      : `<div class="metric" data-summary-metric="${name}">${content}</div>`;
  };
  const agentsURL = clusterURL(route.clusterId, "instances");
  const partial = t("Partial inventory");
  const metrics = `<div class="metrics cluster-metrics">${
    metric(
      "groups",
      "AgentGroups",
      count(summary.groups.total, summary.groups.complete),
      summary.groups.complete
        ? t("{count} ready", { count: summary.groups.ready })
        : partial,
      clusterURL(route.clusterId, "agent-groups"),
    ) +
    metric(
      "agents",
      "Agents",
      count(summary.agents.total, summary.agents.complete),
      t("Visible to your account"),
      agentsURL,
    ) +
    metric(
      "ready",
      "Ready Agents",
      count(summary.agents.states.ready, summary.agents.complete),
      t("Current readiness"),
    ) +
    metric(
      "suspended",
      "Suspended",
      count(summary.agents.states.suspended, summary.agents.complete),
      t("Confirmed suspension"),
    )
  }</div>`;
  const states = [
    ["ready", "Ready"],
    ["notReady", "Not ready"],
    ["unknown", "Unknown"],
    ["suspended", "Suspended"],
    ["deleting", "Deleting"],
  ];
  const breakdown = summary.agents.total
    ? `<div class="state-breakdown">${states.map(([key, label]) => `<div class="state-row state-${key}"><span>${escape(t(label))}</span><progress max="${summary.agents.total}" value="${summary.agents.states[key]}" aria-label="${escape(t(label))}"></progress><strong>${escape(count(summary.agents.states[key], summary.agents.complete))}</strong></div>`).join("")}</div><p class="summary-note">${escape(t("Suspended and deleting Agents are counted separately. Other Agents use their current readiness."))}</p>`
    : `<p class="summary-note">${escape(t(summary.agents.complete ? "No Agents to summarize yet." : "Agent inventory is unavailable."))}</p>`;
  const connection = cluster?.connectionState || "Unknown";
  const connectionTone =
    connection === "Online"
      ? "good"
      : connection === "Unavailable"
        ? "warn"
        : "neutral";
  return (
    inventoryWarnings(state.instanceIssues || state.groupIssues) +
    `<div class="cluster-overview">${metrics}<div class="dashboard-grid">${
      card(
        t("Cluster connection"),
        details([
          [
            t("Connection"),
            `<span class="status ${connectionTone}"><span class="status-dot"></span>${escape(t(connection))}</span>`,
          ],
          [t("Cluster ID"), code(route.clusterId)],
          [
            t("Inventory coverage"),
            escape(
              t(
                summary.agents.complete
                  ? "Complete visible inventory"
                  : "Partial inventory",
              ),
            ),
          ],
        ]) +
          `<div class="card-body"><p class="summary-note">${escape(t("Connection status reflects the Operator Connector."))}</p>${cluster?.reason ? notice(t(cluster.reason), "warn") : ""}</div>`,
        link(
          clusterURL(route.clusterId, "capabilities"),
          t("View capabilities"),
        ),
      ) +
      card(
        t("Operating summary"),
        `<div class="card-body">${breakdown}${!summary.agents.complete ? `<p class="summary-note">${escape(t("Counts cover loaded resources; some resources could not be read."))}</p>` : ""}</div>`,
        link(agentsURL, t("View Agents")),
      )
    }</div></div>`
  );
}
function render() {
  renderShell();
  let title = t("Overview"),
    description = "",
    body = "";
  if (route.kind === "groups") {
    title = t("AgentGroups");
    description = t("AgentGroups you can access across configured clusters.");
    if (state.clusters.length)
      pageActions += button("create-group", "Create AgentGroup");
    body =
      inventoryWarnings(state.groupIssues) +
      card(
        t("AgentGroups"),
        groupTable(state.groups, true),
        "",
        "agent-groups-card",
      );
  } else if (route.kind === "instances") {
    title = t("Agents");
    description = t(
      "Visible Agents across your selected clusters and AgentGroups.",
    );
    pageActions += button("create-instance", "Create AgentInstance");
    body =
      inventoryWarnings(state.instanceIssues) +
      card(
        title,
        instanceFilters(state.instances) +
          (state.instances.length
            ? instanceTable(state.instances, true)
            : empty(
                t("No Agents yet"),
                t("Create an Agent from a template in an Agent Group."),
                button("create-instance", "Create AgentInstance"),
              )),
        "",
        "instances-card",
      );
  } else if (route.kind === "definitions") {
    title = t("Agent templates");
    description = t("Reusable application settings for your Agents.");
    pageActions += button("create-definition", "Create AgentDefinition");
    body =
      inventoryWarnings(state.groupIssues) +
      (state.definitions.length
        ? definitionTable(state.definitions, true)
        : empty(
            t("No templates yet"),
            t("Create a template, then launch Agents from it."),
            button("create-definition", "Create AgentDefinition"),
          ));
  } else if (route.kind === "tool-gateways") {
    title = t("Tool gateway");
    description = t("Manage MCP tool access within each AgentGroup.");
    body =
      inventoryWarnings(state.groupIssues) +
      renderToolDirectory(state.platform, state.groups, state.clusters);
  } else if (route.kind === "authentication") {
    title = t("Identity and sign-in");
    body =
      settingsTabs() +
      renderAuthentication(
        state.authentication,
        auth.session.user.platformAdmin,
      );
  } else if (["sdk-access", "sdk-binding"].includes(route.kind)) {
    title = t("SDK access");
    description = t("E2B-compatible SDK bindings and calling keys.");
    body = renderSDKAccess(state, route, auth.session.user);
  } else if (route.kind === "overview") {
    title = t("Overview");
    description = t("Current health and resources that need attention.");
    pageActions += button("create-instance", "Create AgentInstance");
    body = renderOverview(state);
  } else if (route.kind === "clusters") {
    title = t("Clusters");
    description = t(
      "Select a cluster to manage its AgentGroups and AgentInstances.",
    );
    body += card(
      t("Configured clusters"),
      table(
        ["Name", "Connection", "Message"],
        state.clusters.map((cluster) => [
          link(clusterURL(cluster.id), cluster.name),
          escape(t(cluster.connectionState)),
          escape(t(cluster.reason || "")),
        ]),
      ),
    );
    if (!state.clusters.length)
      body += notice(
        t("Ask an administrator to configure cluster connections."),
      );
  } else if (route.kind === "cluster") {
    title =
      state.clusters.find((c) => c.id === route.clusterId)?.name ||
      route.clusterId;
    body = tabs(
      [
        "overview",
        "agent-groups",
        "definitions",
        "instances",
        "capabilities",
        "events",
      ].map((tab) => [
        tab,
        clusterURL(route.clusterId, tab),
        t(
          {
            overview: "Overview",
            "agent-groups": "AgentGroups",
            instances: "AgentInstances",
            definitions: "AgentDefinitions",
            capabilities: "Capabilities",
            events: "Events",
          }[tab],
        ),
      ]),
      route.tab,
    );
    if (route.tab === "capabilities") {
      description = t(
        "Observed cluster configuration; execution and network enforcement are not verified.",
      );
      for (const report of state.capabilities || []) {
        const status = report.status || {};
        body += card(
          t("RuntimeClasses"),
          table(
            ["Name", "Family", "Status", "Eligible nodes"],
            (status.runtimes || []).map((item) => [
              code(item.name),
              escape(item.family),
              escape(item.status),
              escape(item.eligibleNodes),
            ]),
          ),
        );
        body += card(
          t("StorageClasses"),
          table(
            ["Name", "Provisioner", "Type", "Status"],
            (status.storageClasses || []).map((item) => [
              code(item.name),
              code(item.provisioner),
              escape(item.type),
              escape(item.status),
            ]),
          ),
        );
      }
      if (!state.capabilities?.length)
        body += notice(
          t("No ClusterCapabilities resource has been published."),
        );
    } else if (route.tab === "events") {
      description = t(
        "Recent discovery status changes reported by the cluster.",
      );
      body += renderDiscoveryEvents(state.capabilities);
    } else if (route.tab === "overview") {
      description = t(
        "Resource summary for this cluster. Counts include resources visible to your account.",
      );
      body += clusterOverview();
      if (auth.session.user.platformAdmin && state.connectorTokens) {
        body += card(
          t("Connector credentials"),
          table(
            ["Name", "Token prefix", "Status", "Actions"],
            state.connectorTokens.map((item) => [
              escape(item.name),
              code(item.prefix),
              escape(t(item.revokedAt ? "Revoked" : "Active")),
              item.revokedAt
                ? ""
                : button("revoke-connector-token", "Revoke", item.id),
            ]),
          ) +
            notice(
              t(
                "Enroll a new installation or revoke its active runtime credential before replacing it.",
              ),
            ),
          state.connectorTokens.some((item) => !item.revokedAt)
            ? button("issue-connector-token", "Issue connector token")
            : button("enroll-connector", "Enroll Connector"),
        );
      }
    } else {
      if (route.tab === "agent-groups") {
        if (!state.groupIssues?.length)
          pageActions += button("create-group", "Create AgentGroup");
        body +=
          inventoryWarnings(state.groupIssues) +
          card(
            t("AgentGroups"),
            groupTable(state.groups),
            "",
            "agent-groups-card",
          );
      }
      if (route.tab === "instances") body += clusterInstances();
      if (route.tab === "definitions")
        body += definitionTable(state.definitions);
    }
  } else if (route.kind === "group") {
    const group = state.group.resource;
    title = group.metadata.name;
    description = t(
      "Shared templates, access and resource limits for your Agents.",
    );
    body = tabs(
      [
        "overview",
        "definitions",
        "instances",
        "secrets",
        "pvcs",
        "members",
        "tool-gateway",
      ]
        .filter(
          (tab) =>
            tab !== "tool-gateway" || state.platform?.toolGateway?.enabled,
        )
        .map((tab) => [
          tab,
          groupURL(route.clusterId, route.groupName, tab),
          t(
            {
              overview: "Overview",
              instances: "AgentInstances",
              definitions: "AgentDefinitions",
              secrets: "Secrets",
              pvcs: "Persistent volume claims",
              members: "Members",
              "tool-gateway": "Tool gateway",
            }[tab],
          ),
        ]),
      route.tab,
    );
    if (route.tab === "tool-gateway")
      body += renderToolGateway(
        state.gateway,
        state.group.role,
        state.gatewayKeys,
        state.gatewayMetrics,
        state.gatewayMetricsError,
        [
          auth.session.user,
          ...(state.members || []).map((member) => member.user),
        ],
      );
    if (route.tab === "overview")
      body += card(
        t("AgentGroup"),
        details([
          [t("Name"), code(group.metadata.name)],
          [
            t("Cluster"),
            link(
              clusterURL(route.clusterId),
              state.clusters.find((cluster) => cluster.id === route.clusterId)
                ?.name || route.clusterId,
            ),
          ],
          [t("Status"), ready(group)],
          [t("Role"), escape(state.group.role)],
          [
            t("Agents"),
            state.instanceError
              ? code()
              : link(
                  groupURL(route.clusterId, route.groupName, "instances"),
                  String(state.instances.length),
                ),
          ],
          [
            t("Maximum AgentInstances"),
            code(
              group.spec.quota?.hard?.["count/agentinstances.arally.io"] ===
                undefined
                ? undefined
                : String(
                    group.spec.quota.hard["count/agentinstances.arally.io"],
                  ),
            ),
          ],
          [t("Pod security"), code(group.spec.podSecurity || "Restricted")],
          [
            t("Retained workspaces"),
            escape(
              t(
                group.spec.persistentWorkspaces
                  ? "Enabled at creation"
                  : "Disabled",
              ),
            ),
          ],
          [
            t("Warm capacity per pool"),
            code(String(group.spec.prewarming?.replicas ?? 0)),
          ],
          [
            t("Total warm capacity limit"),
            code(
              group.spec.prewarming?.maxTotalReplicas === undefined
                ? undefined
                : String(group.spec.prewarming.maxTotalReplicas),
            ),
          ],
        ]),
        "",
        "group-summary",
      );
    if (["overview", "instances"].includes(route.tab)) {
      if (!group.metadata.deletionTimestamp && conditionState(group) === "True")
        pageActions += button("create-instance", "Create AgentInstance");
      if (route.tab === "instances")
        body += state.instanceError
          ? notice(state.instanceError, "warn")
          : card(
              t("AgentInstances"),
              instanceFilters(state.instances) + instanceTable(state.instances),
              "",
              "instances-card",
            );
    }
    if (route.tab === "definitions") {
      if (!group.metadata.deletionTimestamp)
        pageActions += button("create-definition", "Create AgentDefinition");
      body += definitionTable(state.definitions);
    }
    if (route.tab === "overview") {
      if (state.group.role === "Owner")
        pageActions +=
          button("edit-group", "Edit group policy") +
          moreActions(button("delete-group", "Delete AgentGroup"));
      body +=
        resourceSummary(group) +
        technicalDetails(
          details([
            [
              t("Namespace"),
              code(group.status?.namespace || group.spec.namespace),
            ],
          ]) +
            card(t("Group conditions"), conditions(group)) +
            card(t("Native group spec"), json(group.spec)),
        );
    } else if (["secrets", "pvcs"].includes(route.tab)) {
      if (
        route.tab === "secrets" &&
        !group.metadata.deletionTimestamp &&
        conditionState(group) === "True"
      )
        pageActions +=
          button("create-secret", "Create Secret") +
          button("create-registry-secret", "Create registry Secret");
      body += notice(
        t(
          route.tab === "secrets"
            ? "Create a Secret here or through Kubernetes. Existing Secret values and key names are never read back; enter the key name when configuring a reference."
            : "These resources are managed through Kubernetes or GitOps. Select existing references when creating an AgentInstance.",
        ),
      );
      body += card(
        t(route.tab === "secrets" ? "Secrets" : "Persistent volume claims"),
        table(
          route.tab === "secrets"
            ? ["Name", "Details", "Actions"]
            : [
                "Name",
                "PVC status",
                "Requested capacity",
                "Provisioned capacity",
                "StorageClass",
                "PVC access mode",
              ],
          state.references.map((item) => [
            code(item.name),
            ...(route.tab === "secrets"
              ? [
                  escape(
                    t(
                      item.managed
                        ? "Managed by AgentRally"
                        : "External Secret",
                    ),
                  ),
                  state.group.role === "Owner" &&
                  item.managed &&
                  !item.deleting &&
                  !group.metadata.deletionTimestamp
                    ? button("delete-secret", "Delete Secret", item.name)
                    : "",
                ]
              : [
                  escape(
                    item.deleting
                      ? t("Deleting")
                      : item.status?.phase || t("Unknown"),
                  ),
                  code(item.spec?.resources?.requests?.storage),
                  code(item.status?.capacity?.storage),
                  code(storageClassName(item.spec)),
                  code(item.spec?.accessModes?.join(", ")),
                ]),
          ]),
        ),
      );
    } else if (route.tab === "members") {
      if (state.group.role === "Owner")
        pageActions += button("add-member", "Add member");
      body += card(
        t("Members"),
        table(
          ["Username", "Role", "Actions"],
          (state.members || []).map((item) => [
            escape(item.user.username),
            escape(item.role),
            state.group.role === "Owner"
              ? button("edit-member", "Change role", item.user.username) +
                button("delete-member", "Remove", item.user.username)
              : "",
          ]),
        ),
      );
    }
  } else if (route.kind === "definition") {
    const definition = state.definition.resource;
    title = definition.metadata.name;
    description = t("AgentGroup: {name}", { name: route.groupName });
    if (!definition.metadata.deletionTimestamp)
      pageActions +=
        button("edit-definition", "Edit AgentDefinition") +
        button("create-instance", "Create AgentInstance") +
        moreActions(button("delete-definition", "Delete AgentDefinition"));
    body =
      card(
        t("AgentDefinition"),
        details([
          [
            t("AgentGroup"),
            link(groupURL(route.clusterId, route.groupName), route.groupName),
          ],
          [t("Status"), ready(definition)],
          [
            t("Image / template"),
            code(
              definition.spec.container?.image ||
                definition.spec.templateRef?.name,
            ),
          ],
          [
            t("Published revision"),
            revisionLabel(definition.status?.currentRevision),
          ],
          [t("Model"), code(definition.spec.modelProvider?.model)],
        ]),
      ) +
      resourceSummary(definition) +
      prewarmingSummary(definition) +
      notice(
        t(
          "Template updates publish a new revision. Existing Agents keep their accepted revision until an explicit upgrade.",
        ),
      ) +
      renderDefinitionStorage(definition) +
      technicalDetails(
        details([
          [t("Published revision"), code(definition.status?.currentRevision)],
          [t("Invocation protocol"), code(definition.spec.invocationProtocol)],
        ]) + card(t("Conditions"), conditions(definition)),
      );
  } else if (route.kind === "instance") {
    const instance = state.instance.resource;
    title = instance.metadata.name;
    description = t("AgentGroup: {name}", { name: route.groupName });
    if (!instance.metadata.deletionTimestamp) {
      pageActions += button("edit-instance", "Edit AgentInstance");
      if (conditionState(instance, "Expired") !== "True") {
        const suspended = instance.spec.operatingMode === "Suspended";
        const unallocated = !instance.status?.sandboxName;
        pageActions += button(
          suspended ? "resume" : "suspend",
          suspended ? (unallocated ? "Start" : "Resume") : "Suspend",
        );
      }
      const current = state.definitions?.find(
        (view) =>
          view.resource.metadata.name === instance.spec.definitionRef?.name,
      )?.resource;
      const canUpgrade =
        !instance.spec.workspace?.persistence &&
        conditionState(instance, "Expired") !== "True" &&
        instance.status?.definition &&
        conditionState(current || {}) === "True" &&
        current?.status?.currentRevision !==
          instance.status.definition.revision;
      pageActions += moreActions(
        (instance.status?.sandboxName &&
        conditionState(instance, "Expired") !== "True"
          ? button("restart", "Restart")
          : "") +
          (canUpgrade ? button("upgrade", "Upgrade template") : "") +
          button("delete-instance", "Delete AgentInstance"),
      );
    }
    const definition = state.definitions?.find(
      (x) => x.resource.metadata.name === instance.spec.definitionRef?.name,
    )?.resource;
    body =
      card(
        t("AgentInstance"),
        details([
          [
            t("AgentGroup"),
            link(groupURL(route.clusterId, route.groupName), route.groupName),
          ],
          [
            t("AgentDefinition"),
            link(
              definitionURL(
                route.clusterId,
                route.groupName,
                instance.spec.definitionRef?.name,
              ),
              instance.spec.definitionRef?.name,
            ),
          ],
          [t("Status"), escape(t(instanceState(instance)))],
          [
            t("Accepted revision"),
            revisionLabel(instance.status?.definition?.revision),
          ],
          ...(instance.status?.interaction?.url
            ? [
                [
                  t("Application"),
                  applicationLink(instance.status.interaction.url),
                ],
              ]
            : []),
        ]),
      ) +
      resourceSummary(instance) +
      (!instance.spec.workspace?.persistence &&
      definition?.status?.currentRevision &&
      instance.status?.definition?.revision &&
      definition.status.currentRevision !== instance.status.definition.revision
        ? notice(
            t(
              "A newer template revision is available. Use Upgrade template to apply it.",
            ),
          )
        : "") +
      renderInstanceStorage(instance, definition, {
        pvcs: state.pvcs,
        error: state.storageError,
      }) +
      `<details id="configuration-revisions" class="detail-options"><summary>${escape(t("Configuration revisions"))}</summary>${details(
        [
          [
            t("Selected revision"),
            code(instance.spec.revision || t("Latest on allocation")),
          ],
          [t("Accepted revision"), code(instance.status?.definition?.revision)],
          [t("Desired revision"), code(instance.status?.desiredRevision)],
          [t("Applied revision"), code(instance.status?.appliedRevision)],
          [t("Resource version"), code(instance.metadata.resourceVersion)],
        ],
      )}</details>` +
      technicalDetails(
        details([[t("Service"), code(instance.status?.serviceFQDN)]]) +
          card(t("Conditions"), conditions(instance)),
      );
  } else if (route.kind === "users") {
    title = t("User management");
    if (auth.session.user.platformAdmin)
      pageActions += button("create-user", "Create user");
    body =
      settingsTabs() +
      (!auth.session.user.platformAdmin
        ? notice(t("Administrator access required."), "warn")
        : card(
            title,
            table(
              ["Username", "Platform role", "Status", "Actions"],
              (state.users || []).map((user) => [
                escape(user.username) +
                  (user.authProvider
                    ? `<span class="subtext">${escape(user.displayName || t("Single sign-on"))}</span>`
                    : ""),
                escape(
                  t(user.platformAdmin ? "Administrator" : "Standard user"),
                ),
                escape(t(user.disabled ? "Disabled" : "Enabled")),
                (user.authProvider
                  ? ""
                  : button("reset-password", "Reset password", user.username)) +
                  button(
                    user.disabled ? "enable-user" : "disable-user",
                    user.disabled ? "Enable" : "Disable",
                    user.username,
                  ),
              ]),
            ),
          ));
  } else if (route.kind === "settings") {
    title = t("Settings");
    body =
      settingsTabs() +
      renderPlatformInformation(state.platform, {
        registrationEnabled: auth.registrationEnabled,
        oidc: auth.oidc,
      });
  } else {
    title = t("Page not found");
    body = empty(title, t("Select a cluster from the navigation."));
  }
  if (
    state.platformError &&
    ["settings", "tool-gateways", "sdk-access", "sdk-binding"].includes(
      route.kind,
    )
  )
    body =
      notice(
        t("Unable to load installation status: {message}", {
          message: state.platformError,
        }),
        "warn",
      ) + body;
  $("page-title").textContent = title;
  $("page-description").textContent = description;
  document.title = `${title} · AgentRally`;
  updateContent($("content"), body, location.pathname + location.search);
  updateContent(
    $("page-actions"),
    pageActions,
    location.pathname + location.search,
  );
  const selectedTab = $("content").querySelector(".tabs a.active");
  if (selectedTab) {
    const nav = selectedTab.parentElement;
    const itemBox = selectedTab.getBoundingClientRect(),
      navBox = nav.getBoundingClientRect();
    if (itemBox.left < navBox.left || itemBox.right > navBox.right)
      nav.scrollLeft += itemBox.left - navBox.left;
  }
}
async function refresh({ background = false } = {}) {
  if (!auth.session || ["login", "register", "password"].includes(route.kind))
    return;
  requestAbort?.abort();
  requestAbort = new AbortController();
  const signal = requestAbort.signal;
  const currentGeneration = ++generation;
  loading = true;
  $("content").setAttribute("aria-busy", "true");
  try {
    const cached =
      background && bootstrapAt && Date.now() - bootstrapAt < 60000;
    const next = {
      clusters: cached
        ? state.clusters
        : (await api.request("/v1/clusters", { signal })).items,
      groups: [],
      instances: [],
      references: [],
      definitions: [],
    };
    try {
      next.platform = cached
        ? state.platform
        : await api.request("/v1/platform/config", { signal });
      if (!cached) bootstrapAt = Date.now();
    } catch (error) {
      if (signal.aborted || error.status === 401) throw error;
      next.platformError = error.message;
    }
    if (route.kind === "overview") {
      const groups = await loadGroups(api, next.clusters, signal);
      const instances = await loadInstances(api, groups.items, signal);
      next.groups = groups.items;
      next.instances = instances.items;
      next.groupIssues = groups.issues;
      next.instanceIssues = [...groups.issues, ...instances.issues];
    } else if (
      ["groups", "instances", "definitions", "tool-gateways"].includes(
        route.kind,
      )
    ) {
      const inventory = await loadGroups(
        api,
        route.clusterId
          ? next.clusters.filter((c) => c.id === route.clusterId)
          : next.clusters,
        signal,
      );
      next.groups = inventory.items;
      next.groupIssues = inventory.issues;
      if (["instances", "definitions"].includes(route.kind)) {
        const resources = await loadInstances(
          api,
          next.groups,
          signal,
          route.kind,
        );
        next[route.kind] = resources.items;
        next[route.kind === "instances" ? "instanceIssues" : "groupIssues"] = [
          ...inventory.issues,
          ...resources.issues,
        ];
      }
    } else if (["authentication", "settings"].includes(route.kind)) {
      next.authentication = await api.request("/v1/auth/config", { signal });
      auth.oidc = next.authentication.oidc || null;
      auth.registrationEnabled = next.authentication.registrationEnabled;
    } else if (["sdk-access", "sdk-binding"].includes(route.kind)) {
      if (auth.session.user.platformAdmin) {
        if (route.kind === "sdk-binding") {
          next.sdkBinding = await api.request(
            `/v1/e2b/bindings/${encodeURIComponent(route.bindingId)}`,
            { signal },
          );
          next.sdkKeys = next.sdkBinding.binding.retiredAt
            ? []
            : (
                await api.request(
                  `/v1/e2b/bindings/${encodeURIComponent(route.bindingId)}/keys`,
                  { signal },
                )
              ).items;
        } else {
          next.sdkBindings = (
            await api.request("/v1/e2b/bindings", { signal })
          ).items;
          if (next.platform?.e2b.enabled && next.platform.e2bProfiles?.length) {
            const groups = await loadGroups(api, next.clusters, signal);
            next.groups = groups.items;
            next.groupIssues = groups.issues;
          }
        }
        if (route.kind === "sdk-binding" || next.platform?.e2b.enabled)
          next.users = (await api.request("/v1/users", { signal })).items;
      }
    } else if (route.kind === "cluster") {
      if (route.tab === "overview" && auth.session.user.platformAdmin) {
        try {
          next.connectorTokens = (
            await api.request(
              `/v1/clusters/${encodeURIComponent(route.clusterId)}/connector-tokens`,
              { signal },
            )
          ).items;
        } catch (error) {
          if (error.status !== 404) throw error;
        }
      }
      if (["capabilities", "events"].includes(route.tab))
        next.capabilities = (
          await api.request(
            `/v1/clusters/${encodeURIComponent(route.clusterId)}/capabilities`,
            { signal },
          )
        ).items;
      else {
        const groups = await loadGroups(api, [{ id: route.clusterId }], signal);
        next.groups = groups.items;
        next.groupIssues = groups.issues;
        if (route.tab === "definitions") {
          const definitions = await loadInstances(
            api,
            next.groups,
            signal,
            "definitions",
          );
          next.definitions = definitions.items;
          next.groupIssues = [...groups.issues, ...definitions.issues];
        }
        if (["overview", "instances"].includes(route.tab)) {
          const instances = await loadInstances(api, next.groups, signal);
          next.instances = instances.items;
          next.instanceIssues = [...groups.issues, ...instances.issues];
        }
      }
    } else if (["group", "instance", "definition"].includes(route.kind)) {
      const base = api.groupPath(route.clusterId, route.groupName);
      next.group = await api.request(base, { signal });
      if (
        ["overview", "definitions", "instances"].includes(route.tab) ||
        ["instance", "definition"].includes(route.kind)
      )
        next.definitions = (
          await api.request(`${base}/definitions`, { signal })
        ).items;
      if (route.kind === "definition")
        next.definition = await api.request(
          api.definitionPath(
            route.clusterId,
            route.groupName,
            route.definitionName,
          ),
          { signal },
        );
      else if (route.kind === "instance") {
        next.instance = await api.request(
          api.instancePath(
            route.clusterId,
            route.groupName,
            route.instanceName,
          ),
          { signal },
        );
        try {
          next.pvcs = (await api.request(`${base}/pvcs`, { signal })).items;
        } catch (error) {
          if (signal.aborted || error.status === 401) throw error;
          next.storageError = error.message;
        }
      } else if (["overview", "instances"].includes(route.tab))
        try {
          next.instances = (
            await api.request(`${base}/instances`, { signal })
          ).items;
        } catch (error) {
          if (![404, 409].includes(error.status)) throw error;
          next.instanceError = error.message;
        }
      else if (route.tab === "tool-gateway") {
        next.gateway = await api.request(`${base}/tool-gateway`, { signal });
        if (next.gateway.available) {
          const requests = await Promise.allSettled([
            api.request(`${base}/tool-gateway/metrics`, { signal }),
            next.group.role === "Owner"
              ? api.request(`${base}/tool-gateway/keys`, { signal })
              : Promise.resolve({ items: [] }),
            next.group.role === "Owner"
              ? api.request(`${base}/members`, { signal })
              : Promise.resolve({ items: [] }),
          ]);
          if (requests[0].status === "fulfilled")
            next.gatewayMetrics = requests[0].value;
          else next.gatewayMetricsError = requests[0].reason.message;
          for (const [index, key] of [
            [1, "gatewayKeys"],
            [2, "members"],
          ]) {
            if (requests[index].status === "rejected")
              throw requests[index].reason;
            next[key] = requests[index].value.items;
          }
        }
      } else if (route.tab === "members")
        next.members = (await api.request(`${base}/members`, { signal })).items;
      else
        next.references = (
          await api.request(`${base}/${route.tab}`, { signal })
        ).items;
    } else if (route.kind === "users" && auth.session.user.platformAdmin)
      next.users = (await api.request("/v1/users", { signal })).items;
    if (currentGeneration !== generation) return;
    next.scope = location.pathname + location.search;
    state = next;
    refreshFailures = 0;
    for (const node of document.querySelectorAll("[data-stale-disabled]")) {
      node.disabled = false;
      delete node.dataset.staleDisabled;
    }
    $("alert").hidden = true;
    render();
  } catch (error) {
    if (signal.aborted || currentGeneration !== generation) return;
    refreshFailures++;
    const transient = !error.status || error.status >= 500;
    if (
      background &&
      transient &&
      state.scope === location.pathname + location.search
    ) {
      state.stale = true;
      $("data-warning").textContent = t(
        "Connection interrupted. Showing the last observation; changes are disabled until refresh succeeds.",
      );
      $("data-warning").hidden = false;
      for (const node of document.querySelectorAll(
        '#content button:not(:disabled), #page-actions button:not(:disabled):not([data-action="refresh"])',
      )) {
        node.disabled = true;
        node.dataset.staleDisabled = "true";
      }
      return;
    }
    // Authorization failures must never leave protected data on screen.
    $("page-actions").innerHTML = button("refresh", "Refresh");
    $("content").replaceChildren();
    problem(error);
  } finally {
    if (currentGeneration === generation) {
      loading = false;
      lastRefresh = Date.now();
      $("content").setAttribute("aria-busy", "false");
    }
  }
}
async function navigate(path, replace = false) {
  requestAbort?.abort();
  generation++;
  navigationEpoch++;
  loading = false;
  if (!replace) history.pushState({}, "", path);
  else history.replaceState({}, "", path);
  route = parseRoute(location.href);
  for (const dialog of document.querySelectorAll("dialog[open]"))
    dialog.close();
  closeNavigation();
  $("account-menu").open = false;
  $("global-search-query").value = route.query.q || "";
  if (!auth.session && !["login", "register"].includes(route.kind)) {
    pendingPath = location.pathname + location.search;
    history.replaceState({}, "", "/login");
    route = parseRoute(location.href);
  }
  if (auth.session?.user.mustChangePassword && route.kind !== "password") {
    history.replaceState({}, "", "/password");
    route = parseRoute(location.href);
  }
  if (["login", "register"].includes(route.kind)) {
    auth.render(route.kind === "register", pendingPath);
    return;
  }
  if (route.kind === "password") {
    auth.renderPassword();
    return;
  }
  await refresh();
}
function modal(title, html, save, submitText = "Submit") {
  settingsEditor = null;
  $("dialog-title").textContent = t(title);
  $("fields").innerHTML = html;
  $("form-error").textContent = "";
  $("submit").textContent = t(submitText);
  $("submit").disabled = false;
  onSave = save;
  if (!$("dialog").open) $("dialog").showModal();
}
async function handle(action, name) {
  if (state.stale && action !== "refresh") return;
  const base = api.groupPath(route.clusterId, route.groupName);
  const instance = state.instance?.resource;
  const definition = state.definition?.resource;
  if (action.startsWith("sdk-")) {
    const scope = {
      path: route.path,
      user: auth.session.user.id,
      navigation: navigationEpoch,
    };
    return sdkAction(action, name, {
      api,
      state,
      route,
      modal,
      refresh,
      navigate,
      isCurrent: () =>
        route.path === scope.path &&
        auth.session?.user?.id === scope.user &&
        navigationEpoch === scope.navigation,
    });
  }
  if (action.startsWith("gateway-")) {
    const scope = {
      path: route.path,
      user: auth.session.user.id,
      group: state.gateway?.group?.id,
      navigation: navigationEpoch,
    };
    return toolGatewayAction(action, name, {
      api,
      base,
      view: state.gateway,
      members: state.members,
      modal,
      refresh,
      isCurrent: () =>
        route.path === scope.path &&
        auth.session?.user?.id === scope.user &&
        navigationEpoch === scope.navigation &&
        state.gateway?.group?.id === scope.group,
    });
  }
  if (action === "refresh") return refresh();
  if (action === "enroll-connector") {
    const cluster = route.clusterId;
    return modal(
      "Enroll Connector",
      notice(
        t(
          "Generate a single-use enrollment token for this cluster. This replaces any pending invitation.",
        ),
      ),
      async () => {
        const result = await api.request(
          `/v1/clusters/${encodeURIComponent(cluster)}/connector-enrollments`,
          { method: "POST" },
        );
        const quote = (s) => "'" + s.replaceAll("'", "'\\''") + "'";
        const endpoint = result.endpoint?.startsWith("https://")
          ? quote(result.endpoint)
          : '"${CONNECTOR_ENDPOINT:?set the backend HTTPS URL}"';
        const command = [
          'helm upgrade --install "${OPERATOR_RELEASE:-agentrally-operator}" oci://ghcr.io/chizhang21/helm/agentrally-operator',
          "--version " +
            (result.operatorChartVersion
              ? quote(result.operatorChartVersion)
              : '"${OPERATOR_VERSION:?set a compatible chart version}"'),
          '-n "${OPERATOR_NAMESPACE:-agentrally-system}" --create-namespace --reset-then-reuse-values',
          "--set connector.enabled=true --set-string connector.id=" +
            quote(result.clusterId),
          "--set-string connector.endpoint=" + endpoint,
          "--set-string connector.credentialsSecret= --set-string connector.enrollmentSecret=",
          '--set-file connector.enrollmentToken="${ENROLLMENT_FILE:?set private token file path}" --wait',
        ].join(" ");
        $("fields").innerHTML =
          notice(t("Save this token to a private file. Do not commit it.")) +
          code(result.token) +
          notice(t("Enrollment expires") + ": " + result.expiresAt) +
          notice(
            t(
              "Verify your kubectl context, Operator release and namespace before running Helm.",
            ),
          ) +
          "<pre>" +
          code(command) +
          "</pre>";
        $("submit").textContent = t("Done");
        onSave = async () => true;
        return false;
      },
    );
  }
  if (action === "issue-connector-token") {
    const path = `/v1/clusters/${encodeURIComponent(route.clusterId)}/connector-tokens`;
    return modal(
      "Issue connector token",
      field("name", "Name", "", "required maxlength=80"),
      async (form) => {
        const result = await api.request(path, {
          method: "POST",
          body: { name: form.name },
        });
        $("fields").innerHTML =
          notice(t("Copy this token now. It will not be shown again.")) +
          code(result.token);
        $("submit").textContent = t("Done");
        onSave = async () => true;
        await refresh();
        return false;
      },
    );
  }
  if (action === "revoke-connector-token") {
    const path = `/v1/clusters/${encodeURIComponent(route.clusterId)}/connector-tokens/${encodeURIComponent(name)}`;
    return modal(
      "Revoke connector token",
      notice(
        t(
          "The Operator using this token will disconnect immediately. Revoke it after installing a replacement.",
        ),
      ),
      async () => {
        await api.request(path, { method: "DELETE" });
        await refresh();
      },
    );
  }
  if (
    ["create-instance", "create-definition"].includes(action) &&
    !route.groupName
  ) {
    const groups = state.groups.filter(
      ({ resource }) =>
        !resource.metadata.deletionTimestamp &&
        conditionState(resource) === "True",
    );
    modal(
      "Choose an Agent Group",
      groups.length
        ? select(
            "scope",
            "AgentGroup",
            groups
              .map(({ resource, clusterId = route.clusterId }) =>
                option(
                  `${clusterId}/${resource.metadata.name}`,
                  `${state.clusters.find((c) => c.id === clusterId)?.name || clusterId} / ${resource.metadata.name}`,
                ),
              )
              .join(""),
          )
        : notice(
            t("Create a ready Agent Group before adding templates or Agents."),
          ) + link("/agent-groups", t("AgentGroups")),
      async (form) => {
        const [cluster, group] = form.scope.split("/");
        await navigate(
          groupURL(
            cluster,
            group,
            action === "create-instance" ? "instances" : "definitions",
          ),
        );
        await handle(action);
        return false;
      },
      "Continue",
    );
    $("submit").disabled = !groups.length;
    return;
  }
  if (action === "create-group" && !route.clusterId) {
    return modal(
      "Choose a cluster",
      select(
        "cluster",
        "Cluster",
        state.clusters
          .map((cluster) => option(cluster.id, cluster.name))
          .join(""),
      ),
      async (form) => {
        await navigate(clusterURL(form.cluster, "agent-groups"));
        await handle(action);
        return false;
      },
      "Continue",
    );
  }
  if (action === "clear-search")
    return navigate(
      route.groupName
        ? groupURL(route.clusterId, route.groupName, "instances")
        : route.kind === "instances"
          ? scopedURL("/instances", route.clusterId)
          : clusterURL(route.clusterId, "instances"),
    );
  if (action === "create-secret") {
    return modal(
      "Create Secret",
      field("name", "Name", "", "required") +
        field("key", "Secret key", "", "required") +
        field(
          "value",
          "Secret value",
          "",
          'type="password" autocomplete="new-password" required',
        ) +
        notice(
          t("After saving, the Secret value cannot be viewed in the console."),
        ),
      async (form) => {
        await api.request(`${base}/secrets`, {
          method: "POST",
          body: { name: form.name, data: { [form.key]: form.value } },
        });
        await refresh();
      },
    );
  }
  if (action === "delete-secret") {
    const secret = state.references?.find((item) => item.name === name);
    if (!secret?.managed || state.group.role !== "Owner") return;
    return modal(
      "Delete Secret",
      notice(
        t(
          "Update workload references before deleting {name}. Running Agents may retain credentials already loaded into memory.",
          { name },
        ),
      ),
      async () => {
        await api.request(`${base}/secrets/${encodeURIComponent(name)}`, {
          method: "DELETE",
          headers: { "If-Match": `"${secret.resourceVersion}"` },
        });
        toast("Deletion requested.");
        await refresh();
      },
      "Delete",
    );
  }
  if (action === "create-registry-secret") {
    return modal(
      "Create registry Secret",
      field("name", "Name", "", "required") +
        field(
          "server",
          "Registry server",
          "",
          'required placeholder="registry.example.com"',
        ) +
        field("username", "Registry username", "", "required") +
        field(
          "password",
          "Registry password",
          "",
          'type="password" autocomplete="new-password" required',
        ) +
        notice(
          t(
            "Registry credentials are write-only. Update image pull references before retiring an old Secret.",
          ),
        ),
      async (form) => {
        const bytes = new TextEncoder().encode(
          `${form.username}:${form.password}`,
        );
        const auth = btoa(
          Array.from(bytes, (value) => String.fromCharCode(value)).join(""),
        );
        await api.request(`${base}/secrets`, {
          method: "POST",
          body: {
            name: form.name,
            type: "kubernetes.io/dockerconfigjson",
            data: {
              ".dockerconfigjson": JSON.stringify({
                auths: {
                  [form.server]: {
                    username: form.username,
                    password: form.password,
                    auth,
                  },
                },
              }),
            },
          },
        });
        await refresh();
      },
    );
  }
  if (action === "create-group")
    return modal(
      "Create AgentGroup",
      field("name", "Name", "", "required") +
        field(
          "namespace",
          "Namespace (optional)",
          "",
          'pattern="agentrally-[a-z0-9]([-a-z0-9]*[a-z0-9])?" maxlength="63"',
        ) +
        field(
          "quota",
          "Maximum AgentInstances",
          "20",
          'type="number" min="1" required',
        ) +
        `<label class="inline-option"><input type="checkbox" name="persistentWorkspaces">${escape(t("Allow retained workspaces (preview)"))}</label>` +
        notice(
          t(
            "This choice is permanent. Retained workspaces protect data after deletion; recovery and automatic cleanup are not available.",
          ),
        ),
      async (form) => {
        await api.request(api.groupPath(route.clusterId), {
          method: "POST",
          body: {
            name: form.name,
            spec: {
              persistentWorkspaces: form.persistentWorkspaces === "on",
              ...(form.namespace ? { namespace: form.namespace } : {}),
              quota: {
                hard: { "count/agentinstances.arally.io": form.quota },
              },
            },
          },
        });
        await refresh();
      },
    );
  if (
    [
      "create-definition",
      "edit-definition",
      "create-instance",
      "edit-instance",
    ].includes(action)
  ) {
    const isDefinition = action.endsWith("definition");
    const editing = action.startsWith("edit-");
    const original = editing
      ? isDefinition
        ? definition
        : instance
      : undefined;
    const { clusterId, groupName, path } = route;
    const [secretList, inventory, pvcList, definitionList] = await Promise.all([
      api.request(`${base}/secrets`),
      api
        .request(`/v1/clusters/${encodeURIComponent(clusterId)}/capabilities`)
        .catch(() => ({ items: [] })),
      api.request(`${base}/pvcs`),
      api.request(`${base}/definitions`),
    ]);
    if (route.path !== path) return;
    modal(
      isDefinition
        ? editing
          ? "Edit AgentDefinition"
          : "Create AgentDefinition"
        : editing
          ? "Edit AgentInstance"
          : "Create AgentInstance",
      '<div id="settings-editor"></div>',
      async (form) => {
        const spec = (isDefinition ? definitionSpec : instanceSpec)(
          form,
          groupName,
          original?.spec,
        );
        const out = await api.request(
          isDefinition
            ? api.definitionPath(clusterId, groupName, original?.metadata.name)
            : api.instancePath(clusterId, groupName, original?.metadata.name),
          {
            method: editing ? "PUT" : "POST",
            body: editing
              ? replacement(original, spec)
              : { name: form.name, spec },
          },
        );
        if (editing) await refresh();
        else
          await navigate(
            (isDefinition ? definitionURL : instanceURL)(
              clusterId,
              groupName,
              out.resource.metadata.name,
            ),
          );
      },
    );
    const editorInventory = {
      persistentWorkspaces: !!state.group.resource.spec.persistentWorkspaces,
      createSecret: () => createSecret(api, base),
      namespace:
        state.group.resource.status?.namespace ||
        state.group.resource.spec.namespace,
      secrets: secretList.items,
      pvcs: pvcList.items,
      definitions: definitionList.items,
      runtimeClasses: inventory.items.flatMap((x) => x.status?.runtimes || []),
      storageClasses: inventory.items.flatMap(
        (x) => x.status?.storageClasses || [],
      ),
    };
    settingsEditor = new (
      isDefinition ? DefinitionSettingsEditor : InstanceSettingsEditor
    )($("settings-editor"), editorInventory, original, groupName);
    if (!isDefinition && !editing && definition)
      settingsEditor.selectDefinition(definition.metadata.name);
    return;
  }
  if (action === "edit-group") {
    const original = state.group.resource;
    modal(
      "Edit group policy",
      '<div id="settings-editor"></div>',
      async (form) => {
        await api.request(base, {
          method: "PUT",
          body: replacement(original, groupSpec(form, original.spec)),
        });
        await refresh();
      },
    );
    settingsEditor = new GroupSettingsEditor($("settings-editor"), original);
    return;
  }
  if (["suspend", "resume"].includes(action)) {
    await api.request(
      api.instancePath(route.clusterId, route.groupName, route.instanceName),
      {
        method: "PUT",
        body: replacement(instance, {
          ...instance.spec,
          operatingMode: action === "suspend" ? "Suspended" : "Running",
        }),
      },
    );
    toast("Configuration accepted.");
    return refresh();
  }
  if (["restart", "upgrade"].includes(action)) {
    const revision = state.definitions.find(
      ({ resource }) =>
        resource.metadata.name === instance.spec.definitionRef.name,
    )?.resource.status?.currentRevision;
    const upgrading = action === "upgrade";
    return modal(
      upgrading ? "Upgrade template" : "Restart AgentInstance",
      notice(
        t(
          upgrading
            ? "Upgrade replaces execution with the selected template revision. Check workspace behavior before continuing."
            : "Restart replaces execution and keeps the accepted template revision.",
        ),
      ) +
        (upgrading
          ? details([
              [
                t("Accepted revision"),
                revisionLabel(instance.status?.definition?.revision),
              ],
              [t("New revision"), revisionLabel(revision)],
            ])
          : ""),
      async () => {
        await api.request(
          api.instancePath(
            route.clusterId,
            route.groupName,
            route.instanceName,
          ),
          {
            method: "PUT",
            body: replacement(
              instance,
              upgrading
                ? upgradeSpec(instance, revision)
                : {
                    ...instance.spec,
                    restartToken: crypto.randomUUID(),
                  },
            ),
          },
        );
        await refresh();
      },
      upgrading ? "Upgrade" : "Restart",
    );
  }
  if (
    ["delete-group", "delete-instance", "delete-definition"].includes(action)
  ) {
    const object =
      action === "delete-group"
        ? state.group.resource
        : action === "delete-definition"
          ? definition
          : instance;
    return modal(
      action === "delete-group"
        ? "Delete AgentGroup"
        : action === "delete-definition"
          ? "Delete AgentDefinition"
          : "Delete AgentInstance",
      notice(
        t(
          "Delete {name}? Its sandbox and private workspace follow the configured lifecycle policy.",
          {
            name: object.metadata.name,
          },
        ),
      ),
      async () => {
        const path =
          action === "delete-group"
            ? base
            : (action === "delete-definition"
                ? api.definitionPath.bind(api)
                : api.instancePath.bind(api))(
                route.clusterId,
                route.groupName,
                route.definitionName || route.instanceName,
              );
        await api.request(path, {
          method: "DELETE",
          headers: { "If-Match": `"${object.metadata.resourceVersion}"` },
        });
        toast("Deletion requested.");
        await navigate(
          action === "delete-group"
            ? clusterURL(route.clusterId)
            : groupURL(route.clusterId, route.groupName),
        );
      },
      "Delete",
    );
  }
  if (["add-member", "edit-member"].includes(action))
    return modal(
      "Member permissions",
      field(
        "username",
        "Username",
        name,
        name ? "readonly required" : "required",
      ) +
        select(
          "role",
          "Role",
          option(
            "Member",
            "Member",
            state.members?.find((item) => item.user.username === name)?.role !==
              "Owner",
          ) +
            option(
              "Owner",
              "Owner",
              state.members?.find((item) => item.user.username === name)
                ?.role === "Owner",
            ),
        ),
      async (form) => {
        await api.request(
          `${base}/members/${encodeURIComponent(form.username)}`,
          { method: "PUT", body: { role: form.role } },
        );
        await refresh();
      },
    );
  if (action === "delete-member")
    return modal(
      "Remove member",
      notice(t("Remove {name}?", { name })),
      async () => {
        await api.request(`${base}/members/${encodeURIComponent(name)}`, {
          method: "DELETE",
        });
        await refresh();
      },
      "Remove",
    );
  if (action === "create-user")
    return modal(
      "Create user",
      field("username", "Username", "", "required") +
        field(
          "password",
          "Temporary password",
          "",
          'type="password" minlength="12" required autocomplete="new-password"',
        ) +
        `<label><input name="platformAdmin" type="checkbox"> ${t("Administrator")}</label>`,
      async (form) => {
        await api.request("/v1/users", {
          method: "POST",
          body: {
            username: form.username,
            password: form.password,
            platformAdmin: form.platformAdmin === "on",
          },
        });
        await refresh();
      },
    );
  if (action === "reset-password")
    return modal(
      "Reset password",
      field(
        "password",
        "Temporary password",
        "",
        'type="password" minlength="12" required autocomplete="new-password"',
      ),
      async (form) => {
        await api.request(`/v1/users/${encodeURIComponent(name)}/password`, {
          method: "POST",
          body: { password: form.password },
        });
        await refresh();
      },
    );
  if (["enable-user", "disable-user"].includes(action)) {
    await api.request(`/v1/users/${encodeURIComponent(name)}`, {
      method: "PATCH",
      body: { disabled: action === "disable-user" },
    });
    return refresh();
  }
}
$("resource-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!onSave || $("submit").disabled) return;
  const submissionEpoch = navigationEpoch;
  $("submit").disabled = true;
  try {
    const form = Object.fromEntries(new FormData(event.target));
    if (settingsEditor) Object.assign(form, settingsEditor.values);
    const close = await onSave(form);
    if (submissionEpoch === navigationEpoch && close !== false)
      $("dialog").close();
  } catch (error) {
    if (submissionEpoch === navigationEpoch)
      $("form-error").textContent = error.message;
  } finally {
    if (submissionEpoch === navigationEpoch) $("submit").disabled = false;
  }
});
for (const id of ["cancel-dialog", "close-dialog"])
  $(id).addEventListener("click", () => {
    if (!$("submit").disabled) $("dialog").close();
  });
$("dialog").addEventListener("cancel", (event) => {
  if ($("submit").disabled) event.preventDefault();
});
$("dialog").addEventListener("close", () => {
  onSave = null;
  settingsEditor = null;
  $("fields").replaceChildren();
});
document.addEventListener("click", async (event) => {
  const anchor = event.target.closest("a[data-link]");
  if (anchor && !event.ctrlKey && !event.metaKey && event.button === 0) {
    event.preventDefault();
    await navigate(anchor.getAttribute("href"));
    return;
  }
  const target = event.target.closest("button[data-action]");
  if (target && !target.disabled) {
    target.disabled = true;
    try {
      await handle(target.dataset.action, target.dataset.name);
    } catch (error) {
      problem(error);
    } finally {
      target.disabled = false;
    }
  }
});
$("cluster-switcher").addEventListener("change", (event) =>
  navigate(switchScope(route, event.target.value)),
);
$("global-search").addEventListener("submit", (event) => {
  event.preventDefault();
  const q = new FormData(event.target).get("q");
  const path =
    route.kind === "instances"
      ? scopedURL("/instances", route.clusterId)
      : route.groupName
        ? groupURL(route.clusterId, route.groupName, "instances")
        : clusterURL(route.clusterId, "instances");
  const url = new URL(path, location.origin);
  for (const key of ["status", "group"])
    if (route.query[key]) url.searchParams.set(key, route.query[key]);
  if (q) url.searchParams.set("q", q);
  navigate(url.pathname + url.search);
});
document.addEventListener("change", (event) => {
  const key = event.target.dataset.filter;
  if (!key) return;
  const url = new URL(location.href);
  if (event.target.value) url.searchParams.set(key, event.target.value);
  else url.searchParams.delete(key);
  navigate(url.pathname + url.search);
});
$("logout").addEventListener("click", () => auth.logout().catch(problem));
$("nav-toggle").innerHTML = icon("menu");
$("search-icon").innerHTML = icon("search");
const mobileNavigation = window.matchMedia("(max-width: 650px)");
function updateNavigation() {
  const expanded = mobileNavigation.matches
    ? document.body.classList.contains("nav-open")
    : !document.body.classList.contains("nav-collapsed");
  $("nav-toggle").setAttribute("aria-expanded", String(expanded));
  $("nav-backdrop").hidden = !mobileNavigation.matches || !expanded;
  $("sidebar").inert = mobileNavigation.matches && !expanded;
  $("main").inert = mobileNavigation.matches && expanded;
}
function closeNavigation() {
  document.body.classList.remove("nav-open");
  updateNavigation();
}
$("nav-toggle").addEventListener("click", () => {
  document.body.classList.toggle(
    mobileNavigation.matches ? "nav-open" : "nav-collapsed",
  );
  updateNavigation();
});
$("nav-backdrop").addEventListener("click", closeNavigation);
mobileNavigation.addEventListener("change", closeNavigation);
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && document.body.classList.contains("nav-open")) {
    closeNavigation();
    $("nav-toggle").focus();
  }
});
updateNavigation();
$("language-switcher").value = getLanguage();
$("language-switcher").addEventListener("change", async (event) => {
  setLanguage(event.target.value);
  localizeShell();
  auth.set(auth.session);
  await navigate(location.pathname + location.search, true);
});
window.addEventListener("popstate", () =>
  navigate(location.pathname + location.search, true),
);
setInterval(() => {
  if (
    [
      "settings",
      "authentication",
      "users",
      "sdk-access",
      "sdk-binding",
    ].includes(route.kind)
  )
    return;
  const transitioning =
    state.instance &&
    ["Starting", "Suspending", "Resuming", "Deleting"].includes(
      instanceState(state.instance.resource),
    );
  const delay = refreshFailures
    ? Math.min(60000, 5000 * 2 ** refreshFailures)
    : transitioning
      ? 5000
      : route.kind === "instance" || route.kind === "definition"
        ? 15000
        : 30000;
  if (
    !loading &&
    !document.querySelector("dialog[open]") &&
    document.visibilityState === "visible" &&
    Date.now() - lastRefresh >= delay
  )
    refresh({ background: true });
}, 1000);
localizeShell();
try {
  await auth.restore();
  await navigate(location.pathname + location.search, true);
} catch (error) {
  problem(error);
}
