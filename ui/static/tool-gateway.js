import { t } from "./i18n.js";
import { escape, card, code, details, notice } from "./widgets.js";

const button = (action, title, name = "") =>
  `<button type="button" data-action="gateway-${action}" data-name="${escape(name)}">${escape(t(title))}</button>`;
const input = (name, title, value = "", attrs = "") =>
  `<label for="gateway-${name}">${escape(t(title))}</label><input id="gateway-${name}" name="${name}" value="${escape(value)}" ${attrs}>`;
const option = (value, label, selected = false) =>
  `<option value="${escape(value)}" ${selected ? "selected" : ""}>${escape(label)}</option>`;
const select = (name, title, options) =>
  `<label for="gateway-${name}">${escape(t(title))}</label><select id="gateway-${name}" name="${name}">${options}</select>`;
const table = (headings, rows) =>
  rows.length
    ? `<div class="table-scroll"><table><thead><tr>${headings.map((h) => `<th>${escape(t(h))}</th>`).join("")}</tr></thead><tbody>${rows.map((row) => `<tr>${row.map((cell) => `<td>${cell}</td>`).join("")}</tr>`).join("")}</tbody></table></div>`
    : notice(t("No tool sources configured."));

export function renderToolGateway(
  view,
  role,
  keys = [],
  metrics,
  metricError,
  principals = [],
) {
  if (!view?.available)
    return card(
      t("Tool gateway"),
      notice(t("Tool gateway is not enabled for this installation.")),
    );
  const group = view.group;
  const owner = role === "Owner";
  let body = card(
    t("Tool gateway"),
    details([
      [t("Status"), escape(t(group.enabled ? "Enabled" : "Disabled"))],
      [t("MCP endpoint"), code(view.endpoint)],
    ]) +
      notice(
        t(
          "Agents use a calling key. Your console login does not grant tool access.",
        ),
      ),
    owner
      ? button(
          "toggle",
          group.enabled ? "Disable tool gateway" : "Enable tool gateway",
        )
      : "",
  );
  body += card(
    t("Tool sources"),
    table(
      ["Name", "MCP server URL", "Allowed tools", "Authentication", "Actions"],
      group.targets.map((target) => [
        code(target.name),
        code(target.url),
        escape(target.allowedTools.join(", ") || t("No tools allowed")),
        target.credential
          ? code(
              `${target.credential.secretName}/${target.credential.secretKey}`,
            )
          : escape(t("None")),
        owner
          ? button("edit", "Edit", target.name) +
            button("tools", "Test and select tools", target.name) +
            button("remove", "Remove", target.name)
          : "",
      ]),
    ),
    owner ? button("add", "Add tool source") : "",
  );
  if (metrics)
    body += card(
      t("Gateway activity"),
      details([
        [t("Tool call attempts"), escape(metrics.toolCalls)],
        [t("HTTP errors"), escape(metrics.httpErrors)],
        [
          t("Average request duration"),
          `${metrics.requests ? Math.round((metrics.durationSeconds / metrics.requests) * 1000) : 0} ms`,
        ],
      ]) +
        notice(
          t(
            "Current gateway process counters; these reset when the gateway restarts. HTTP errors do not include tool results marked as errors.",
          ),
        ),
    );
  else if (metricError) body += notice(metricError, "warn");
  if (owner)
    body += card(
      t("Calling keys"),
      keys.length
        ? table(
            ["Name", "Principal", "Expires", "Status", "Actions"],
            keys.map((key) => [
              escape(key.name),
              escape(
                principals.find((user) => user.id === key.principalUserId)
                  ?.username || t("Former member"),
              ),
              escape(new Date(key.expiresAt).toLocaleString()),
              escape(
                t(
                  key.revokedAt
                    ? "Revoked"
                    : Date.parse(key.expiresAt) < Date.now()
                      ? "Expired"
                      : "Active",
                ),
              ),
              key.revokedAt ? "" : button("revoke", "Revoke", key.id),
            ]),
          )
        : notice(t("No calling keys issued.")),
      group.version ? button("issue", "Issue calling key") : "",
    );
  return body;
}

export async function toolGatewayAction(
  action,
  name,
  { api, base, view, secrets, members, modal, refresh, isCurrent },
) {
  const path = `${base}/tool-gateway`;
  const group = view.group;
  const save = async (targets = group.targets, enabled = group.enabled) => {
    if (!isCurrent()) return;
    await api.request(path, {
      method: "PUT",
      body: { version: group.version, enabled, targets },
    });
    if (isCurrent()) await refresh();
  };
  const target = group.targets.find((item) => item.name === name);
  if (action === "gateway-toggle")
    return modal(
      group.enabled ? "Disable tool gateway" : "Enable tool gateway",
      notice(
        t(
          group.enabled
            ? "New tool requests will be denied. Running calls may finish."
            : "Only explicitly allowed tools can be discovered and called.",
        ),
      ),
      () => save(group.targets, !group.enabled),
    );
  if (action === "gateway-remove")
    return modal(
      "Remove tool source",
      notice(
        t("Remove {name} and deny subsequent calls to its tools?", { name }),
      ),
      () => save(group.targets.filter((item) => item.name !== name)),
    );
  if (action === "gateway-add" || action === "gateway-edit") {
    const authType = target?.credential?.type || "none";
    modal(
      target ? "Edit tool source" : "Add tool source",
      input(
        "name",
        "Name",
        target?.name,
        'required maxlength="32" pattern="[a-z0-9]([a-z0-9-]*[a-z0-9])?"' +
          (target ? " readonly" : ""),
      ) +
        input(
          "url",
          "MCP server URL",
          target?.url,
          'type="url" required maxlength="2048"',
        ) +
        notice(
          t("Allowed origins: {origins}", {
            origins: view.allowedOrigins?.join(", ") || t("None"),
          }),
        ) +
        select(
          "auth",
          "Authentication",
          [
            ["none", "None"],
            ["bearer", "Bearer token"],
            ["apiKey", "API key (X-API-Key)"],
          ]
            .map(([v, label]) => option(v, t(label), v === authType))
            .join(""),
        ) +
        `<div id="gateway-secret-fields">` +
        select(
          "secret",
          "Secret",
          option("", t("Select Secret")) +
            secrets
              .filter((item) => !item.deleting)
              .map((item) =>
                option(
                  item.name,
                  item.name,
                  item.name === target?.credential?.secretName,
                ),
              )
              .join(""),
        ) +
        select("key", "Secret key", "") +
        `</div>` +
        notice(
          t(
            "Save the source, then test the connection and select its tools. No tools are exposed automatically.",
          ),
        ),
      async (form) => {
        const replacement = {
          name: form.name,
          url: form.url,
          allowedTools: target?.allowedTools || [],
        };
        if (form.auth !== "none")
          replacement.credential = {
            type: form.auth,
            secretName: form.secret,
            secretKey: form.key,
          };
        await save(
          target
            ? group.targets.map((item) =>
                item.name === name ? replacement : item,
              )
            : [...group.targets, replacement],
        );
      },
    );
    const auth = document.getElementById("gateway-auth");
    const secret = document.getElementById("gateway-secret");
    const key = document.getElementById("gateway-key");
    const updateAuth = () => {
      document.getElementById("gateway-secret-fields").hidden =
        auth.value === "none";
      secret.required = key.required = auth.value !== "none";
    };
    const updateKeys = () => {
      key.innerHTML = (
        secrets.find((item) => item.name === secret.value)?.keys || []
      )
        .map((value) =>
          option(value, value, value === target?.credential?.secretKey),
        )
        .join("");
    };
    auth.addEventListener("change", updateAuth);
    secret.addEventListener("change", updateKeys);
    updateAuth();
    updateKeys();
    return;
  }
  if (action === "gateway-tools") {
    const { items } = await api.request(
      `${path}/targets/${encodeURIComponent(name)}/test`,
      { method: "POST" },
    );
    if (!isCurrent()) return;
    const tools = [...items];
    for (const tool of target.allowedTools)
      if (!tools.some((item) => item.name === tool))
        tools.push({
          name: tool,
          description: t("Not currently advertised by the source"),
        });
    return modal(
      "Select allowed tools",
      notice(
        t("Connection succeeded. Select tools to expose to this AgentGroup."),
      ) +
        `<div class="gateway-tool-picker">${tools.map((item, index) => `<label class="gateway-tool-choice"><input type="checkbox" name="tool-${index}" ${target.allowedTools.includes(item.name) ? "checked" : ""}><span><strong>${escape(item.name)}</strong><small>${escape(item.description)}</small></span></label>`).join("") || escape(t("No tools advertised by the source."))}</div>`,
      async (form) =>
        save(
          group.targets.map((item) =>
            item.name === name
              ? {
                  ...item,
                  allowedTools: tools
                    .filter((_, index) => form[`tool-${index}`] === "on")
                    .map((tool) => tool.name),
                }
              : item,
          ),
        ),
    );
  }
  if (action === "gateway-issue")
    return modal(
      "Issue calling key",
      input("name", "Name", "", 'required maxlength="80"') +
        select(
          "principal",
          "Calling principal",
          option("", t("Current account")) +
            members
              .map((member) => option(member.user.id, member.user.username))
              .join(""),
        ) +
        input("expires", "Expires", "", 'type="datetime-local"') +
        notice(
          t(
            "Keys expire after 30 days unless you choose an earlier or later date, up to 366 days.",
          ),
        ),
      async (form) => {
        const result = await api.request(`${path}/keys`, {
          method: "POST",
          body: {
            name: form.name,
            principalUserId: form.principal,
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
            input("endpoint", "MCP endpoint", view.endpoint, "readonly"),
          async () => {},
          "Done",
        );
        return false;
      },
    );
  if (action === "gateway-revoke")
    return modal(
      "Revoke calling key",
      notice(t("Subsequent requests using this key will be denied.")),
      async () => {
        await api.request(`${path}/keys/${encodeURIComponent(name)}`, {
          method: "DELETE",
        });
        await refresh();
      },
    );
}
