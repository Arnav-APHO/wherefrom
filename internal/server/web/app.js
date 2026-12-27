(function () {
  "use strict";

  const token = document.querySelector('meta[name="wf-token"]')?.content || "";
  const searchEl = document.getElementById("search");
  const contentEl = document.getElementById("content");
  const privacyEl = document.getElementById("privacy-badge");
  const toastEl = document.getElementById("toast");
  const scanBtn = document.getElementById("btn-scan");
  const exportBtn = document.getElementById("btn-export");
  const trashDialog = document.getElementById("trash-dialog");
  const trashFilename = document.getElementById("trash-filename");
  const trashCancel = document.getElementById("trash-cancel");
  const trashConfirm = document.getElementById("trash-confirm");

  let state = {
    category: "all",
    view: "cards",
    query: "",
    items: [],
    trashTarget: null,
  };

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === null || v === undefined || v === false) continue;
        if (k === "class") node.className = v;
        else if (k === "text") node.textContent = v;
        else if (k.startsWith("on") && typeof v === "function") node.addEventListener(k.slice(2), v);
        else node.setAttribute(k, String(v));
      }
    }
    for (const c of children) {
      if (c === null || c === undefined || c === false) continue;
      node.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
    }
    return node;
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ "X-Wherefrom-Token": token }, opts.headers || {});
    if (opts.body && !headers["Content-Type"]) {
      headers["Content-Type"] = "application/json";
    }
    const res = await fetch(path, Object.assign({}, opts, { headers }));
    if (!res.ok) {
      let msg = res.statusText;
      try {
        const data = await res.json();
        if (data.error) msg = data.error;
      } catch (_) {}
      throw new Error(msg);
    }
    return res.json();
  }

  function fmtBytes(n) {
    if (!n || n < 1024) return (n || 0) + " B";
    const units = ["KB", "MB", "GB", "TB"];
    let v = n / 1024;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return (v >= 10 ? v.toFixed(0) : v.toFixed(1)) + " " + units[i];
  }

  function relTime(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return "";
    const diff = (Date.now() - d.getTime()) / 1000;
    if (diff < 60) return "just now";
    if (diff < 3600) return Math.floor(diff / 60) + "m ago";
    if (diff < 86400) return Math.floor(diff / 3600) + "h ago";
    const days = Math.floor(diff / 86400);
    if (days < 30) return days + "d ago";
    const months = Math.floor(days / 30);
    if (months < 12) return months + "mo ago";
    return Math.floor(months / 12) + "y ago";
  }

  function monthLabel(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return "";
    return d.toLocaleString(undefined, { month: "short", year: "numeric" });
  }

  function safeHttpURL(raw) {
    if (!raw) return null;
    try {
      const u = new URL(raw);
      return (u.protocol === "https:" || u.protocol === "http:") ? u.href : null;
    } catch (_) {
      return null;
    }
  }

  let toastTimer = null;
  function toast(msg) {
    toastEl.textContent = msg;
    toastEl.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { toastEl.hidden = true; }, 2200);
  }

  async function refreshStats() {
    try {
      const s = await api("/api/stats");
      privacyEl.textContent = `100% local · 0 KB sent anywhere · SQLite: ${fmtBytes(s.db_size_bytes)} · ${s.total_files} files`;
    } catch (_) {}
  }

  async function load() {
    const params = new URLSearchParams();
    if (state.query) params.set("q", state.query);
    if (state.category && state.category !== "all") params.set("category", state.category);
    try {
      state.items = await api("/api/files?" + params.toString());
      render();
    } catch (err) {
      contentEl.replaceChildren(el("div", { class: "empty", text: "Error loading files: " + err.message }));
    }
  }

  function confClass(ev) {
    if (!ev) return "low";
    if (ev.confidence >= 80) return "high";
    if (ev.confidence >= 50) return "med";
    return "low";
  }

  function buildNoteControl(item) {
    const box = el("div", {
      class: "note-box" + (item.note && item.note.note ? "" : " empty-note"),
      title: "Click to edit note",
      text: item.note && item.note.note ? item.note.note : "+ Add a 1-line note…",
    });
    box.addEventListener("click", () => {
      const input = el("input", {
        class: "note-input",
        type: "text",
        value: item.note ? item.note.note : "",
        placeholder: "Why did you save this? (#tags supported)",
      });
      let saved = false;
      const save = async () => {
        if (saved) return;
        saved = true;
        try {
          const updated = await api(`/api/files/${item.file.id}/note`, {
            method: "PUT",
            body: JSON.stringify({ note: input.value.trim() }),
          });
          Object.assign(item, updated);
          toast("Note saved");
          render();
          refreshStats();
        } catch (err) {
          toast("Save failed: " + err.message);
          render();
        }
      };
      input.addEventListener("keydown", (e) => {
        if (e.key === "Enter") { e.preventDefault(); save(); }
        if (e.key === "Escape") { saved = true; render(); }
      });
      input.addEventListener("blur", save);
      box.replaceWith(input);
      input.focus();
    });
    return box;
  }

  function buildActions(item) {
    const ev = item.best_event;
    const url = safeHttpURL(ev && (ev.host_url || ev.referrer_url));
    const openUrl = safeHttpURL(ev && (ev.referrer_url || ev.host_url));
    const row = el("div", { class: "card-actions" });

    row.appendChild(el("button", {
      class: "action-btn",
      text: "Reveal",
      onclick: async () => {
        try {
          await api(`/api/files/${item.file.id}/reveal`, { method: "POST" });
        } catch (err) {
          toast("Reveal failed: " + err.message);
        }
      },
    }));

    if (url) {
      row.appendChild(el("button", {
        class: "action-btn",
        text: "Copy URL",
        onclick: async () => {
          try {
            await navigator.clipboard.writeText(url);
            toast("Copied sanitized URL");
          } catch (_) {
            toast("Clipboard unavailable");
          }
        },
      }));
    }

    if (openUrl) {
      row.appendChild(el("a", {
        class: "action-btn",
        href: openUrl,
        target: "_blank",
        rel: "noopener noreferrer",
        text: "Open source",
      }));
    }

    if (!item.file.is_missing) {
      row.appendChild(el("button", {
        class: "action-btn danger",
        text: "Trash",
        onclick: () => {
          state.trashTarget = item;
          trashFilename.textContent = item.file.current_path;
          trashDialog.showModal();
        },
      }));
    }

    return row;
  }

  function renderCards(items) {
    const groups = new Map();
    for (const item of items) {
      const domain = (item.best_event && item.best_event.source_domain) || "Unknown origin";
      const when = monthLabel((item.best_event && item.best_event.recorded_at) || item.file.first_seen_at);
      const key = `${domain} · ${when}`;
      if (!groups.has(key)) groups.set(key, { domain, list: [] });
      groups.get(key).list.push(item);
    }

    const frag = document.createDocumentFragment();
    for (const [label, group] of groups.entries()) {
      const { domain, list } = group;
      const total = list.reduce((acc, it) => acc + (it.file.file_size || 0), 0);
      const grid = el("div", { class: "card-grid" });
      for (const item of list) {
        const ev = item.best_event;
        const domain = (ev && ev.source_domain) || "";
        const initial = domain ? domain[0] : "?";
        const recorded = (ev && ev.recorded_at) || item.file.first_seen_at;
        const meta = el("div", { class: "meta-line" },
          el("span", { class: "dot " + confClass(ev), title: ev ? `Confidence: ${ev.confidence}%` : "No origin metadata" }),
          el("span", { text: fmtBytes(item.file.file_size) }),
          el("span", { text: "· " + relTime(recorded) }),
          ev && ev.source_app ? el("span", { class: "badge", text: ev.source_app }) : null,
          item.file.is_missing ? el("span", { class: "badge", text: "missing" }) : null,
        );

        const card = el("article", { class: "card" },
          el("div", { class: "card-top" },
            el("div", { class: "domain-badge", text: initial }),
            el("div", { class: "card-title-wrap" },
              el("h2", { class: "filename", title: item.file.current_path, text: item.file.filename }),
              meta,
            ),
          ),
          ev && ev.page_title ? el("p", { class: "page-title", title: ev.page_title, text: ev.page_title }) : null,
          ev && ev.host_url ? el("div", { class: "url-line", title: ev.host_url, text: ev.host_url }) : null,
          item.risk && item.risk.level && item.risk.level !== "none"
            ? el("div", null, el("span", { class: "badge " + item.risk.level, text: item.risk.reason }))
            : null,
          buildNoteControl(item),
          buildActions(item),
        );
        grid.appendChild(card);
      }

      const headerLabel = domain === "Unknown origin"
        ? el("span", { text: label })
        : el("button", {
            class: "group-link",
            title: `Filter by ${domain}`,
            text: label,
            onclick: () => {
              state.query = domain;
              searchEl.value = domain;
              load();
            },
          });

      frag.appendChild(el("section", { class: "group" },
        el("div", { class: "group-header" },
          headerLabel,
          el("span", { class: "group-count", text: `${list.length} · ${fmtBytes(total)}` }),
        ),
        grid,
      ));
    }
    if (state.category === "forgotten" && items.length > 0) {
      const totalAll = items.reduce((a, it) => a + (it.file.file_size || 0), 0);
      frag.prepend(el("div", { class: "summary-banner" },
        el("span", { text: `${items.length} old unannotated file(s) · ${fmtBytes(totalAll)} total` }),
        el("span", { text: "Read-only view — nothing is ever auto-deleted." }),
      ));
    }
    contentEl.replaceChildren(frag);
  }

  function renderTable(items) {
    const tbody = el("tbody");
    for (const item of items) {
      const ev = item.best_event;
      const recorded = (ev && ev.recorded_at) || item.file.first_seen_at;
      tbody.appendChild(el("tr", null,
        el("td", { title: item.file.current_path },
          el("strong", { text: item.file.filename }),
          item.risk && item.risk.level === "caution"
            ? el("div", null, el("span", { class: "badge caution", text: "Zone caution" }))
            : null,
        ),
        el("td", { class: "mono", text: (ev && ev.source_domain) || "—" }),
        el("td", { text: (ev && ev.source_app) || "—" }),
        el("td", { class: "mono", text: fmtBytes(item.file.file_size) }),
        el("td", { class: "mono muted", text: relTime(recorded) }),
        el("td", null, buildNoteControl(item)),
        el("td", null, buildActions(item)),
      ));
    }
    const tbl = el("table", null,
      el("thead", null,
        el("tr", null,
          el("th", { text: "File" }),
          el("th", { text: "Domain" }),
          el("th", { text: "App" }),
          el("th", { text: "Size" }),
          el("th", { text: "When" }),
          el("th", { text: "Note" }),
          el("th", { text: "Actions" }),
        ),
      ),
      tbody,
    );
    contentEl.replaceChildren(tbl);
  }

  function render() {
    if (!state.items || state.items.length === 0) {
      const hasFilter = Boolean(state.query || state.category !== "all");
      if (hasFilter) {
        contentEl.replaceChildren(el("div", { class: "empty" },
          el("span", { text: "No files match this filter. " }),
          el("button", {
            class: "link-inline",
            text: "Clear filters",
            onclick: () => {
              state.query = "";
              state.category = "all";
              searchEl.value = "";
              document.querySelectorAll(".pill").forEach((b) => {
                b.classList.toggle("active", b.dataset.cat === "all");
              });
              load();
            },
          }),
        ));
      } else {
        contentEl.replaceChildren(el("div", {
          class: "empty",
          text: "No files indexed yet. Click Rescan or run `wherefrom scan`.",
        }));
      }
      return;
    }
    if (state.view === "table") renderTable(state.items);
    else renderCards(state.items);
  }

  function csvCell(v) {
    const s = String(v == null ? "" : v);
    return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  }

  exportBtn.addEventListener("click", () => {
    const rows = [["filename", "path", "size_bytes", "domain", "app", "page_title", "host_url", "recorded_at", "confidence", "note"]];
    for (const item of (state.items || [])) {
      const ev = item.best_event || {};
      const note = item.note ? item.note.note : "";
      rows.push([
        item.file.filename,
        item.file.current_path,
        item.file.file_size,
        ev.source_domain || "",
        ev.source_app || "",
        ev.page_title || "",
        ev.host_url || "",
        ev.recorded_at || "",
        ev.confidence || "",
        note,
      ]);
    }
    const csv = rows.map((r) => r.map(csvCell).join(",")).join("\r\n");
    const blob = new Blob([csv], { type: "text/csv;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "wherefrom-export.csv";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    toast(`Exported ${(state.items || []).length} rows`);
  });

  let searchTimer = null;
  searchEl.addEventListener("input", () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      state.query = searchEl.value.trim();
      load();
    }, 120);
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "/" && document.activeElement !== searchEl && document.activeElement.tagName !== "INPUT") {
      e.preventDefault();
      searchEl.focus();
    } else if (e.key === "Escape" && !trashDialog.open && (searchEl.value || state.query)) {
      searchEl.value = "";
      state.query = "";
      load();
    }
  });

  document.querySelectorAll(".pill").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll(".pill").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      state.category = btn.dataset.cat;
      load();
    });
  });

  document.querySelectorAll(".btn-seg").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll(".btn-seg").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      state.view = btn.dataset.view;
      render();
    });
  });

  scanBtn.addEventListener("click", async () => {
    scanBtn.disabled = true;
    scanBtn.textContent = "Scanning…";
    try {
      const sums = await api("/api/scan", { method: "POST", body: "{}" });
      const total = (sums || []).reduce((a, s) => a + s.files_scanned, 0);
      toast(`Scanned ${total} files`);
      await load();
      await refreshStats();
    } catch (err) {
      toast("Scan failed: " + err.message);
    } finally {
      scanBtn.disabled = false;
      scanBtn.textContent = "Rescan";
    }
  });

  trashCancel.addEventListener("click", () => {
    state.trashTarget = null;
    trashDialog.close();
  });

  trashConfirm.addEventListener("click", async () => {
    const target = state.trashTarget;
    state.trashTarget = null;
    trashDialog.close();
    if (!target) return;
    try {
      await api(`/api/files/${target.file.id}/trash`, {
        method: "POST",
        body: JSON.stringify({ confirm: true }),
      });
      toast("Moved to Trash");
      await load();
      await refreshStats();
    } catch (err) {
      toast("Trash failed: " + err.message);
    }
  });

  refreshStats();
  load();
})();
