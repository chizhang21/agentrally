import { t } from "./i18n.js";
import { escape, notice } from "./widgets.js";

// A separate dialog preserves the template draft; only Secret metadata returns.
export function createSecret(api, base) {
  return new Promise((resolve) => {
    const dialog = document.createElement("dialog");
    dialog.id = "secret-dialog";
    dialog.setAttribute("aria-labelledby", "secret-title");
    dialog.innerHTML = `<form><div class="dialog-heading"><h2 id="secret-title">${escape(t("Create Secret"))}</h2></div><div class="secret-fields">${[
      ["name", "Name", "text"],
      ["key", "Secret key", "text"],
      ["value", "Secret value", "password"],
    ]
      .map(
        ([name, label, type]) =>
          `<label for="new-secret-${name}">${escape(t(label))}</label><input id="new-secret-${name}" name="${name}" type="${type}" required autocomplete="${type === "password" ? "new-password" : "off"}">`,
      )
      .join(
        "",
      )}${notice(t("After saving, the Secret value cannot be viewed in the console."))}<p role="alert"></p></div><footer><button type="button">${escape(t("Cancel"))}</button><button type="submit" class="primary">${escape(t("Create Secret"))}</button></footer></form>`;
    let result = null,
      pending = false;
    dialog.addEventListener(
      "close",
      () => {
        dialog.remove();
        resolve(result);
      },
      { once: true },
    );
    dialog.addEventListener("cancel", (event) => {
      if (pending) event.preventDefault();
    });
    dialog.querySelector('button[type="button"]').onclick = () => {
      if (!pending) dialog.close();
    };
    dialog.querySelector("form").onsubmit = async (event) => {
      event.preventDefault();
      if (pending) return;
      pending = true;
      const submit = dialog.querySelector('button[type="submit"]');
      submit.disabled = true;
      const form = new FormData(event.target);
      try {
        result = await api.request(`${base}/secrets`, {
          method: "POST",
          body: {
            name: form.get("name"),
            data: { [form.get("key")]: form.get("value") },
          },
        });
        dialog.querySelector('input[name="value"]').value = "";
        dialog.close();
      } catch (error) {
        dialog.querySelector('[role="alert"]').textContent = error.message;
      } finally {
        pending = false;
        submit.disabled = false;
      }
    };
    document.body.append(dialog);
    dialog.showModal();
  });
}
