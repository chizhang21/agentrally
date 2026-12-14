import { t } from "./i18n.js";
import { escape, icon } from "./widgets.js";

const $ = (id) => document.getElementById(id);
const passwordField = (id, name, label, autocomplete, minimum = false) =>
  `<label for="${id}">${label}</label><input id="${id}" name="${name}" type="password" required ${minimum ? 'minlength="12"' : ""} maxlength="72" autocomplete="${autocomplete}">`;

export class ConsoleAuth {
  constructor(api, onChange) {
    this.api = api;
    this.onChange = onChange;
    this.session = null;
    this.registrationEnabled = false;
    this.oidc = null;
    api.onUnauthenticated = () => this.expire();
  }

  async restore() {
    const config = await this.api.request("/v1/auth/config");
    this.registrationEnabled = config.registrationEnabled;
    this.oidc = config.oidc || null;
    try {
      this.set(await this.api.request("/v1/auth/me"));
    } catch (error) {
      if (error.status !== 401) throw error;
      this.set(null);
    }
    return this.session;
  }

  set(value) {
    this.session = value;
    this.api.csrfToken = value?.csrfToken;
    document.body.classList.toggle("signed-out", !value);
    $("account-name").textContent = value
      ? value.user.displayName || value.user.username
      : t("Preferences");
    $("account-role").textContent = value
      ? value.user.platformAdmin
        ? t("Administrator")
        : t("Standard user")
      : "";
    $("account-profile").hidden = !value;
    $("logout").hidden = !value;
    $("account-password").hidden = !value || Boolean(value.user.authProvider);
  }

  expire() {
    this.set(null);
    return this.onChange(false);
  }

  frame(title, description, content, footer = "") {
    document.body.classList.add("signed-out");
    document.title = `${title} · AgentRally`;
    $("page-title").textContent = title;
    $("page-description").textContent = description;
    $("page-actions").replaceChildren();
    $("breadcrumbs").replaceChildren();
    $("alert").hidden = true;
    $("data-warning").hidden = true;
    $("content").innerHTML =
      `<div class="auth-layout"><section class="auth-card" aria-labelledby="auth-title"><header class="auth-heading"><span class="auth-symbol">${icon("agents")}</span><h1 id="auth-title">${escape(title)}</h1><p>${escape(description)}</p></header>${content}${footer ? `<footer class="auth-footer">${footer}</footer>` : ""}</section></div>`;
  }

  render(register = false, next = "/overview") {
    if (register && !this.registrationEnabled) {
      this.frame(
        t("Registration is closed"),
        t(
          "Ask an administrator to create an account and add you to a AgentGroup.",
        ),
        "",
        `<a href="/login" data-link>${t("Back to sign in")}</a>`,
      );
      return;
    }
    const title = register ? t("Create account") : t("Sign in to the console");
    const description = register
      ? t("Create an account to manage your own Agents.")
      : t("Manage your Agents, configuration and workspaces.");
    const fields = `<label for="auth-username">${t("Username")}</label><input id="auth-username" name="username" required minlength="3" maxlength="32" pattern="[a-z0-9][a-z0-9_-]{2,31}" autocomplete="username" autofocus>${passwordField("auth-password", "password", t("Password"), register ? "new-password" : "current-password", register)}${register ? passwordField("auth-confirmation", "confirmation", t("Confirm password"), "new-password") + `<p class="field-help">${t("Use lowercase letters, digits, underscores or hyphens for usernames. Passwords must be 12–72 bytes.")}</p>` : ""}`;
    const footer = register
      ? `${t("Already have an account?")} <a href="/login" data-link>${t("Sign in")}</a>`
      : this.registrationEnabled
        ? `${t("Need an account?")} <a href="/register" data-link>${t("Create account")}</a>`
        : t("Need an account? Contact an administrator.");
    this.frame(
      title,
      description,
      `${this.oidc ? `<a class="primary-link auth-oidc" href="${escape(this.oidc.loginURL)}?next=${escape(encodeURIComponent(next))}">${escape(t("Continue with {provider}", { provider: t(this.oidc.displayName) }))}</a><p class="auth-divider">${escape(t("or use a local account"))}</p>` : ""}<form id="auth-form">${fields}<p id="auth-error" role="alert"></p><button class="primary" type="submit">${register ? t("Create account") : t("Sign in")}</button></form>`,
      footer,
    );
    if (new URLSearchParams(location.search).get("error") === "oidc")
      $("auth-error").textContent = t(
        "Single sign-on failed or expired. Please try again.",
      );
    $("auth-form").addEventListener("submit", async (event) => {
      event.preventDefault();
      const button = event.target.querySelector("button"),
        error = $("auth-error");
      button.disabled = true;
      error.textContent = "";
      try {
        const body = Object.fromEntries(new FormData(event.target));
        if (register && body.password !== body.confirmation)
          throw new Error(t("Passwords do not match"));
        delete body.confirmation;
        if (register)
          await this.api.request("/v1/auth/register", { method: "POST", body });
        const result = await this.api.request("/v1/auth/login", {
          method: "POST",
          body,
        });
        delete result.token;
        this.set(result);
        await this.onChange(true);
      } catch (failure) {
        error.textContent = failure.message;
      } finally {
        button.disabled = false;
      }
    });
  }

  renderPassword() {
    if (this.session?.user.authProvider) {
      this.frame(
        t("Change password"),
        t("Your password is managed by your identity provider."),
        "",
        `<a href="/settings" data-link>${t("Back to console")}</a>`,
      );
      return;
    }
    const required = this.session?.user.mustChangePassword;
    const description = required
      ? t("After signing in with a temporary password, set your own password.")
      : t(
          "Saving revokes all login sessions. Sign in again with the new password.",
        );
    this.frame(
      t("Change password"),
      description,
      `<form id="password-form">${passwordField("current-password", "currentPassword", t("Current password"), "current-password")}${passwordField("new-password", "newPassword", t("New password"), "new-password", true)}${passwordField("password-confirmation", "confirmation", t("Confirm new password"), "new-password")}<p class="field-help">${t("Use 12–72 bytes and a password different from the current one.")}</p><p id="auth-error" role="alert"></p><button class="primary" type="submit">${t("Save and sign in again")}</button></form>`,
      required
        ? ""
        : `<a href="/settings" data-link>${t("Back to console")}</a>`,
    );
    $("password-form").addEventListener("submit", async (event) => {
      event.preventDefault();
      const button = event.target.querySelector("button"),
        error = $("auth-error");
      button.disabled = true;
      error.textContent = "";
      try {
        const body = Object.fromEntries(new FormData(event.target));
        if (body.newPassword !== body.confirmation)
          throw new Error(t("New passwords do not match"));
        delete body.confirmation;
        await this.api.request("/v1/auth/password", { method: "POST", body });
        await this.expire();
      } catch (failure) {
        error.textContent = failure.message;
      } finally {
        button.disabled = false;
      }
    });
  }

  async logout() {
    try {
      await this.api.request("/v1/auth/logout", { method: "POST" });
    } catch (error) {
      if (error.status !== 401) throw error;
    }
    await this.expire();
  }
}
