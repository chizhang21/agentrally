import { t, translateMessage } from "./i18n.js";
export class APIError extends Error {
  constructor(status, payload) {
    super(
      payload?.error?.message
        ? translateMessage(payload.error.message)
        : t("Request failed ({status})", { status }),
    );
    this.status = status;
    this.code = payload?.error?.code;
  }
}
export class AgentRallyClient {
  constructor(fetcher = globalThis.fetch.bind(globalThis)) {
    this.fetcher = fetcher;
  }
  async request(
    path,
    { method = "GET", body, headers = {}, text = false, signal } = {},
  ) {
    if (this.csrfToken)
      headers = { "X-CSRF-Token": this.csrfToken, ...headers };
    if (body !== undefined)
      headers = { "Content-Type": "application/json", ...headers };
    const options = {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: "no-store",
    };
    const response = await this.fetcher(path, {
      ...options,
      signal: signal
        ? AbortSignal.any([signal, AbortSignal.timeout(15000)])
        : AbortSignal.timeout(15000),
    });
    if (!response.ok) {
      let payload;
      try {
        payload = await response.json();
      } catch {}
      if (response.status === 401 && !path.startsWith("/v1/auth/"))
        this.onUnauthenticated?.();
      throw new APIError(response.status, payload);
    }
    if (response.status === 204) return;
    return text ? response.text() : response.json();
  }
  groupPath(cluster, name) {
    return `/v1/clusters/${encodeURIComponent(cluster)}/agent-groups${name ? `/${encodeURIComponent(name)}` : ""}`;
  }
  definitionPath(cluster, group, name) {
    return `${this.groupPath(cluster, group)}/definitions${name ? `/${encodeURIComponent(name)}` : ""}`;
  }
  instancePath(cluster, group, name) {
    return `${this.groupPath(cluster, group)}/instances${name ? `/${encodeURIComponent(name)}` : ""}`;
  }
}
