import { t } from "./i18n.js";
import { card, code, details, escape, notice, table } from "./widgets.js";

const workspaceKeys = ["agentrally-workspace"];

export const workspaceAccessModes = [
  ["ReadWriteOnce", "Single-node read/write (ReadWriteOnce)"],
  ["ReadWriteMany", "Multi-node read/write (ReadWriteMany)"],
  ["ReadOnlyMany", "Multi-node read only (ReadOnlyMany)"],
  ["ReadWriteOncePod", "Single-Pod read/write (ReadWriteOncePod)"],
];

// A Definition's current spec cannot describe a different published revision.
export function instanceStorage(instance, definition) {
  const spec = instance.spec || {};
  const status = instance.status || {};
  const binding = status.definition;
  const revision = binding?.revision || spec.revision;
  const ready = definition?.status?.conditions?.find((x) => x.type === "Ready");
  const knownDefinition =
    definition &&
    spec.definitionRef?.name === definition.metadata.name &&
    (!binding ||
      (binding.name === definition.metadata.name &&
        (!binding.uid || binding.uid === definition.metadata.uid))) &&
    (!revision || revision === definition.status?.currentRevision) &&
    ready?.status === "True" &&
    ready.observedGeneration === definition.metadata.generation;
  const workspace =
    spec.workspace ||
    (knownDefinition && definition.spec.workspace) ||
    undefined;
  const source = spec.workspace
    ? "instance"
    : knownDefinition
      ? "definition"
      : "unknown";
  const kind = workspace?.persistence
    ? "persistent"
    : workspace?.existingClaimRef
      ? "existing"
      : workspace?.volumeClaimTemplate
        ? "private"
        : !knownDefinition
          ? "unknown"
          : definition.spec.templateRef
            ? "template"
            : "none";
  const reportedClaim =
    workspaceKeys.map((key) => status.volumeClaims?.[key]).find(Boolean) ||
    status.workspace?.claimName;
  return {
    kind,
    source,
    workspace,
    claimName: reportedClaim || workspace?.existingClaimRef?.name,
    reported: !!reportedClaim,
    volumes: Object.entries(status.volumeClaims || {}).filter(
      ([name]) => !workspaceKeys.includes(name),
    ),
  };
}

export function storageClassName(spec = {}) {
  return spec.storageClassName === ""
    ? t("No StorageClass (manual provisioning)")
    : spec.storageClassName || t("Cluster default StorageClass");
}

const storageTypes = {
  private: "Automatic private PVC",
  persistent: "Retained workspace (preview)",
  existing: "Existing PVC (retained)",
  none: "No persistent workspace configured",
  template: "Managed by SandboxTemplate",
  unknown: "Configuration unavailable",
};

function storageBody(view, { pvcs, preview = false, namespace, error } = {}) {
  const { workspace, kind, claimName } = view;
  const pvc = pvcs?.find((x) => x.name === claimName);
  const claimSpec = ["private", "persistent"].includes(kind)
    ? workspace.volumeClaimTemplate
    : pvc?.spec;
  const rows = [
    [t("Storage type"), escape(t(storageTypes[kind]))],
    [
      t("Configuration source"),
      escape(
        t(
          view.source === "instance"
            ? "Instance settings"
            : view.source === "definition"
              ? "Use definition default"
              : "Configuration unavailable",
        ),
      ),
    ],
  ];
  if (workspace) {
    rows.push(
      [t("Container mount path"), code(workspace.mountPath)],
      [
        t("Mount access"),
        escape(t(workspace.readOnly ? "Read only" : "Read and write")),
      ],
    );
    if (["private", "persistent"].includes(kind) || pvc) {
      rows.push(
        [
          t("Requested capacity"),
          code(claimSpec?.resources?.requests?.storage),
        ],
        [t("StorageClass"), code(storageClassName(claimSpec))],
        [
          t("PVC access mode"),
          escape(
            claimSpec?.accessModes
              ?.map((mode) =>
                t(
                  workspaceAccessModes.find(([name]) => name === mode)?.[1] ||
                    mode,
                ),
              )
              .join(", ") || "—",
          ),
        ],
      );
    }
  }
  const allocation = [];
  if (claimName || ["private", "persistent", "existing"].includes(kind)) {
    allocation.push([
      t("Workspace PVC"),
      claimName
        ? code(claimName)
        : escape(t(preview ? "Created on allocation" : "Not allocated")),
    ]);
    if (namespace) allocation.push([t("PVC namespace"), code(namespace)]);
    if (!preview) {
      allocation.push([
        t("PVC status"),
        escape(
          pvc?.deleting ? t("Deleting") : t(pvc?.status?.phase || "Unknown"),
        ),
      ]);
      if (pvc?.spec && ["private", "persistent"].includes(kind))
        allocation.push([
          t("PVC StorageClass"),
          code(storageClassName(pvc.spec)),
        ]);
      if (pvc?.status?.capacity?.storage)
        allocation.push([
          t("Provisioned capacity"),
          code(pvc.status.capacity.storage),
        ]);
      allocation.push([
        t("Allocation observation"),
        escape(
          t(
            view.reported
              ? "PVC reference reported by Operator"
              : "No allocation reported",
          ),
        ),
      ]);
    } else if (kind === "existing") {
      allocation.push([
        t("PVC status"),
        escape(
          pvc?.deleting ? t("Deleting") : t(pvc?.status?.phase || "Unknown"),
        ),
      ]);
    }
  }
  const essential = rows.filter(([label]) =>
    [
      t("Storage type"),
      t("Container mount path"),
      t("Mount access"),
      t("Requested capacity"),
    ].includes(label),
  );
  let body = details(essential);
  const technical = [
    ...rows.filter((row) => !essential.includes(row)),
    ...allocation,
  ];
  if (!preview && technical.length)
    body += `<details id="storage-allocation" class="detail-options"><summary>${escape(t("Storage allocation details"))}</summary>${details(technical)}</details>`;
  if (error)
    body += notice(
      t("Unable to read PVC details: {message}", { message: error }),
      "warn",
    );
  if (kind === "unknown")
    body += notice(
      t(
        "The accepted or selected template revision is unavailable here. The latest template's storage settings may differ; its mount path is not shown.",
      ),
      "warn",
    );
  else if (kind === "none")
    body += notice(
      t(
        "Configure a private workspace in the Agent template, or select an existing PVC on the Agent. Files in the container filesystem may be lost when execution is replaced.",
      ),
    );
  else if (kind === "template")
    body += notice(
      t(
        "Storage and mount paths are managed in the referenced SandboxTemplate. Reported PVC names do not identify their container mount paths.",
      ),
    );
  if (workspace) {
    body += notice(
      t(
        "Write files that must persist under {path}. Files elsewhere in the container are outside this workspace.",
        { path: workspace.mountPath || t("Container mount path") },
      ),
    );
    body += `<div class="storage-lifecycle">${details([
      [
        t("Suspend / resume"),
        escape(
          t("Keeps the same PVC; lifetime and cleanup policies still apply."),
        ),
      ],
      [
        t("Restart (replace execution)"),
        escape(
          t(
            ["existing", "persistent"].includes(kind)
              ? "Reuses the existing PVC and its data."
              : "Creates a new private PVC. Data in the previous execution's PVC is not carried over.",
          ),
        ),
      ],
      [
        t("Execution cleanup / Agent deletion"),
        escape(
          t(
            kind === "persistent"
              ? "Workspace and data are retained. Recovery and automatic cleanup are unavailable."
              : kind === "existing"
                ? "Existing PVC is retained and remains externally managed."
                : "Private PVC is deleted with its execution. Expiry cleanup follows the lifecycle policy.",
          ),
        ),
      ],
    ])}</div>`;
    if (kind === "persistent")
      body += notice(
        t(
          "Persistence is immutable. The initial template revision stays pinned. Requested retention: {seconds}s; no cleanup countdown is active.",
          { seconds: workspace.persistence.retentionSeconds },
        ),
        "warn",
      );
  }
  if (view.volumes?.length)
    body += `<div class="storage-volumes"><h3>${escape(t("Other template volumes"))}</h3>${table(
      ["Volume", "PVC", "Container mount path"],
      view.volumes.map(([name, claim]) => [
        code(name),
        code(claim),
        escape(t("Managed by SandboxTemplate")),
      ]),
    )}</div>`;
  return body;
}

export function renderInstanceStorage(instance, definition, options = {}) {
  const view = instanceStorage(instance, definition);
  const body = storageBody(view, {
    namespace: instance.metadata?.namespace,
    ...options,
  });
  return options.preview
    ? body
    : card(t("Persistent storage"), body, "", "storage-card");
}

export function renderDefinitionStorage(definition, { preview = false } = {}) {
  const workspace = definition.spec.workspace;
  const view = {
    workspace,
    kind: workspace
      ? "private"
      : definition.spec.templateRef
        ? "template"
        : "none",
    source: "definition",
  };
  const body = storageBody(view, { preview: true });
  return preview
    ? body
    : card(t("Persistent storage default"), body, "", "storage-card");
}
