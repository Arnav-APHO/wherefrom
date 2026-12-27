"use strict";

const portEl = document.getElementById("port");
const tokenEl = document.getElementById("token");
const statusEl = document.getElementById("status");

chrome.storage.local.get({ port: 47821, token: "" }, (cfg) => {
  portEl.value = cfg.port;
  tokenEl.value = cfg.token;
});

document.getElementById("save").addEventListener("click", () => {
  const port = Number(portEl.value) || 47821;
  const token = tokenEl.value.trim();
  chrome.storage.local.set({ port, token }, () => {
    statusEl.textContent = "Saved";
    setTimeout(() => { statusEl.textContent = ""; }, 1800);
  });
});
