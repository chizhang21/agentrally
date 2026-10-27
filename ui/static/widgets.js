import { t } from "./i18n.js";
export const escape = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
export function icon(name) {
  const paths = {
    overview: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
    clusters: "M4 3h16v5H4zM4 10h16v5H4zM4 17h16v4H4z",
    users:
      "M8 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8M2 21v-3a6 6 0 0 1 12 0v3M16 3a4 4 0 0 1 0 8M17 15a5 5 0 0 1 5 5v1",
    agentGroups: "M3 6h7l2 2h9v12H3z",
    agents: "M5 7h14v13H5zM9 11h.01M15 11h.01M9 16h6M12 3v4M2 11h3M19 11h3",
    storages:
      "M4 5c0-3 16-3 16 0v14c0 3-16 3-16 0zM4 5c0 3 16 3 16 0M4 12c0 3 16 3 16 0",
    secrets: "M9 15a6 6 0 1 1 4-4l8 8-3 3-2-2-2 2-3-3",
    operations: "M5 3h14v18H5zM8 7h8M8 12h8M8 17h5",
    catalog: "M3 4h7v7H3zM14 4h7v7h-7zM3 15h7v6H3zM14 15h7v6h-7z",
    settings:
      "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M5 19l2-2M17 7l2-2",
    search: "M10 3a7 7 0 1 0 0 14 7 7 0 0 0 0-14M15 15l6 6",
    arrow: "M9 5l7 7-7 7",
    bell: "M5 17h14l-2-4V8a5 5 0 0 0-10 0v5zM10 21h4",
    plus: "M12 5v14M5 12h14",
    menu: "M3 5h18M3 12h18M3 19h18",
    external: "M14 3h7v7M21 3l-11 11M10 3H3v18h18v-7",
    check: "M5 12l4 4L19 6",
    gateway: "M4 4h6v6H4zM14 14h6v6h-6zM7 10v7h7M14 7h6M17 4v6",
    code: "m8 6-6 6 6 6M16 6l6 6-6 6M14 3l-4 18",
    identity:
      "M12 2 3 6v6c0 5 9 10 9 10s9-5 9-10V6zM9 11a3 3 0 0 1 6 0M8 17v-2a4 4 0 0 1 8 0v2",
  };
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${paths[name] || paths.overview}"/></svg>`;
}
export const link = (url, text, className = "") =>
  `<a href="${escape(url)}" data-link class="${className}">${escape(text)}</a>`;
export function empty(title, message, action = "") {
  return `<div class="empty-state">${icon("agentGroups")}<h2>${escape(title)}</h2><p>${escape(message)}</p>${action}</div>`;
}
export function card(title, body, action = "", className = "") {
  return `<section class="card ${className}"><div class="card-heading"><h2>${escape(title)}</h2>${action}</div>${body}</section>`;
}
export function details(fields) {
  return `<dl class="details">${fields.map(([key, value]) => `<div><dt>${escape(key)}</dt><dd>${value ?? '<span class="muted">—</span>'}</dd></div>`).join("")}</dl>`;
}
export function code(value) {
  return `<code>${escape(value || "—")}</code>`;
}
export function notice(text, tone = "info") {
  return `<div class="notice ${tone}">${escape(text)}</div>`;
}
export function table(headings, rows) {
  return rows.length
    ? `<div class="table-scroll"><table><thead><tr>${headings.map((heading) => `<th>${escape(t(heading))}</th>`).join("")}</tr></thead><tbody>${rows.map((cells) => `<tr>${cells.map((cell) => `<td>${cell}</td>`).join("")}</tr>`).join("")}</tbody></table></div>`
    : empty(t("No resources yet"), t("Resources appear here after creation."));
}
export function tabs(items, selected) {
  return `<nav class="tabs" aria-label="${t("Detail sections")}">${items.map(([name, href, text]) => link(href, text || name, name === selected ? "active" : "")).join("")}</nav>`;
}
