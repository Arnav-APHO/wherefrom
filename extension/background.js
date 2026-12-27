"use strict";

// Tiny local-only bridge: sends download context (tab title, referrer, URL)
// strictly to 127.0.0.1:<port>/api/extension/event with the user's local token.
// Silently no-ops if no token is set or if the local wherefrom daemon isn't running.

const DEFAULT_PORT = 47821;
const pending = new Map();

function guessBrowser() {
  const ua = navigator.userAgent || "";
  if (ua.includes("Edg/")) return "Edge";
  if (ua.includes("OPR/")) return "Opera";
  if (ua.includes("Vivaldi/")) return "Vivaldi";
  if (ua.includes("Firefox/")) return "Firefox";
  if (ua.includes("Chrome/")) return "Chrome";
  return "Browser";
}

async function getConfig() {
  const data = await chrome.storage.local.get({ port: DEFAULT_PORT, token: "" });
  return {
    port: Number(data.port) || DEFAULT_PORT,
    token: String(data.token || "").trim(),
  };
}

async function activeTabContext() {
  try {
    const tabs = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
    if (tabs && tabs.length > 0) {
      return {
        page_title: tabs[0].title || "",
        tab_url: tabs[0].url || "",
      };
    }
  } catch (_) {}
  return { page_title: "", tab_url: "" };
}

chrome.downloads.onCreated.addListener(async (item) => {
  // Never capture incognito downloads.
  if (item.incognito) return;
  const tab = await activeTabContext();
  pending.set(item.id, {
    url: item.finalUrl || item.url || "",
    referrer: item.referrer || tab.tab_url || "",
    page_title: tab.page_title || "",
    filename: item.filename || "",
    browser: guessBrowser(),
    file_size: item.totalBytes > 0 ? item.totalBytes : 0,
  });
});

chrome.downloads.onChanged.addListener(async (delta) => {
  if (!delta.state || delta.state.current !== "complete") return;
  const cfg = await getConfig();
  if (!cfg.token) {
    pending.delete(delta.id);
    return;
  }

  let info = pending.get(delta.id) || {};
  pending.delete(delta.id);

  try {
    const results = await chrome.downloads.search({ id: delta.id });
    if (results && results.length > 0) {
      const item = results[0];
      if (item.incognito) return;
      info = {
        path: item.filename || info.filename || "",
        host_url: item.finalUrl || item.url || info.url || "",
        referrer_url: item.referrer || info.referrer || "",
        page_title: info.page_title || "",
        source_app: info.browser || guessBrowser(),
        file_size: item.fileSize > 0 ? item.fileSize : (item.totalBytes > 0 ? item.totalBytes : info.file_size || 0),
        recorded_at: item.endTime || new Date().toISOString(),
      };
    }
  } catch (_) {
    return;
  }

  if (!info.path) return;

  try {
    await fetch(`http://127.0.0.1:${cfg.port}/api/extension/event`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Wherefrom-Token": cfg.token,
      },
      body: JSON.stringify(info),
    });
  } catch (_) {
    // Local daemon isn't running — silently ignore.
  }
});
