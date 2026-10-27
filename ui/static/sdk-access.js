import { t } from "./i18n.js";
import { card, code, details, escape, link, notice, table } from "./widgets.js";
import { groupURL } from "./router.js";
import { integrationSummary } from "./integrations.js";

const button = (action, title, name = "") =>
  `<button type="button" data-action="sdk-${action}" data-name="${escape(name)}"${["retire", "revoke"].includes(action) ? ' class="danger"' : ""}>${escape(t(title))}</button>`;
const input = (name, title, value = "", attrs = "") =>
  `<label for="sdk-${name}">${escape(t(title))}</label><input id="sdk-${name}" name="${name}" value="${escape(value)}" ${attrs}>`;
const option = (value, label) =>
  `<option value="${escape(value)}">${escape(label)}</option>`;
const select = (name, title, options) =>
  `<label for="sdk-${name}">${escape(t(title))}</label><select id="sdk-${name}" name="${name}" required>${options}</select>`;
const limits = [
  ["maxSandboxes", "Maximum sandboxes", 20, 100],
  ["defaultTimeoutSeconds", "Default timeout (seconds)", 300, 3600],
  ["maxTimeoutSeconds", "Maximum timeout (seconds)", 3600, 3600],
  ["createRatePerMinute", "Creates per minute", 60, 60],
  ["createBurst", "Create burst", 10, 10],
  ["requestRatePerMinute", "Requests per minute", 300, 300],
  ["requestBurst", "Request burst", 30, 30],
];
const eligible = (users = []) =>
  users.filter((u) => !u.platformAdmin && !u.disabled && !u.mustChangePassword);
const keyState = (key) =>
  key.revokedAt
    ? "Revoked"
    : key.expiresAt && Date.parse(key.expiresAt) <= Date.now()
      ? "Expired"
      : "Active";

export function renderSDKAccess(state, route, user) {
  const feature = state.platform?.e2b;
  let body = integrationSummary(
    "SDK access",
    feature,
    "E2B-compatible SDK bindings and calling keys.",
  );
  if (feature && !feature.enabled)
    body += notice(
      t(
        "SDK execution is unavailable in this release. Existing bindings and keys can be inspected or revoked.",
      ),
    );
  if (!user.platformAdmin)
    return (
      body +
      (feature?.enabled
        ? notice(
            t(
              "A platform administrator assigns SDK access to a non-administrator Group member. Contact your administrator for a calling key.",
            ),
          )
        : "")
    );
  if (route.kind !== "sdk-binding") {
    const canCreate =
      feature?.enabled &&
      state.platform.e2bProfiles?.length &&
      eligible(state.users).length;
    return (
      body +
      notice(
        t(
          "SDK bindings require a dedicated AgentGroup and an existing non-administrator member account.",
        ),
      ) +
      card(
        t("SDK bindings"),
        table(
          ["Name", "Cluster", "AgentGroup", "Status", "Actions"],
          (state.sdkBindings || []).map((b) => [
            link(`/sdk-access/${b.id}`, b.name),
            escape(
              state.clusters.find((c) => c.id === b.clusterId)?.name ||
                b.clusterId,
            ),
            link(groupURL(b.clusterId, b.agentGroupName), b.agentGroupName),
            escape(t(b.retiredAt ? "Retired" : b.state)),
            link(`/sdk-access/${b.id}`, t("Manage access")),
          ]),
        ),
        canCreate ? button("create", "Create SDK binding") : "",
        "sdk-bindings",
      ) +
      (feature?.enabled && !canCreate
        ? notice(
            t(
              "Approved runtime profiles and an eligible member account are required to create a binding.",
            ),
          )
        : "")
    );
  }
  const b = state.sdkBinding.binding;
  const retired = Boolean(b.retiredAt),
    invalid = b.state === "Invalid";
  const principal = state.users?.find((u) => u.id === b.principalUserId);
  body += card(
    b.name,
    details([
      [
        t("AgentGroup"),
        link(groupURL(b.clusterId, b.agentGroupName), b.agentGroupName),
      ],
      [
        t("Calling principal"),
        escape(
          principal?.displayName || principal?.username || b.principalUserId,
        ),
      ],
      [t("Status"), escape(t(retired ? "Retired" : b.state))],
      [
        t("Native connection"),
        escape(t(state.sdkBinding.health?.native || "Unknown")),
      ],
      [
        t("Execution access"),
        escape(t(state.sdkBinding.health?.execution || "Unknown")),
      ],
    ]),
    retired || invalid
      ? ""
      : `<div class="heading-actions">${feature?.enabled && state.platform?.e2bProfiles?.length ? button("edit", "Edit") : ""}${feature?.enabled && b.state !== "Active" ? button("activate", "Enable SDK access") : ""}${b.state === "Active" ? button("drain", "Drain SDK access") : ""}${b.state !== "Disabled" ? button("disable", "Disable SDK access") : ""}${button("retire", "Retire binding")}</div>`,
    "sdk-binding-details",
  );
  if (invalid && !retired)
    body +=
      notice(
        t(
          "This binding cannot adopt a replacement Group or namespace. Retire it and create a new binding.",
        ),
      ) + button("retire", "Retire binding");
  body += card(
    t("Template mappings"),
    table(
      ["SDK template", "Approved runtime profile"],
      Object.entries(b.templateAliases).map(([alias, profile]) => [
        code(alias),
        code(profile),
      ]),
    ),
  );
  body += card(
    t("SDK limits"),
    details(limits.map(([name, title]) => [t(title), escape(b.limits[name])])),
  );
  body += card(
    t("Calling keys"),
    table(
      ["Name", "Key prefix", "Expires", "Status", "Actions"],
      (state.sdkKeys || []).map((key) => [
        escape(key.name),
        code(key.prefix),
        code(key.expiresAt || t("Never")),
        escape(t(keyState(key))),
        !retired && !key.revokedAt ? button("revoke", "Revoke", key.id) : "",
      ]),
    ),
    feature?.enabled && !retired && !invalid
      ? button("issue", "Issue calling key")
      : "",
    "sdk-keys",
  );
  return body;
}

function settingsForm(binding) {
  return (
    `<fieldset><legend>${escape(t("Template mappings"))}</legend><div id="sdk-aliases"></div><button type="button" id="sdk-add-alias">${escape(t("Add template mapping"))}</button></fieldset>` +
    `<details class="sdk-limit-settings"><summary>${escape(t("SDK limits"))}</summary><div class="form-grid">${limits.map(([name, title, value, max]) => input(name, title, binding?.limits[name] ?? value, `type="number" min="1" max="${max}" required`)).join("")}</div></details>`
  );
}

function mountAliases(profiles, values = {}) {
  const root = document.getElementById("sdk-aliases");
  let sequence = 0;
  const add = (alias = "", profile = profiles[0] || "") => {
    const index = sequence++;
    const row = document.createElement("div");
    row.className = "sdk-alias-row";
    row.dataset.sdkAliasRow = "";
    row.innerHTML =
      input(
        `alias-${index}`,
        "SDK template",
        alias,
        'required maxlength="128"',
      ) +
      select(
        `profile-${index}`,
        "Approved runtime profile",
        [...new Set([profile, ...profiles])].map((p) => option(p, p)).join(""),
      ) +
      `<button type="button" class="danger">${escape(t("Remove"))}</button>`;
    row.querySelector("select").value = profile;
    row.querySelector("button").addEventListener("click", () => row.remove());
    root.append(row);
  };
  for (const [alias, profile] of Object.entries(values)) add(alias, profile);
  if (!root.children.length) add("base");
  document
    .getElementById("sdk-add-alias")
    .addEventListener("click", () => add());
  return () => {
    const aliases = Object.create(null);
    for (const row of root.children) {
      const alias = row.querySelector("input").value.trim();
      const profile = row.querySelector("select").value;
      if (
        !alias ||
        Object.hasOwn(aliases, alias) ||
        !profiles.includes(profile)
      )
        throw new Error(
          t(
            "Each SDK template needs a unique name and an approved runtime profile.",
          ),
        );
      aliases[alias] = profile;
    }
    if (!Object.keys(aliases).length)
      throw new Error(t("At least one template mapping is required."));
    return aliases;
  };
}

function readLimits(form) {
  const values = Object.fromEntries(
    limits.map(([name]) => [name, Number(form[name])]),
  );
  if (values.defaultTimeoutSeconds > values.maxTimeoutSeconds)
    throw new Error(t("Default timeout cannot exceed maximum timeout."));
  return values;
}

export async function sdkAction(action, name, context) {
  const { api, state, modal, refresh, navigate, isCurrent } = context;
  const b = state.sdkBinding?.binding;
  const path = b
    ? `/v1/e2b/bindings/${encodeURIComponent(b.id)}`
    : "/v1/e2b/bindings";
  if (["sdk-create", "sdk-edit"].includes(action)) {
    const create = action === "sdk-create";
    let aliases;
    modal(
      create ? "Create SDK binding" : "Edit SDK binding",
      (create
        ? input("name", "Name", "", 'required maxlength="63"') +
          select(
            "group",
            "AgentGroup",
            state.groups
              .map((g, index) =>
                option(index, `${g.clusterId} / ${g.resource.metadata.name}`),
              )
              .join(""),
          ) +
          select(
            "principal",
            "Calling principal",
            eligible(state.users)
              .map((u) => option(u.id, u.displayName || u.username))
              .join(""),
          ) +
          notice(
            t(
              "The selected account must already be a member of this dedicated Group. New bindings start disabled.",
            ),
          )
        : "") + settingsForm(b),
      async (form) => {
        const body = { templateAliases: aliases(), limits: readLimits(form) };
        if (create) {
          const group = state.groups[Number(form.group)];
          if (!group) throw new Error(t("Select an AgentGroup."));
          Object.assign(body, {
            name: form.name,
            clusterId: group.clusterId,
            agentGroupName: group.resource.metadata.name,
            agentGroupUID: group.resource.metadata.uid,
            principalUserId: form.principal,
          });
        } else body.version = b.version;
        const result = await api.request(path, {
          method: create ? "POST" : "PATCH",
          body,
        });
        if (!isCurrent()) return;
        if (create) await navigate(`/sdk-access/${result.binding.id}`);
        else await refresh();
      },
    );
    aliases = mountAliases(
      state.platform?.e2bProfiles || [],
      b?.templateAliases,
    );
    return;
  }
  const transition = {
    "sdk-activate": ["Active", "Enable SDK access"],
    "sdk-disable": ["Disabled", "Disable SDK access"],
    "sdk-drain": ["Draining", "Drain SDK access"],
  }[action];
  if (transition)
    return modal(
      transition[1],
      notice(
        t(
          transition[0] === "Draining"
            ? "Draining stops new sandbox creation while existing sandboxes can continue."
            : "The binding state controls subsequent SDK requests. Existing sandbox lifecycle remains managed by the backend.",
        ),
      ),
      async () => {
        await api.request(path, {
          method: "PATCH",
          body: { version: b.version, state: transition[0] },
        });
        if (isCurrent()) await refresh();
      },
    );
  if (action === "sdk-retire")
    return modal(
      "Retire binding",
      notice(
        t(
          "Retirement revokes calling keys and requires all sandboxes to finish first.",
        ),
      ),
      async () => {
        await api.request(path, {
          method: "DELETE",
          headers: { "If-Match": `"${b.version}"` },
        });
        if (isCurrent()) await navigate("/sdk-access");
      },
    );
  if (action === "sdk-revoke")
    return modal(
      "Revoke calling key",
      notice(t("Subsequent requests using this key will be denied.")),
      async () => {
        await api.request(`${path}/keys/${encodeURIComponent(name)}`, {
          method: "DELETE",
        });
        if (isCurrent()) await refresh();
      },
    );
  if (action === "sdk-issue")
    return modal(
      "Issue calling key",
      input("name", "Name", "", 'required maxlength="64"') +
        input("expires", "Expires", "", 'type="datetime-local"'),
      async (form) => {
        const result = await api.request(`${path}/keys`, {
          method: "POST",
          body: {
            name: form.name,
            ...(form.expires
              ? { expiresAt: new Date(form.expires).toISOString() }
              : {}),
          },
        });
        if (!isCurrent()) return;
        await refresh();
        if (!isCurrent()) return;
        modal(
          "Calling key created",
          notice(t("Copy this key now. It will not be shown again.")) +
            input(
              "issued-key",
              "Calling key",
              result.key,
              'readonly autocomplete="off"',
            ) +
            input(
              "endpoint",
              "SDK API URL",
              state.platform?.e2b?.publicURL || "",
              "readonly",
            ),
          async () => {},
          "Done",
        );
        return false;
      },
    );
}
