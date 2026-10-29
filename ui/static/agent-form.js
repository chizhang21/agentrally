import { t } from "./i18n.js";
const own = (object, key) => Object.hasOwn(object, key);
const text = (value) =>
  value === undefined || value === null ? "" : String(value);
const checked = (value) => value === true || value === "on";
const same = (left, right) => JSON.stringify(left) === JSON.stringify(right);
function setText(object, key, value) {
  value = text(value).trim();
  if (value) object[key] = value;
  else delete object[key];
}
export function quantity(value) {
  value = text(value).trim();
  if (
    value &&
    !/^\+?(?:\d+(?:\.\d*)?|\.\d+)(?:[numkMGTPE]|[KMGTPE]i|[eE][+-]?\d+)?$/.test(
      value,
    )
  )
    throw new Error(
      t("Use a non-negative quantity, such as 250m, 1, 256Mi or 1Gi"),
    );
  return value;
}
const resourceFields = {
  requestCPU: ["requests", "cpu"],
  requestMemory: ["requests", "memory"],
  limitCPU: ["limits", "cpu"],
  limitMemory: ["limits", "memory"],
};
export function definitionValues(spec = {}) {
  const runtime = spec.container || {};
  const workspace = spec.workspace?.volumeClaimTemplate || {};
  return {
    template: spec.templateRef ? "external" : spec.template || "generic",
    templateRef: spec.templateRef?.name || "",
    agentContainer: spec.agentContainer || "",
    image: runtime.image || "",
    runtimeClassName: runtime.runtimeClassName || "",
    imagePullPolicy: runtime.imagePullPolicy || "",
    prewarmReplicas: text(spec.prewarming?.replicas),
    probeKind: runtime.readinessProbe?.httpGet
      ? "http"
      : runtime.readinessProbe?.tcpSocket
        ? "tcp"
        : runtime.readinessProbe
          ? "keep"
          : "none",
    probePort: text(
      runtime.readinessProbe?.httpGet?.port ||
        runtime.readinessProbe?.tcpSocket?.port ||
        8080,
    ),
    probePath: runtime.readinessProbe?.httpGet?.path || "/ready",
    command: structuredClone(runtime.command || []),
    args: structuredClone(runtime.args || []),
    ports: structuredClone(runtime.ports || []),
    ...Object.fromEntries(
      Object.entries(resourceFields).map(([field, [scope, resource]]) => [
        field,
        text(runtime.resources?.[scope]?.[resource]),
      ]),
    ),
    workspaceEnabled: spec.workspace ? "on" : "",
    workspaceSize:
      workspace.resources?.requests?.storage || (spec.workspace ? "" : "10Gi"),
    workspaceStorageClass:
      workspace.storageClassName === ""
        ? "__none__"
        : workspace.storageClassName || "",
    workspaceAccessModes: (workspace.accessModes || ["ReadWriteOnce"]).join(
      ",",
    ),
    mountPath: spec.workspace?.mountPath || "/workspace",
    readOnly: spec.workspace?.readOnly ? "on" : "",
    modelEnabled: spec.modelProvider ? "on" : "",
    baseURL: spec.modelProvider?.baseURL || "",
    model: spec.modelProvider?.model || "",
    secretName: spec.modelProvider?.apiKeySecretRef?.name || "",
    secretKey: spec.modelProvider?.apiKeySecretRef?.key || "",
    environment:
      spec.container && !spec.templateRef ? environmentRows(spec) : [],
  };
}
function ports(rows) {
  const names = new Set();
  return rows.map((row) => {
    const port = structuredClone(row);
    port.containerPort = Number(port.containerPort);
    if (
      !Number.isInteger(port.containerPort) ||
      port.containerPort < 1 ||
      port.containerPort > 65535
    )
      throw new Error(t("Ports must be whole numbers between 1 and 65535"));
    if (port.protocol && !["TCP", "UDP", "SCTP"].includes(port.protocol))
      throw new Error(t("Select a valid port protocol"));
    if (port.name) {
      if (
        !/^(?=.*[a-z])[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(port.name) ||
        port.name.length > 15 ||
        names.has(port.name)
      )
        throw new Error(
          t("Port names must be unique lowercase names of up to 15 characters"),
        );
      names.add(port.name);
    } else delete port.name;
    return port;
  });
}
// Update only form-owned fields. Unknown/native settings and immutable references survive.
export function definitionSpec(form, group, original) {
  const editing = original !== undefined;
  const spec = structuredClone(original || { agentGroupRef: { name: group } });
  const initial = definitionValues(original);
  const changed = (key) =>
    own(form, key) && (!editing || !same(form[key], initial[key]));
  const value = (key) => (own(form, key) ? form[key] : initial[key]);
  if (editing && spec.agentGroupRef?.name !== group)
    throw new Error(t("The AgentGroup cannot be changed"));
  const source = value("template");
  if (editing && (source === "external") !== !!spec.templateRef)
    throw new Error(t("The template source cannot be changed while editing"));
  if (source === "external") {
    if (!text(value("templateRef")).trim())
      throw new Error(t("Select an existing SandboxTemplate"));
    if (form.environment?.length)
      throw new Error(
        t("Configure environment variables in the referenced SandboxTemplate"),
      );
    if (changed("templateRef"))
      spec.templateRef = {
        ...spec.templateRef,
        name: value("templateRef").trim(),
      };
    if (changed("agentContainer"))
      setText(spec, "agentContainer", value("agentContainer"));
  } else {
    const runtime = spec.container || {};
    if (changed("template")) {
      if (!["generic", "assistant", "coding"].includes(source))
        throw new Error(t("Select a valid built-in template"));
      spec.template = source;
    }
    if (!editing && !spec.template) spec.template = source;
    if (changed("image")) setText(runtime, "image", value("image"));
    if (!runtime.image?.trim())
      throw new Error(t("An Agent image is required"));
    for (const field of ["runtimeClassName", "imagePullPolicy"])
      if (changed(field)) setText(runtime, field, value(field));
    for (const field of ["command", "args"]) {
      if (!changed(field)) continue;
      if (
        !Array.isArray(form[field]) ||
        form[field].some((item) => typeof item !== "string") ||
        (field === "command" && form[field].length && !form[field][0].trim())
      )
        throw new Error(t("Enter a program or argument in each row"));
      if (form[field].length) runtime[field] = structuredClone(form[field]);
      else delete runtime[field];
    }
    if (own(form, "ports") && !same(form.ports, initial.ports)) {
      const nextPorts = ports(form.ports);
      if (!same(nextPorts, initial.ports)) {
        if (nextPorts.length) runtime.ports = nextPorts;
        else delete runtime.ports;
      }
    }
    for (const [field, [scope, resource]] of Object.entries(resourceFields)) {
      if (!changed(field)) continue;
      const next = quantity(form[field]);
      runtime.resources ||= {};
      runtime.resources[scope] ||= {};
      if (next) runtime.resources[scope][resource] = next;
      else delete runtime.resources[scope][resource];
      if (!Object.keys(runtime.resources[scope]).length)
        delete runtime.resources[scope];
      if (!Object.keys(runtime.resources).length) delete runtime.resources;
    }
    spec.container = runtime;
  }
  if (
    ["probeKind", "probePort", "probePath"].some(changed) &&
    source !== "external"
  ) {
    const kind = value("probeKind");
    if (kind === "none") delete spec.container.readinessProbe;
    else if (kind !== "keep") {
      if (!["http", "tcp"].includes(kind))
        throw new Error(t("Select a readiness check"));
      const raw = text(value("probePort"));
      const port = /^\d+$/.test(raw) ? Number(raw) : raw;
      if (
        typeof port === "number"
          ? port < 1 || port > 65535
          : port.length > 15 ||
            !/^(?=.*[a-z])[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(port)
      )
        throw new Error(t("Enter a port number or named port"));
      const probe = (spec.container.readinessProbe ||= {});
      const action =
        kind === "http"
          ? { ...probe.httpGet, port, path: value("probePath") }
          : { ...probe.tcpSocket, port };
      if (kind === "http" && !action.path.startsWith("/"))
        throw new Error(t("Readiness path must start with /"));
      for (const key of ["httpGet", "tcpSocket", "exec", "grpc"])
        delete probe[key];
      probe[kind === "http" ? "httpGet" : "tcpSocket"] = action;
    }
  }
  applyPrivateWorkspace(spec, form, editing);
  if (changed("prewarmReplicas")) {
    if (value("prewarmReplicas") === "") delete spec.prewarming;
    else {
      const replicas = wholeNumber(value("prewarmReplicas"));
      if (
        replicas > 0 &&
        (spec.workspace ||
          (source !== "external" && !spec.container.readinessProbe))
      )
        throw new Error(
          t("Prewarming requires a readiness check and no PVC workspace"),
        );
      spec.prewarming = { ...spec.prewarming, replicas };
    }
  }
  if (
    spec.prewarming?.replicas > 0 &&
    ["workspaceEnabled", "probeKind", "template"].some(changed) &&
    (spec.workspace ||
      (source !== "external" && !spec.container.readinessProbe))
  )
    throw new Error(
      t("Prewarming requires a readiness check and no PVC workspace"),
    );
  if (
    ["modelEnabled", "baseURL", "model", "secretName", "secretKey"].some(
      changed,
    )
  ) {
    const enabled = own(form, "modelEnabled")
      ? checked(form.modelEnabled)
      : !!(value("baseURL") || value("model") || value("secretName"));
    if (!enabled) delete spec.modelProvider;
    else {
      if (
        !["baseURL", "model", "secretName", "secretKey"].every((key) =>
          text(value(key)).trim(),
        )
      )
        throw new Error(
          t("Model provider requires URL, model, Secret and key"),
        );
      let url;
      try {
        url = new URL(value("baseURL"));
      } catch {
        /* handled below */
      }
      if (!url || !["http:", "https:"].includes(url.protocol))
        throw new Error(t("Enter an HTTP or HTTPS provider URL"));
      spec.modelProvider = {
        ...spec.modelProvider,
        baseURL: value("baseURL"),
        model: value("model"),
        apiKeySecretRef: {
          ...spec.modelProvider?.apiKeySecretRef,
          name: value("secretName"),
          key: value("secretKey"),
        },
      };
    }
  }
  if (
    own(form, "environment") &&
    source !== "external" &&
    (!editing || !same(form.environment, initial.environment))
  )
    applyEnvironment(spec, form.environment);
  return spec;
}

// Shared storage editing owns only workspace fields, independently of resource kind.
function applyPrivateWorkspace(spec, form, editing) {
  const initial = definitionValues({ workspace: spec.workspace });
  const changed = (key) =>
    own(form, key) && (!editing || !same(form[key], initial[key]));
  const value = (key) => (own(form, key) ? form[key] : initial[key]);
  if (
    [
      "workspaceEnabled",
      "workspaceSize",
      "workspaceStorageClass",
      "workspaceAccessModes",
      "mountPath",
      "readOnly",
    ].some(changed)
  ) {
    if (!checked(value("workspaceEnabled"))) delete spec.workspace;
    else {
      const creating =
        !spec.workspace?.volumeClaimTemplate ||
        !editing ||
        changed("workspaceEnabled");
      spec.workspace ||= {};
      delete spec.workspace.claimName;
      const pvc = (spec.workspace.volumeClaimTemplate ||= {});
      if (creating || changed("workspaceSize")) {
        const size = quantity(value("workspaceSize"));
        if (!size || parseFloat(size) <= 0)
          throw new Error(
            t("Workspace size must be a positive quantity, such as 10Gi"),
          );
        pvc.resources ||= {};
        pvc.resources.requests ||= {};
        pvc.resources.requests.storage = size;
      }
      if (creating || changed("workspaceStorageClass")) {
        const storageClass = value("workspaceStorageClass");
        if (storageClass === "__none__") pvc.storageClassName = "";
        else if (storageClass) pvc.storageClassName = storageClass;
        else delete pvc.storageClassName;
      }
      if (creating || changed("workspaceAccessModes")) {
        const modes = value("workspaceAccessModes").split(",");
        if (
          !modes.length ||
          modes.some(
            (mode) =>
              ![
                "ReadWriteOnce",
                "ReadWriteMany",
                "ReadOnlyMany",
                "ReadWriteOncePod",
              ].includes(mode),
          ) ||
          new Set(modes).size !== modes.length
        )
          throw new Error(t("Select a valid workspace access mode"));
        pvc.accessModes = modes;
      }
      if (creating || changed("mountPath"))
        spec.workspace.mountPath = value("mountPath") || "/workspace";
      const path = spec.workspace.mountPath;
      if (
        !path.startsWith("/") ||
        path === "/" ||
        path.includes("\0") ||
        path
          .slice(1)
          .split("/")
          .some((part) => !part || part === "." || part === "..")
      )
        throw new Error(
          t("Use a clean absolute mount path below /, such as /workspace"),
        );
      if (creating || changed("readOnly"))
        spec.workspace.readOnly = checked(value("readOnly"));
    }
  }
}

export const quotaFields = {
  quotaAgents: ["count/agentinstances.arally.io", "Maximum AgentInstances"],
  quotaRequestCPU: ["requests.cpu", "Total CPU requests"],
  quotaRequestMemory: ["requests.memory", "Total memory requests"],
  quotaLimitCPU: ["limits.cpu", "Total CPU limits"],
  quotaLimitMemory: ["limits.memory", "Total memory limits"],
  quotaPVCs: ["persistentvolumeclaims", "Maximum workspace volumes"],
  quotaStorage: ["requests.storage", "Storage quota"],
};
export function groupValues(spec = {}) {
  const http = spec.interactionDefaults?.httpRoute;
  return {
    podSecurity: spec.podSecurity || "Restricted",
    prewarmReplicas: text(spec.prewarming?.replicas),
    prewarmBudget: text(spec.prewarming?.maxTotalReplicas),
    ...Object.fromEntries(
      Object.entries(quotaFields).map(([field, [resource]]) => [
        field,
        text(spec.quota?.hard?.[resource]),
      ]),
    ),
    httpEnabled: http ? "on" : "",
    domain: http?.domain || "",
    gatewayName: http?.gatewayRef?.name || "",
    gatewayNamespace: http?.gatewayRef?.namespace || "",
    listener: http?.gatewayRef?.sectionName || "",
  };
}
export function groupSpec(form, original) {
  const spec = structuredClone(original);
  const initial = groupValues(original);
  const changed = (key) => own(form, key) && !same(form[key], initial[key]);
  const value = (key) => (own(form, key) ? form[key] : initial[key]);
  if (["prewarmReplicas", "prewarmBudget"].some(changed)) {
    if (value("prewarmReplicas") === "") delete spec.prewarming;
    else {
      spec.prewarming = {
        ...spec.prewarming,
        replicas: wholeNumber(value("prewarmReplicas")),
      };
      if (value("prewarmBudget") === "")
        delete spec.prewarming.maxTotalReplicas;
      else
        spec.prewarming.maxTotalReplicas = wholeNumber(value("prewarmBudget"));
    }
  }
  if (changed("podSecurity")) {
    if (!["Restricted", "Baseline"].includes(form.podSecurity))
      throw new Error(t("Select a valid Pod security level"));
    spec.podSecurity = form.podSecurity;
  }
  for (const [field, [resource]] of Object.entries(quotaFields)) {
    if (!changed(field)) continue;
    const next = quantity(form[field]);
    if (
      ["quotaAgents", "quotaPVCs"].includes(field) &&
      next &&
      !/^\d+$/.test(next)
    )
      throw new Error(t("Resource counts must be non-negative whole numbers"));
    spec.quota ||= {};
    spec.quota.hard ||= {};
    if (next) spec.quota.hard[resource] = next;
    else delete spec.quota.hard[resource];
    if (!Object.keys(spec.quota.hard).length) delete spec.quota.hard;
    if (!Object.keys(spec.quota).length) delete spec.quota;
  }
  if (
    [
      "httpEnabled",
      "domain",
      "gatewayName",
      "gatewayNamespace",
      "listener",
    ].some(changed)
  ) {
    spec.interactionDefaults ||= {};
    if (!checked(value("httpEnabled")))
      delete spec.interactionDefaults.httpRoute;
    else {
      const http = (spec.interactionDefaults.httpRoute ||= {});
      if (changed("domain")) setText(http, "domain", value("domain"));
      if (["gatewayName", "gatewayNamespace", "listener"].some(changed)) {
        if (!value("gatewayName")) {
          if (value("gatewayNamespace") || value("listener"))
            throw new Error(
              t("Enter a Gateway name when setting its namespace or listener"),
            );
          delete http.gatewayRef;
        } else {
          http.gatewayRef ||= {};
          http.gatewayRef.name = value("gatewayName");
          setText(http.gatewayRef, "namespace", value("gatewayNamespace"));
          setText(http.gatewayRef, "sectionName", value("listener"));
        }
      }
    }
    if (!Object.keys(spec.interactionDefaults).length)
      delete spec.interactionDefaults;
  }
  return spec;
}
function agentRuntime(spec) {
  if (!spec.container || spec.templateRef)
    throw new Error(
      t("Configure environment variables in the referenced SandboxTemplate"),
    );
  return spec.container;
}
export function environmentVariables(rows) {
  const names = new Set();
  return rows.map((row) => {
    const name = row.name;
    if (!name || !/^[\x20-\x7E]+$/.test(name) || name.includes("="))
      throw new Error(
        t(
          "Environment variable names must be printable ASCII and cannot contain =",
        ),
      );
    if (names.has(name))
      throw new Error(t("Environment variable names must be unique"));
    names.add(name);
    if (row.source === "native") return structuredClone(row.original);
    if (row.source === "secret") {
      if (!row.secretName || !row.secretKey)
        throw new Error(
          t("Select a Secret and key for each Secret environment variable"),
        );
      const ref = { name: row.secretName, key: row.secretKey };
      if (row.optional !== undefined) ref.optional = row.optional;
      return { name, valueFrom: { secretKeyRef: ref } };
    }
    return { name, value: row.value ?? "" };
  });
}
export function environmentRows(spec) {
  return (agentRuntime(spec).env || []).map((variable) => {
    const ref = variable.valueFrom?.secretKeyRef;
    if (ref)
      return {
        name: variable.name,
        source: "secret",
        secretName: ref.name,
        secretKey: ref.key,
        optional: ref.optional,
      };
    if (variable.valueFrom)
      return {
        name: variable.name,
        source: "native",
        original: structuredClone(variable),
      };
    return {
      name: variable.name,
      source: "value",
      value: variable.value ?? "",
    };
  });
}
export function applyEnvironment(spec, rows) {
  const env = environmentVariables(rows);
  const reserved = new Set([
    ...(spec.modelProvider
      ? ["OPENAI_BASE_URL", "AGENTRALLY_MODEL_NAME", "OPENAI_API_KEY"]
      : []),
    ...(spec.workspace ? ["AGENTRALLY_WORKSPACE_PATH"] : []),
  ]);
  if (env.some((item) => reserved.has(item.name)))
    throw new Error(
      t(
        "Model provider and workspace environment variables are managed by their configuration",
      ),
    );
  const container = agentRuntime(spec);
  container.env = env;
  if (!container.env.length) delete container.env;
  return spec;
}
export function replacement(resource, spec = resource.spec) {
  return { resourceVersion: resource.metadata.resourceVersion, spec };
}
export function conditionState(resource, type = "Ready") {
  const value = resource.status?.conditions?.find(
    (condition) => condition.type === type,
  );
  return value && value.observedGeneration === resource.metadata.generation
    ? value.status
    : "Unknown";
}

export function instanceValues(spec = {}) {
  const workspace = definitionValues({ workspace: spec.workspace });
  return {
    ...workspace,
    definitionName: spec.definitionRef?.name || "",
    revision: spec.revision || "",
    workspaceSource: spec.workspace?.persistence
      ? "persistent"
      : spec.workspace?.existingClaimRef
        ? "existing"
        : spec.workspace
          ? "private"
          : "inherit",
    existingClaimName: spec.workspace?.existingClaimRef?.name || "",
    createOnly: "",
    retentionSeconds: text(
      spec.workspace?.persistence?.retentionSeconds ?? 86400,
    ),
  };
}
export function instanceSpec(form, group, original) {
  const spec = structuredClone(original || { agentGroupRef: { name: group } });
  if (spec.agentGroupRef?.name !== group)
    throw new Error(t("The AgentGroup cannot be changed"));
  const initial = instanceValues(original);
  const value = (key) => (own(form, key) ? form[key] : initial[key]);
  const changed = (key) =>
    own(form, key) && (!original || !same(form[key], initial[key]));
  const name = text(value("definitionName")).trim();
  if (!name) throw new Error(t("Select an AgentDefinition"));
  if (changed("definitionName"))
    spec.definitionRef = { ...spec.definitionRef, name };
  if (!original)
    spec.operatingMode = checked(form.createOnly) ? "Suspended" : "Running";
  if (changed("revision")) {
    const revision = text(value("revision")).trim();
    if (revision && !/^[a-f0-9]{64}$/.test(revision))
      throw new Error(t("Revision must be a published 64-character hash"));
    setText(spec, "revision", revision);
  }
  const source = value("workspaceSource");
  const fields = [
    "workspaceSource",
    "existingClaimName",
    "workspaceSize",
    "workspaceStorageClass",
    "workspaceAccessModes",
    "mountPath",
    "readOnly",
    "retentionSeconds",
  ];
  if (
    original?.workspace?.persistence &&
    (fields.some(changed) || changed("definitionName") || changed("revision"))
  )
    throw new Error(
      t(
        "Persistent workspace settings and the accepted template are immutable",
      ),
    );
  if (original && !original.workspace?.persistence && source === "persistent")
    throw new Error(t("Persistence must be selected when creating the Agent"));
  if (fields.some(changed)) {
    if (source === "inherit") delete spec.workspace;
    else if (source === "existing") {
      const claim = text(value("existingClaimName")).trim();
      if (!claim) throw new Error(t("Select an existing PVC"));
      spec.workspace = {
        ...spec.workspace,
        existingClaimRef: { ...spec.workspace?.existingClaimRef, name: claim },
        mountPath: value("mountPath") || "/workspace",
        readOnly: checked(value("readOnly")),
      };
      delete spec.workspace.volumeClaimTemplate;
    } else if (["private", "persistent"].includes(source)) {
      const originalWorkspace = structuredClone(spec.workspace);
      if (originalWorkspace) {
        delete originalWorkspace.existingClaimRef;
        delete originalWorkspace.exclusive;
      }
      const workspaceSpec = originalWorkspace
        ? { workspace: originalWorkspace }
        : {};
      applyPrivateWorkspace(
        workspaceSpec,
        {
          ...Object.fromEntries(
            fields
              .filter(
                (k) => k !== "workspaceSource" && k !== "existingClaimName",
              )
              .map((key) => [key, value(key)]),
          ),
          workspaceEnabled: "on",
        },
        true,
      );
      spec.workspace = workspaceSpec.workspace;
      if (source === "persistent")
        spec.workspace.persistence = {
          retentionSeconds: wholeNumber(value("retentionSeconds"), 31536000),
        };
    } else throw new Error(t("Select a workspace source"));
    if (spec.workspace) {
      const path = spec.workspace.mountPath;
      if (
        !path.startsWith("/") ||
        path === "/" ||
        path.includes("\0") ||
        path
          .slice(1)
          .split("/")
          .some((x) => !x || x === "." || x === "..")
      )
        throw new Error(
          t("Use a clean absolute mount path below /, such as /workspace"),
        );
    }
  }
  return spec;
}
function wholeNumber(value, max = 2147483647) {
  if (!/^\d+$/.test(String(value)) || Number(value) > max)
    throw new Error(
      t("Enter a non-negative whole number within the allowed range"),
    );
  return Number(value);
}

export function upgradeSpec(resource, revision) {
  if (resource.spec.workspace?.persistence)
    throw new Error(
      t(
        "Persistent workspaces pin the initial template revision; upgrades are unavailable",
      ),
    );
  if (!/^[a-f0-9]{64}$/.test(revision))
    throw new Error(t("Revision must be a published 64-character hash"));
  return {
    ...structuredClone(resource.spec),
    revision,
    restartToken: crypto.randomUUID(),
  };
}
export function instanceState(resource) {
  if (resource.metadata.deletionTimestamp) return "Deleting";
  if (conditionState(resource, "Expired") === "True") return "Expired";
  if (
    resource.spec.operatingMode === "Suspended" &&
    !resource.status?.sandboxName
  )
    return "Not started";
  if (conditionState(resource, "Suspended") === "True") return "Suspended";
  if (resource.spec.operatingMode === "Suspended") return "Suspending";
  if (conditionState(resource) === "True") return "Running";
  if (resource.status?.timings?.suspendedAt) return "Resuming";
  return conditionState(resource) === "False" ? "Not ready" : "Starting";
}
