import { t } from "./i18n.js";
import { card, code, details, escape, link, notice, table } from "./widgets.js";
import { groupURL } from "./router.js";

export function featureStatus(feature) {
  const label = !feature
    ? "Unavailable"
    : feature.enabled
      ? "Enabled"
      : "Disabled";
  return `<span class="status ${feature?.enabled ? "good" : "neutral"}">${escape(t(label))}</span>`;
}

export function integrationSummary(title, feature, description, href) {
  return card(
    t(title),
    `<div class="card-body"><p>${escape(t(description))}</p>${details([
      [t("Installation status"), featureStatus(feature)],
      ...(feature?.publicURL
        ? [[t("Public URL"), code(feature.publicURL)]]
        : []),
    ])}${href ? link(href, t("Open settings"), "primary-link") : ""}</div>`,
    "",
    "integration-card",
  );
}

export function renderAuthentication(config, administrator) {
  const oidc = config?.oidc;
  return (
    `<div class="integration-grid">` +
    card(
      t("Single sign-on (OIDC)"),
      `<div class="card-body"><p>${escape(t(oidc ? "Single sign-on is available on the sign-in page." : "Single sign-on is disabled for this installation. The sign-in page therefore shows local accounts only."))}</p>${details(
        [
          [
            t("Installation status"),
            featureStatus(config ? { enabled: Boolean(oidc) } : null),
          ],
          ...(oidc ? [[t("Identity provider"), escape(oidc.displayName)]] : []),
        ],
      )}</div>`,
      "",
      "integration-card",
    ) +
    card(
      t("Local accounts"),
      details([
        [t("Password sign-in"), escape(t("Enabled"))],
        [
          t("Self-registration"),
          featureStatus(
            config ? { enabled: config.registrationEnabled } : null,
          ),
        ],
      ]),
    ) +
    `</div>` +
    (administrator
      ? card(
          t("OIDC installation settings"),
          notice(
            t(
              "Configure the identity provider when installing or upgrading AgentRally. Credentials stay in a Kubernetes Secret.",
            ),
          ) +
            table(
              ["Installation parameter", "Purpose"],
              [
                [
                  code("backend.auth.oidc.enabled"),
                  escape(t("Enable single sign-on")),
                ],
                [
                  code("backend.auth.oidc.issuerURL"),
                  escape(t("Identity provider issuer URL")),
                ],
                [
                  code("backend.auth.oidc.clientID"),
                  escape(t("OIDC client ID")),
                ],
                [
                  code("backend.auth.oidc.existingSecret"),
                  escape(t("Secret containing the client secret")),
                ],
                [
                  code("backend.auth.oidc.displayName"),
                  escape(t("Provider name on the sign-in button")),
                ],
              ],
            ) +
            details([
              [
                t("Callback URL"),
                code(new URL("/v1/auth/oidc/callback", location.origin).href),
              ],
            ]),
        )
      : notice(t("Ask a platform administrator to configure single sign-on.")))
  );
}

export function renderToolDirectory(config, groups, clusters) {
  return (
    integrationSummary(
      "Tool gateway",
      config?.toolGateway,
      "Connect HTTP MCP services in an AgentGroup, select allowed tools and issue scoped calling keys.",
    ) +
    notice(
      t(
        "Installation enables the gateway component. Each AgentGroup controls its own sources, tools and calling keys.",
      ),
    ) +
    card(
      t("AgentGroup tool access"),
      table(
        ["AgentGroup", "Cluster", "Role", "Actions"],
        groups.map((view) => [
          link(
            groupURL(view.clusterId, view.resource.metadata.name),
            view.resource.metadata.name,
          ),
          escape(
            clusters.find((c) => c.id === view.clusterId)?.name ||
              view.clusterId,
          ),
          escape(t(view.role)),
          link(
            groupURL(
              view.clusterId,
              view.resource.metadata.name,
              "tool-gateway",
            ),
            t("Configure tool access"),
          ),
        ]),
      ),
      "",
      "tool-directory",
    )
  );
}

export function renderPlatformInformation(config, authentication) {
  return (
    notice(
      t(
        "AgentRally connects clusters, translates requests and provides access control. Operator manages execution and workspaces.",
      ),
    ) +
    `<div class="integration-grid">` +
    integrationSummary(
      "Native Agent management",
      { enabled: true },
      "Manage AgentGroups, Agent templates, Agents and workspaces.",
      "/agent-groups",
    ) +
    integrationSummary(
      "Tool gateway",
      config?.toolGateway,
      "Connect MCP tools.",
      config?.toolGateway?.enabled ? "/tool-gateways" : "",
    ) +
    integrationSummary(
      "SDK access",
      config?.e2b,
      "E2B-compatible SDK bindings and calling keys.",
      config?.e2b?.enabled ? "/sdk-access" : "",
    ) +
    integrationSummary(
      "Single sign-on (OIDC)",
      authentication ? { enabled: Boolean(authentication.oidc) } : null,
      "Identity provider and local account sign-in.",
      "/authentication",
    ) +
    `</div>`
  );
}
