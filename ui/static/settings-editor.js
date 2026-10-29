import { t } from "./i18n.js";
import { escape, notice } from "./widgets.js";
import {
  definitionValues,
  instanceValues,
  groupValues,
  quotaFields,
} from "./agent-form.js";
import { EnvironmentEditor } from "./env-editor.js";
import {
  renderDefinitionStorage,
  renderInstanceStorage,
  workspaceAccessModes,
} from "./storage.js";

const field = (name, title, value = "", attrs = "") =>
  `<label for="settings-${name}">${escape(t(title))}</label><input id="settings-${name}" name="${name}" value="${escape(value)}" ${attrs}>`;
const options = (values, selected) =>
  values
    .map(
      ([value, label]) =>
        `<option value="${escape(value)}" ${value === selected ? "selected" : ""}>${escape(label)}</option>`,
    )
    .join("");
const select = (name, title, values, selected = "", attrs = "") =>
  `<label for="settings-${name}">${escape(t(title))}</label><select id="settings-${name}" name="${name}" ${attrs}>${options(values, selected)}</select>`;
const choices = (values, selected, prompt) => [
  ["", t(prompt)],
  ...[...new Set([...values, ...(selected ? [selected] : [])])].map((value) => [
    value,
    value,
  ]),
];
const checkbox = (name, title, checked) =>
  `<label class="inline-option"><input id="settings-${name}" name="${name}" type="checkbox" ${checked ? "checked" : ""}>${escape(t(title))}</label>`;
const row = (...fields) =>
  `<div class="field-row">${fields.map((body) => `<div>${body}</div>`).join("")}</div>`;
const section = (title, body) =>
  `<section class="settings-section"><h3>${escape(t(title))}</h3>${body}</section>`;
const more = (title, body, open = false) =>
  `<details class="form-options" ${open ? "open" : ""}><summary>${escape(t(title))}</summary><div class="options-body">${body}</div></details>`;

// Preview unsaved fields without submitting or validating incomplete form input.
function workspacePreview(editor, source = "private") {
  const storageClass = editor.node("workspaceStorageClass").value;
  return {
    mountPath: editor.node("mountPath").value,
    readOnly: editor.node("readOnly").checked,
    ...(source === "existing"
      ? { existingClaimRef: { name: editor.node("existingClaimName").value } }
      : {
          volumeClaimTemplate: {
            resources: {
              requests: { storage: editor.node("workspaceSize").value },
            },
            accessModes: editor.node("workspaceAccessModes").value.split(","),
            ...(storageClass
              ? {
                  storageClassName:
                    storageClass === "__none__" ? "" : storageClass,
                }
              : {}),
          },
        }),
  };
}

class StringListEditor {
  constructor(host, items, label, addLabel, required = false) {
    Object.assign(this, {
      host,
      items: structuredClone(items),
      label,
      addLabel,
      required,
    });
    host.addEventListener("input", (event) => {
      if (event.target.dataset.listIndex !== undefined)
        this.items[Number(event.target.dataset.listIndex)] = event.target.value;
    });
    host.addEventListener("click", (event) => {
      const button = event.target.closest("button[data-list-action]");
      if (!button) return;
      if (button.dataset.listAction === "add") this.items.push("");
      else this.items.splice(Number(button.dataset.index), 1);
      this.render();
    });
    this.render();
  }
  render() {
    this.host.innerHTML =
      this.items
        .map(
          (value, index) =>
            `<div class="settings-list-row"><label class="sr-only" for="${this.host.id}-${index}">${escape(t(this.label))} ${index + 1}</label><input id="${this.host.id}-${index}" data-list-index="${index}" value="${escape(value)}" ${this.required ? "required" : ""}><button type="button" data-list-action="remove" data-index="${index}" aria-label="${escape(t("Remove row"))} ${index + 1}">×</button></div>`,
        )
        .join("") +
      `<button type="button" data-list-action="add">${escape(t(this.addLabel))}</button>`;
  }
}
class PortEditor {
  constructor(host, items) {
    this.host = host;
    this.items = structuredClone(items);
    const change = (event) => {
      const key = event.target.dataset.portField;
      if (key)
        this.items[Number(event.target.dataset.index)][key] =
          event.target.value;
    };
    host.addEventListener("input", change);
    host.addEventListener("change", change);
    host.addEventListener("click", (event) => {
      const button = event.target.closest("button[data-port-action]");
      if (!button) return;
      if (button.dataset.portAction === "add")
        this.items.push({ containerPort: "", protocol: "TCP" });
      else this.items.splice(Number(button.dataset.index), 1);
      this.render();
    });
    this.render();
  }
  render() {
    this.host.innerHTML =
      this.items
        .map(
          (port, index) =>
            `<div class="settings-port-row"><div><label for="port-name-${index}">${escape(t("Port name"))}</label><input id="port-name-${index}" data-port-field="name" data-index="${index}" value="${escape(port.name || "")}" maxlength="15" placeholder="http"></div><div><label for="port-number-${index}">${escape(t("Container port"))}</label><input id="port-number-${index}" data-port-field="containerPort" data-index="${index}" value="${escape(port.containerPort)}" type="number" min="1" max="65535" required></div><div><label for="port-protocol-${index}">${escape(t("Protocol"))}</label><select id="port-protocol-${index}" data-port-field="protocol" data-index="${index}">${options(
              ["TCP", "UDP", "SCTP"].map((value) => [value, value]),
              port.protocol || "TCP",
            )}</select></div><button type="button" data-port-action="remove" data-index="${index}" aria-label="${escape(t("Remove port"))} ${index + 1}">×</button></div>`,
        )
        .join("") +
      `<button type="button" data-port-action="add">${escape(t("Add port"))}</button>`;
  }
}

export class DefinitionSettingsEditor {
  constructor(host, inventory, resource, groupName) {
    this.host = host;
    this.inventory = inventory;
    const spec = resource?.spec;
    const values = definitionValues(spec);
    const editing = !!resource;
    const external = values.template === "external";
    const templates =
      external && editing
        ? [["external", t("Existing SandboxTemplate")]]
        : ["generic", "assistant", "coding"].map((value) => [value, value]);
    if (!editing) templates.push(["external", t("Existing SandboxTemplate")]);
    const runtimes = choices(
      inventory.runtimeClasses.map((item) => item.name),
      values.runtimeClassName,
      "Default container runtime",
    );
    const secrets = choices(
      inventory.secrets
        .filter((item) => !item.deleting)
        .map((item) => item.name),
      values.secretName,
      "Select Secret",
    );
    const storageClasses = choices(
      (inventory.storageClasses || []).map((item) => item.name),
      values.workspaceStorageClass === "__none__"
        ? ""
        : values.workspaceStorageClass,
      "Cluster default StorageClass",
    );
    if (!storageClasses.some(([value]) => value === "__none__"))
      storageClasses.push([
        "__none__",
        t("No StorageClass (manual provisioning)"),
      ]);
    const accessModes = workspaceAccessModes.map(([value, label]) => [
      value,
      t(label),
    ]);
    if (!accessModes.some(([value]) => value === values.workspaceAccessModes))
      accessModes.push([
        values.workspaceAccessModes,
        values.workspaceAccessModes,
      ]);
    host.classList.add("settings-form");
    host.innerHTML =
      (editing
        ? notice(t("Unlisted Kubernetes settings are preserved when you save."))
        : "") +
      section(
        "Definition settings",
        field(
          "name",
          "Name",
          resource?.metadata.name || "",
          editing ? "readonly" : 'required maxlength="253"',
        ) +
          (editing
            ? field("groupName", "AgentGroup", groupName, "readonly")
            : "") +
          select(
            "template",
            "Template",
            templates,
            values.template,
            external && editing ? "disabled" : "",
          ),
      ) +
      `<fieldset id="settings-builtin"><legend>${escape(t("Container settings"))}</legend>${field("image", "Image", values.image, "required")}${more("Runtime options", row(select("runtimeClassName", "RuntimeClass", runtimes, values.runtimeClassName), select("imagePullPolicy", "Image pull policy", [["", t("Use image default")], ...["Always", "IfNotPresent", "Never"].map((value) => [value, value])], values.imagePullPolicy)))}` +
      more(
        "Compute resources",
        `<p class="field-help">${escape(t("CPU: 250m or 1. Memory: 256Mi or 1Gi. Leave blank to use cluster defaults."))}</p>${row(field("requestCPU", "CPU request", values.requestCPU, 'placeholder="250m"'), field("requestMemory", "Memory request", values.requestMemory, 'placeholder="256Mi"'))}${row(field("limitCPU", "CPU limit", values.limitCPU, 'placeholder="1"'), field("limitMemory", "Memory limit", values.limitMemory, 'placeholder="1Gi"'))}`,
      ) +
      more(
        "Startup command",
        `<p class="field-help">${escape(t("Each row is one program or argument. Spaces are preserved; no shell parsing is applied."))}</p><h3>${escape(t("Command"))}</h3><div id="settings-command"></div><h3>${escape(t("Arguments"))}</h3><div id="settings-args"></div>`,
      ) +
      more("Network ports", '<div id="settings-ports"></div>') +
      more(
        "Readiness check",
        select(
          "probeKind",
          "Readiness check",
          [
            ["none", t("None")],
            ["http", "HTTP"],
            ["tcp", "TCP"],
            ...(values.probeKind === "keep"
              ? [["keep", t("Keep existing check")]]
              : []),
          ],
          values.probeKind,
        ) +
          `<fieldset id="settings-probe-fields">${field("probePort", "Readiness port", values.probePort)}${field("probePath", "Readiness path", values.probePath)}</fieldset>`,
      ) +
      more(
        "Environment variables",
        '<div id="settings-environment"></div>',
        !editing,
      ) +
      `</fieldset><fieldset id="settings-external"><legend>${escape(t("Existing SandboxTemplate"))}</legend>${field("templateRef", "SandboxTemplate name", values.templateRef, "required")}${field("agentContainer", "Agent container", values.agentContainer)}${notice(t("Manage sidecars, environment variables and Pod settings in the referenced SandboxTemplate."))}</fieldset>` +
      section(
        "Persistent storage",
        checkbox(
          "workspaceEnabled",
          "Enable private workspace",
          !!values.workspaceEnabled,
        ) +
          `<p class="field-help">${escape(t("A private PVC is created for each Agent sandbox. No existing PVC is required."))}</p><fieldset id="settings-workspace"><legend>${escape(t("Workspace storage and mount"))}</legend>${row(field("workspaceSize", "Workspace size", values.workspaceSize, 'required placeholder="10Gi"'), select("workspaceStorageClass", "StorageClass", storageClasses, values.workspaceStorageClass))}${select("workspaceAccessModes", "PVC access mode", accessModes, values.workspaceAccessModes)}${field("mountPath", "Container mount path", values.mountPath, 'required placeholder="/workspace"')}${checkbox("readOnly", "Mount read only", !!values.readOnly)}</fieldset><div id="settings-storage-preview" class="storage-preview" role="region" aria-label="${escape(t("Mount preview"))}"></div>`,
      ) +
      more(
        "Prewarming",
        field(
          "prewarmReplicas",
          "Requested warm Agents",
          values.prewarmReplicas,
          'type="number" min="0" max="2147483647"',
        ) +
          notice(
            t(
              "Warm Agents consume resources and may use credentials before assignment. Use only stateless applications with a readiness check and no PVC workspace. Group limits cap the requested capacity.",
            ),
          ),
        !!values.prewarmReplicas,
      ) +
      more(
        "Model provider",
        checkbox(
          "modelEnabled",
          "Enable model provider",
          !!values.modelEnabled,
        ) +
          `<fieldset id="settings-model-fields"><legend>${escape(t("Model connection"))}</legend>${field("baseURL", "Provider base URL", values.baseURL, 'type="url" required placeholder="https://provider.example/v1"')}${field("model", "Model", values.model, "required")}${select("secretName", "Model API key Secret", secrets, values.secretName, "required")}${select("secretKey", "Secret key", [], values.secretKey, "required")}</fieldset>`,
        !!values.modelEnabled,
      ) +
      (editing
        ? `<p class="field-help">${escape(t("Definition updates publish a new revision. Existing instances keep their accepted revision until explicit replacement."))}</p>`
        : "");
    this.command = new StringListEditor(
      this.node("command"),
      values.command,
      "Command",
      "Add command",
      true,
    );
    this.args = new StringListEditor(
      this.node("args"),
      values.args,
      "Argument",
      "Add argument",
    );
    this.ports = new PortEditor(this.node("ports"), values.ports);
    this.environment = new EnvironmentEditor(
      this.node("environment"),
      inventory.secrets,
      external ? undefined : spec,
      inventory.createSecret,
    );
    this.updateKeys(values.secretKey);
    host.addEventListener("change", (event) => {
      if (event.target.name === "secretName") this.updateKeys("");
      this.updateSections();
    });
    host.addEventListener("input", () => this.updateStoragePreview());
    this.updateSections();
  }
  node(name) {
    return this.host.querySelector(`#settings-${name}`);
  }
  updateKeys(selected) {
    const name = this.node("secretName").value;
    const keys =
      this.inventory.secrets.find((item) => item.name === name)?.keys || [];
    this.node("secretKey").innerHTML = options(
      choices(keys, selected, "Select key"),
      selected || (keys.length === 1 ? keys[0] : ""),
    );
  }
  updateSections() {
    const enabled = {
      builtin: this.node("template").value !== "external",
      external: this.node("template").value === "external",
      workspace: this.node("workspaceEnabled").checked,
      model: this.node("modelEnabled").checked,
      "probe-fields": ["http", "tcp"].includes(this.node("probeKind").value),
    };
    for (const [name, value] of Object.entries(enabled)) {
      const section = this.node(name === "model" ? "model-fields" : name);
      section.disabled = !value;
      section.hidden = !value;
    }
    const httpProbe = this.node("probeKind").value === "http";
    this.node("probePath").hidden = !httpProbe;
    this.node("probePath").disabled = !httpProbe;
    this.host.querySelector('label[for="settings-probePath"]').hidden =
      !httpProbe;
    this.updateStoragePreview();
  }
  updateStoragePreview() {
    const workspace = this.node("workspaceEnabled").checked
      ? workspacePreview(this)
      : undefined;
    this.node("storage-preview").innerHTML = renderDefinitionStorage(
      {
        spec: {
          workspace,
          ...(this.node("template").value === "external"
            ? { templateRef: { name: this.node("templateRef").value } }
            : {}),
        },
      },
      { preview: true },
    );
  }
  get values() {
    const values = {
      template: this.node("template").value,
      readOnly: this.node("readOnly").checked ? "on" : "",
      workspaceEnabled: this.node("workspaceEnabled").checked ? "on" : "",
      modelEnabled: this.node("modelEnabled").checked ? "on" : "",
    };
    if (values.template !== "external")
      Object.assign(values, {
        command: this.command.items,
        args: this.args.items,
        ports: this.ports.items,
        environment: this.environment.rows,
      });
    return values;
  }
}

export class GroupSettingsEditor {
  constructor(host, resource) {
    this.host = host;
    const spec = resource.spec;
    const values = groupValues(spec);
    host.classList.add("settings-form");
    host.innerHTML =
      notice(t("Unlisted Kubernetes settings are preserved when you save.")) +
      section(
        "Group settings",
        row(
          field("name", "Name", resource.metadata.name, "readonly"),
          field(
            "namespace",
            "Namespace",
            resource.status?.namespace || spec.namespace || "",
            "readonly",
          ),
        ) +
          select(
            "podSecurity",
            "Pod security",
            ["Restricted", "Baseline"].map((value) => [value, value]),
            values.podSecurity,
          ),
      ) +
      section(
        "Resource quotas",
        `<p class="field-help">${escape(t("Leave a limit blank to remove that limit. Other quota rules are preserved."))}</p>` +
          field(
            "quotaAgents",
            quotaFields.quotaAgents[1],
            values.quotaAgents,
            'inputmode="numeric"',
          ) +
          row(
            field(
              "quotaRequestCPU",
              quotaFields.quotaRequestCPU[1],
              values.quotaRequestCPU,
              'placeholder="1"',
            ),
            field(
              "quotaRequestMemory",
              quotaFields.quotaRequestMemory[1],
              values.quotaRequestMemory,
              'placeholder="1Gi"',
            ),
          ) +
          row(
            field(
              "quotaLimitCPU",
              quotaFields.quotaLimitCPU[1],
              values.quotaLimitCPU,
              'placeholder="2"',
            ),
            field(
              "quotaLimitMemory",
              quotaFields.quotaLimitMemory[1],
              values.quotaLimitMemory,
              'placeholder="2Gi"',
            ),
          ) +
          row(
            field(
              "quotaPVCs",
              quotaFields.quotaPVCs[1],
              values.quotaPVCs,
              'inputmode="numeric"',
            ),
            field(
              "quotaStorage",
              quotaFields.quotaStorage[1],
              values.quotaStorage,
              'placeholder="10Gi"',
            ),
          ),
      ) +
      more(
        "Prewarming",
        row(
          field(
            "prewarmReplicas",
            "Warm capacity per pool",
            values.prewarmReplicas,
            'type="number" min="0" max="2147483647"',
          ),
          field(
            "prewarmBudget",
            "Total warm capacity limit",
            values.prewarmBudget,
            'type="number" min="0" max="2147483647"',
          ),
        ) +
          notice(
            t(
              "Warm capacity consumes cluster resources. Zero disables preparation; leave the total limit blank for no shared cap.",
            ),
          ),
        !!values.prewarmReplicas,
      ) +
      more(
        "Shared HTTP access",
        checkbox(
          "httpEnabled",
          "Enable HTTPRoute defaults",
          !!values.httpEnabled,
        ) +
          `<fieldset id="settings-http"><legend>${escape(t("HTTPRoute defaults"))}</legend>${field("domain", "Domain suffix", values.domain, 'placeholder="agents.example.com"')}${field("gatewayName", "Gateway name", values.gatewayName)}${row(field("gatewayNamespace", "Gateway namespace", values.gatewayNamespace), field("listener", "Gateway listener", values.listener))}</fieldset>`,
        !!values.httpEnabled,
      ) +
      (spec.networkPolicy
        ? section(
            "Network policy",
            `<p class="field-help">${escape(t("Existing ingress and egress rules are preserved. Manage these rules through Kubernetes."))}</p>`,
          )
        : "");
    const update = () => {
      const enabled = host.querySelector("#settings-httpEnabled").checked;
      host.querySelector("#settings-http").hidden = !enabled;
      host.querySelector("#settings-http").disabled = !enabled;
    };
    host.addEventListener("change", update);
    update();
  }
  get values() {
    return {
      httpEnabled: this.host.querySelector("#settings-httpEnabled").checked
        ? "on"
        : "",
    };
  }
}

export class InstanceSettingsEditor {
  constructor(host, inventory, resource, groupName) {
    this.host = host;
    this.inventory = inventory;
    this.resource = resource;
    const values = instanceValues(resource?.spec);
    this.persistent = !!resource?.spec.workspace?.persistence;
    const definitions = choices(
      inventory.definitions.map((x) => x.resource.metadata.name),
      values.definitionName,
      "Select an AgentDefinition",
    );
    const storage = choices(
      inventory.storageClasses.map((x) => x.name),
      values.workspaceStorageClass,
      "Cluster default StorageClass",
    );
    storage.push(["__none__", t("No StorageClass (manual provisioning)")]);
    const pvcs = choices(
      inventory.pvcs.filter((x) => !x.deleting).map((x) => x.name),
      values.existingClaimName,
      "Select an existing PVC",
    );
    host.classList.add("settings-form");
    host.innerHTML =
      section(
        "Instance settings",
        field(
          "name",
          "Name",
          resource?.metadata.name || "",
          resource ? "readonly" : "required maxlength=253",
        ) +
          select(
            "definitionName",
            "AgentDefinition",
            definitions,
            values.definitionName,
            resource?.status?.definition || this.persistent
              ? "disabled"
              : "required",
          ) +
          select(
            "revision",
            "Published revision (optional)",
            this.revisionOptions(values.definitionName),
            values.revision,
            resource?.status?.definition || this.persistent ? "disabled" : "",
          ) +
          notice(
            t(
              "An Agent pins its template revision on first allocation. Restart keeps that revision. Use Upgrade to select a newer revision.",
            ),
          ) +
          (resource
            ? ""
            : checkbox("createOnly", "Create without starting", false)),
      ) +
      section(
        "Persistent storage",
        select(
          "workspaceSource",
          "Workspace source",
          [
            ["inherit", t("Use definition default")],
            ["private", t("Automatic private PVC")],
            ...((!resource && inventory.persistentWorkspaces) || this.persistent
              ? [["persistent", t("Retained workspace (preview)")]]
              : []),
            ["existing", t("Existing PVC (retained)")],
          ],
          values.workspaceSource,
          resource?.status?.workspace || this.persistent ? "disabled" : "",
        ) +
          `<p class="field-help">${escape(t("Only the selected directory is persistent. Match the mount path to where your Agent saves its files."))}</p>` +
          `<fieldset id="settings-existing"><legend>${escape(t("Existing PVC (retained)"))}</legend>${select("existingClaimName", "Workspace PVC", pvcs, values.existingClaimName, resource?.status?.workspace ? "disabled" : "")}</fieldset><fieldset id="settings-private"><legend>${escape(t("Private workspace"))}</legend>${field("workspaceSize", "Workspace size", values.workspaceSize, 'required placeholder="10Gi"')}${select("workspaceStorageClass", "StorageClass", storage, values.workspaceStorageClass)}${select(
            "workspaceAccessModes",
            "PVC access mode",
            workspaceAccessModes.map(([value, label]) => [value, t(label)]),
            values.workspaceAccessModes,
          )}</fieldset><fieldset id="settings-mount"><legend>${escape(t("Workspace storage and mount"))}</legend>${field("mountPath", "Container mount path", values.mountPath, 'required placeholder="/workspace"')}${checkbox("readOnly", "Mount read only", !!values.readOnly)}</fieldset><div id="settings-storage-preview" class="storage-preview" role="region" aria-label="${escape(t("Mount preview"))}"></div>`,
      );
    this.node("storage-preview").insertAdjacentHTML(
      "beforebegin",
      `<fieldset id="settings-retention">${field("retentionSeconds", "Requested retention (seconds)", values.retentionSeconds, 'type="number" min="0" max="31536000" required')}${notice(t("Persistence is chosen at creation and cannot change. Recovery and automatic cleanup are unavailable; retention does not start a countdown."), "warn")}</fieldset>`,
    );
    host.addEventListener("change", (event) => {
      if (event.target.name === "definitionName")
        this.node("revision").innerHTML = options(
          this.revisionOptions(this.node("definitionName").value),
          "",
        );
      this.updateSections();
    });
    host.addEventListener("input", () => this.updateStoragePreview());
    this.updateSections();
  }
  selectDefinition(name) {
    this.node("definitionName").value = name;
    this.node("revision").innerHTML = options(this.revisionOptions(name), "");
    this.updateStoragePreview();
  }
  revisionOptions(name) {
    const values = [["", t("Latest on allocation")]];
    const add = (revision, label) => {
      if (revision && !values.some(([value]) => value === revision))
        values.push([revision, t(label, { revision: revision.slice(0, 12) })]);
    };
    const definition = this.inventory.definitions.find(
      (x) => x.resource.metadata.name === name,
    )?.resource;
    add(
      definition?.status?.currentRevision,
      "Latest published revision {revision}",
    );
    if (this.resource?.spec.definitionRef?.name === name) {
      add(
        this.resource.status?.definition?.revision,
        "Accepted revision {revision}",
      );
      add(this.resource.spec.revision, "Selected revision {revision}");
    }
    return values;
  }
  node(name) {
    return this.host.querySelector(`#settings-${name}`);
  }
  updateSections() {
    const source = this.node("workspaceSource").value;
    for (const name of ["existing", "private", "mount"]) {
      const enabled =
        name === "mount"
          ? source !== "inherit"
          : source === name || (name === "private" && source === "persistent");
      this.node(name).disabled = !enabled || this.persistent;
      this.node(name).hidden = !enabled;
    }
    this.node("retention").hidden = source !== "persistent";
    this.node("retention").disabled =
      source !== "persistent" || this.persistent;
    this.updateStoragePreview();
  }
  updateStoragePreview() {
    const name = this.node("definitionName").value;
    const revision = this.node("revision").value;
    const definition = this.inventory.definitions.find(
      (x) => x.resource.metadata.name === name,
    )?.resource;
    const source = this.node("workspaceSource").value;
    const sameSelection =
      name === this.resource?.spec.definitionRef?.name &&
      revision === (this.resource?.spec.revision || "");
    this.node("storage-preview").innerHTML = renderInstanceStorage(
      {
        metadata: { namespace: this.inventory.namespace },
        spec: {
          definitionRef: { name },
          revision,
          ...(source === "inherit"
            ? {}
            : {
                workspace: {
                  ...workspacePreview(this, source),
                  ...(source === "persistent"
                    ? {
                        persistence: {
                          retentionSeconds: Number(
                            this.node("retentionSeconds").value,
                          ),
                        },
                      }
                    : {}),
                },
              }),
        },
        status: sameSelection
          ? { definition: this.resource?.status?.definition }
          : {},
      },
      definition,
      { pvcs: this.inventory.pvcs, preview: true },
    );
  }
  get values() {
    return {
      workspaceSource: this.node("workspaceSource").value,
      ...(!this.persistent
        ? { readOnly: this.node("readOnly").checked ? "on" : "" }
        : {}),
      ...(this.node("createOnly")
        ? { createOnly: this.node("createOnly").checked ? "on" : "" }
        : {}),
    };
  }
}
