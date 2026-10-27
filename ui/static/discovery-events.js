import { t, localeTag } from "./i18n.js";
import { card, code, empty, escape } from "./widgets.js";

// Conditions retain the latest transition per type, not a historical event log.
export function renderDiscoveryEvents(reports = []) {
  const events = reports.flatMap((report) =>
    (report.status?.conditions || []).map((condition) => {
      const timestamp = Date.parse(condition.lastTransitionTime);
      const current =
        Number.isInteger(report.metadata?.generation) &&
        condition.observedGeneration === report.metadata.generation;
      return {
        ...condition,
        source: report.metadata?.name || "—",
        generation: report.metadata?.generation,
        current,
        timestamp: Number.isFinite(timestamp) ? timestamp : null,
      };
    }),
  );
  events.sort(
    (a, b) =>
      (b.timestamp ?? -Infinity) - (a.timestamp ?? -Infinity) ||
      a.source.localeCompare(b.source) ||
      (a.type || "").localeCompare(b.type || ""),
  );
  const content = events.length
    ? `<ol class="discovery-events">${events
        .map((event) => {
          const status = event.current ? event.status : "Unknown";
          const [tone, label] =
            status === "True"
              ? ["good", "Normal"]
              : status === "False"
                ? ["warn", "Warning"]
                : ["neutral", "Unknown"];
          const time =
            event.timestamp === null
              ? `<span class="muted">${escape(t("Time unavailable"))}</span>`
              : `<time datetime="${escape(event.lastTransitionTime)}" title="${escape(event.lastTransitionTime)}">${escape(new Intl.DateTimeFormat(localeTag(), { dateStyle: "medium", timeStyle: "medium" }).format(event.timestamp))}</time>`;
          return `<li class="discovery-event"><div class="event-heading"><span class="status ${tone}">${escape(t(label))}</span><strong>${code(event.type)}</strong>${time}</div><p class="event-reason">${escape(event.reason)}</p><p class="event-message">${escape(event.message)}</p><p class="subtext">${escape(t("Source"))}: ${code(`ClusterCapabilities/${event.source}`)}</p>${event.current ? "" : `<p class="subtext">${escape(t("Observed generation {observed} / current {current}", { observed: event.observedGeneration ?? "—", current: event.generation ?? "—" }))}</p>`}</li>`;
        })
        .join("")}</ol>`
    : empty(
        t("No discovery events"),
        t(
          "Discovery updates appear here when the cluster publishes conditions.",
        ),
      );
  return card(
    t("Discovery events"),
    `<div class="card-body"><p class="summary-note">${escape(t("Latest transition for each discovery condition. This is a current snapshot, not a complete event history."))}</p></div>${content}`,
    "",
    "discovery-events-card",
  );
}
