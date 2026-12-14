import { t } from "./i18n.js";
import { escape } from "./widgets.js";
import { environmentRows } from "./agent-form.js";

// Secret values never enter this component. Existing key names are entered explicitly.
export class EnvironmentEditor {
  constructor(host, secrets, spec, createSecret) {
    this.host = host;
    this.secrets = secrets.filter((item) => !item.deleting);
    this.rows = spec ? environmentRows(spec) : [];
    this.createSecret = createSecret;
    host.addEventListener("click", async (event) => {
      const target = event.target.closest("button[data-env-action]");
      if (!target) return;
      if (target.dataset.envAction === "create-secret") {
        const row = this.rows[Number(target.dataset.index)];
        const secret = await this.createSecret();
        if (!secret || !this.host.isConnected || !this.rows.includes(row))
          return;
        this.secrets.push(secret);
        row.secretName = secret.name;
        row.secretKey = secret.keys[0] || "";
      } else if (target.dataset.envAction === "add")
        this.rows.push({ name: "", source: "value", value: "" });
      else this.rows.splice(Number(target.dataset.index), 1);
      this.render();
    });
    host.addEventListener("input", (event) => this.change(event));
    host.addEventListener("change", (event) => this.change(event));
    this.render();
  }
  change(event) {
    const input = event.target;
    if (!input.dataset.envField) return;
    const row = this.rows[Number(input.dataset.index)];
    const field = input.dataset.envField;
    row[field] = input.value;
    if (field === "source") {
      delete row.value;
      delete row.secretName;
      delete row.secretKey;
      delete row.optional;
      this.render();
    } else if (field === "secretName") {
      row.secretKey =
        this.secrets.find((item) => item.name === row.secretName)?.keys?.[0] ||
        row.secretKey ||
        "";
      this.render();
    }
  }
  render() {
    const options = (values, selected, prompt) =>
      `<option value="">${escape(t(prompt))}</option>` +
      [...new Set([...values, ...(selected ? [selected] : [])])]
        .map(
          (value) =>
            `<option value="${escape(value)}" ${value === selected ? "selected" : ""}>${escape(value)}</option>`,
        )
        .join("");
    this.host.innerHTML =
      `<h3>${escape(t("Environment variables"))}</h3><p class="muted">${escape(t("Use plain values for ordinary settings. For credentials, select an existing Secret and key in this group's namespace; its value is never displayed."))}</p>` +
      this.rows
        .map((row, index) => {
          const attrs = (field) =>
            `data-env-field="${field}" data-index="${index}" aria-label="${escape(t({ name: "Variable name", source: "Value source", value: "Plain value", secretName: "Secret", secretKey: "Secret key" }[field]))}"`;
          const native = row.source === "native";
          const reference = row.original?.valueFrom;
          const description = reference?.configMapKeyRef
            ? t(
                "ConfigMap reference: {name} / {key}",
                reference.configMapKeyRef,
              )
            : reference?.fieldRef
              ? t("Pod field: {field}", { field: reference.fieldRef.fieldPath })
              : reference?.resourceFieldRef
                ? t(
                    "Container resource: {resource}",
                    reference.resourceFieldRef,
                  )
                : t("Managed reference");
          const source = native
            ? `<span class="field-help">${escape(description)}</span>`
            : `<select ${attrs("source")}><option value="value" ${row.source === "value" ? "selected" : ""}>${escape(t("Plain value"))}</option><option value="secret" ${row.source === "secret" ? "selected" : ""}>${escape(t("Secret reference"))}</option></select>`;
          const value =
            row.source === "secret"
              ? `<select ${attrs("secretName")} required>${options(
                  this.secrets.map((item) => item.name),
                  row.secretName,
                  "Select Secret",
                )}</select><input ${attrs("secretKey")} value="${escape(row.secretKey || "")}" placeholder="${escape(t("Secret key"))}" required autocomplete="off">${this.createSecret ? `<button type="button" data-env-action="create-secret" data-index="${index}">${escape(t("Create Secret"))}</button>` : ""}`
              : native
                ? ""
                : `<input ${attrs("value")} value="${escape(row.value ?? "")}" autocomplete="off">`;
          return `<div class="env-row"><input ${attrs("name")} value="${escape(row.name || "")}" placeholder="ENV_NAME" required ${native ? "readonly" : ""}>${source}${value}<button type="button" data-env-action="remove" data-index="${index}">${escape(t("Remove variable"))}</button></div>`;
        })
        .join("") +
      `<button type="button" data-env-action="add">${escape(t("Add environment variable"))}</button>`;
  }
}
