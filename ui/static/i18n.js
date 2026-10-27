import en from "./locales/en.js";
import zhCN from "./locales/zh-CN.js";

export const languageStorageKey = "agentrally.console.language";
const catalogs = { en: en, "zh-CN": zhCN };
let language = "en";
try {
  const saved = globalThis.localStorage?.getItem(languageStorageKey);
  if (Object.hasOwn(catalogs, saved)) language = saved;
} catch {
  /* The console also works when browser storage is unavailable. */
}

export function getLanguage() {
  return language;
}
export function localeTag() {
  return language === "en" ? "en-US" : "zh-CN";
}
export function setLanguage(value) {
  if (!Object.hasOwn(catalogs, value)) throw new Error("Unsupported language");
  language = value;
  try {
    globalThis.localStorage?.setItem(languageStorageKey, value);
  } catch {
    /* Keep the in-memory preference. */
  }
}

// English messages are the catalog keys. Interpolation stays plain text;
// HTML renderers must escape dynamic values at their existing output boundary.
export function t(key, values = {}) {
  key = String(key ?? "");
  const catalog = catalogs[language];
  const message = Object.hasOwn(catalog, key)
    ? catalog[key]
    : Object.hasOwn(en, key)
      ? en[key]
      : key;
  return String(message).replace(
    /\{([a-zA-Z][a-zA-Z0-9_]*)\}/g,
    (match, name) =>
      Object.hasOwn(values, name) ? String(values[name]) : match,
  );
}

// Use only for platform messages, never resource names, log lines or Agent output.
const messageKeys = new Map(
  Object.keys(en).flatMap((key) => [
    [en[key], key],
    [zhCN[key], key],
  ]),
);
export function translateMessage(message) {
  return t(messageKeys.get(message) ?? message);
}

export function localizeShell(root = document) {
  document.documentElement.lang = language;
  root.querySelectorAll("[data-i18n]").forEach((node) => {
    node.textContent = t(node.dataset.i18n);
  });
  for (const attribute of ["aria-label", "placeholder", "title"]) {
    root.querySelectorAll(`[data-i18n-${attribute}]`).forEach((node) => {
      node.setAttribute(
        attribute,
        t(node.getAttribute(`data-i18n-${attribute}`)),
      );
    });
  }
  const selector = document.getElementById("language-switcher");
  if (selector) selector.value = language;
}
