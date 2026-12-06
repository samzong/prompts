const state = {
  prompts: [], sources: [],
  settings: { sources: [], shortcut: "CmdOrCtrl+Shift+P", shortcutEnabled: true, autoPaste: true, theme: "system", startAtLogin: false },
  version: "", dataDir: "", desktop: false, platform: "", axTrusted: false,
  view: "list", source: "", tag: "", query: "", selectedId: "", editingId: "",
  varValues: Object.create(null), copiedKey: "",
};

function mountStaticIcons() {
  $("#btnAddSource").replaceChildren(icon("plus", 14));
  $("#btnSettings").replaceChildren(icon("sliders", 15), el("span", { class: "nav-item-text" }, "Settings"));
  $("#btnBack").replaceChildren(icon("back", 14), "Back");
  $("#searchIcon").replaceChildren(icon("search", 14));
  $("#btnNewPrompt").replaceChildren(icon("plus", 14), "New Prompt");
}
mountStaticIcons();

async function copyPrompt(id, variables, key) {
  const k = key || id;
  try {
    const res = await api("POST", `/api/prompts/${encodeURIComponent(id)}/copy`, variables ? { variables } : {});
    if (!res.copied && navigator.clipboard) await navigator.clipboard.writeText(res.content);
    state.copiedKey = k;
    toast("Copied to clipboard");
    await reload(true);
    setTimeout(() => {
      if (state.copiedKey !== k) return;
      state.copiedKey = "";
      document.querySelectorAll(`[data-copy-key="${CSS.escape(k)}"]`).forEach((b) => {
        b.classList.remove("copied");
        if (b.dataset.copyPrimary === "1") b.classList.add("primary");
        b.replaceChildren(icon("copy", 14), b.dataset.copyLabel || "Copy");
      });
    }, 1200);
  } catch (e) { toast(e.message, true); }
}

async function reload(preserveEditor = false) {
  const data = await api("GET", "/api/state");
  Object.assign(state, {
    prompts: data.prompts || [], sources: data.sources || [],
    settings: data.settings || state.settings, version: data.version || "", dataDir: data.dataDir || "",
    desktop: !!data.desktop, platform: data.platform || "", axTrusted: !!data.accessibilityTrusted,
  });
  document.documentElement.classList.toggle("desktop-mac", state.desktop && IS_MAC);
  if (state.desktop && !window._wailsRuntimeLoaded) {
    window._wailsRuntimeLoaded = true;
    import("/wails/runtime.js").catch(() => {});
  }
  applyTheme(state.settings.theme);
  if (preserveEditor && state.view === "editor") { renderSidebar(); return; }
  render();
}
window.promptsReload = () => reload(true);

function filteredPrompts() {
  const q = state.query.trim().toLowerCase();
  return state.prompts
    .filter((p) => {
      if (state.source && p.source !== state.source) return false;
      if (state.tag && !(p.tags || []).includes(state.tag)) return false;
      if (!q) return true;
      return (p.slug || "").toLowerCase().includes(q) || p.title.toLowerCase().includes(q) ||
        p.content.toLowerCase().includes(q) || (p.description || "").toLowerCase().includes(q) ||
        (p.tags || []).some((t) => t.toLowerCase().includes(q));
    })
    .sort((a, b) => (b.usageCount || 0) - (a.usageCount || 0) || new Date(b.updatedAt) - new Date(a.updatedAt));
}

function promptPathDialog(title, placeholder, onSave) {
  const dlg = $("#nameDialog"), input = $("#nameDialogInput");
  $("#nameDialogTitle").textContent = title;
  input.value = "";
  input.placeholder = placeholder || "";
  $("#nameForm").onsubmit = async (e) => {
    e.preventDefault();
    const v = input.value.trim();
    if (!v) return;
    dlg.close();
    try { await onSave(v); await reload(); } catch (err) { toast(err.message, true); }
  };
  dlg.showModal();
  input.focus();
}

function confirmDelete(title, message, onConfirm) {
  const dlg = $("#confirmDialog");
  $("#confirmTitle").textContent = title;
  $("#confirmMsg").textContent = message;
  $("#confirmForm").onsubmit = async (e) => {
    e.preventDefault();
    dlg.close();
    try { await onConfirm(); await reload(); } catch (err) { toast(err.message, true); }
  };
  dlg.showModal();
}

async function addSourceFolder() {
  if (state.desktop) {
    try {
      const res = await api("POST", "/api/sources/pick");
      if (res) { toast(`Mounted ${res.name}`); await reload(); }
    } catch (err) { toast(err.message, true); }
    return;
  }
  promptPathDialog("Add Prompt Folder", "~/.agents/commands", async (path) => {
    const res = await api("POST", "/api/sources", { path });
    toast(`Mounted ${res.name}`);
  });
}

function navRow(icName, label, count, active, onClick, actions) {
  return el("div", { class: `nav-item${active ? " active" : ""}`, onclick: onClick },
    icon(icName, 14),
    el("span", { class: "nav-item-text" }, label),
    actions && actions.length > 0 && el("span", { class: "nav-item-actions" }, ...actions),
    el("span", { class: "nav-count" }, count)
  );
}

function renderSidebar() {
  $("#navBase").replaceChildren(
    navRow("layers", "All Prompts", state.prompts.length, state.view === "list" && !state.source && !state.tag, () => {
      state.view = "list"; state.source = ""; state.tag = ""; render();
    })
  );

  $("#btnAddSource").hidden = !state.desktop;
  $("#navSources").replaceChildren(
    ...(state.sources.length
      ? state.sources.map((src) => {
          const rowActions = state.desktop
            ? [
                btn(null, "icon-btn", (e) => {
                  e.stopPropagation();
                  api("POST", "/api/open-data-dir", { path: src.path }).catch((err) => toast(err.message, true));
                }, { title: "Open in Finder" }, "folderOpen"),
                btn(null, "icon-btn danger-txt", (e) => {
                  e.stopPropagation();
                  confirmDelete("Unmount Folder", `Remove "${src.name}" from Prompts? Markdown files on disk are not deleted.`, async () => {
                    await api("DELETE", "/api/sources", { path: src.path });
                    if (state.source === src.path) state.source = "";
                  });
                }, { title: "Unmount" }, "close"),
              ]
            : [];
          return navRow("folder", src.name, src.count, state.view === "list" && state.source === src.path,
            () => { state.view = "list"; state.source = src.path; state.tag = ""; render(); },
            rowActions
          );
        })
      : [el("div", { class: "nav-empty" }, "No folders")])
  );

  const tagCounts = new Map();
  for (const p of state.prompts) for (const name of p.tags || []) {
    tagCounts.set(name, (tagCounts.get(name) || 0) + 1);
  }
  const tagEntries = [...tagCounts.entries()].sort(([a], [b]) => a.localeCompare(b));
  $("#navTags").replaceChildren(
    ...(tagEntries.length
      ? tagEntries.map(([name, count]) =>
          navRow("hash", name, count, state.view === "list" && state.tag === name,
            () => { state.view = "list"; state.source = ""; state.tag = state.tag === name ? "" : name; render(); }
          )
        )
      : [el("div", { class: "nav-empty" }, "No tags")])
  );

  $("#btnSettings").classList.toggle("active", state.view === "settings");
}

function renderList() {
  const items = filteredPrompts();
  const sourceMap = new Map(state.sources.map((s) => [s.path, s.name]));
  const multiSource = state.sources.length > 1;
  if (items.length === 0) {
    const filtered = !!(state.query || state.source || state.tag);
    return el("div", { class: "empty" },
      el("div", { class: "empty-ic" }, icon(filtered ? "search" : "prompt", 20)),
      el("p", { class: "empty-title" }, filtered ? "No matching prompts" : "No Markdown prompts found"),
      el("p", { class: "empty-sub" }, filtered ? "Try another keyword or clear the active filter." : "Create a prompt or mount a folder like ~/.agents/commands."),
      !filtered && btn("Create First Prompt", "btn primary", () => { state.editingId = ""; state.view = "editor"; render(); }, null, "plus")
    );
  }
  return el("div", { class: "prompt-list" }, ...items.map((p) => {
    const copied = state.copiedKey === p.id;
    const srcLabel = multiSource ? sourceMap.get(p.source) : "";
    const locLabel = p.folder ? (srcLabel ? `${srcLabel}/${p.folder}` : p.folder) : srcLabel;
    const hasMeta = !!(locLabel || (p.tags && p.tags.length) || p.variables?.length);
    return el("div", { class: "card", onclick: () => { state.selectedId = p.id; state.varValues = Object.create(null); state.view = "detail"; render(); } },
      el("div", { class: "card-main" },
        el("div", { class: "card-head" }, el("div", { class: "card-title" }, p.title)),
        el("p", { class: "card-snippet" }, p.description || p.content),
        hasMeta && el("div", { class: "card-meta" },
          locLabel && el("span", { class: "pill" }, icon("folder", 12), locLabel),
          ...(p.tags || []).slice(0, 3).map((t) => el("span", { class: "pill" }, `#${t}`)),
          p.variables?.length > 0 && el("span", { class: "pill var" }, icon("braces", 12), `${p.variables.length}`)
        )
      ),
      el("div", { class: "card-actions" },
        btn(copied ? "Copied" : "Copy", `btn sm${copied ? " copied" : ""}`, (e) => { e.stopPropagation(); copyPrompt(p.id, null, p.id); }, { "data-copy-key": p.id, "data-copy-label": "Copy" }, copied ? "check" : "copy"),
        btn(null, "icon-btn", (e) => { e.stopPropagation(); state.editingId = p.id; state.view = "editor"; render(); }, { title: "Edit" }, "edit"),
        btn(null, "icon-btn danger-txt", (e) => {
          e.stopPropagation();
          confirmDelete("Delete Markdown File", `Delete "${p.relPath}" from disk?`, () => api("DELETE", `/api/prompts/${encodeURIComponent(p.id)}`));
        }, { title: "Delete" }, "trash")
      )
    );
  }));
}

function renderDetail() {
  const p = state.prompts.find((x) => x.id === state.selectedId);
  if (!p) { state.view = "list"; return renderList(); }
  const vars = p.variables || [];
  const src = state.sources.find((s) => s.path === p.source);
  const rawBox = el("pre", { class: "code-box" });
  rawBox.append(highlightedNodes(p.content));
  const processedBox = el("pre", { class: "code-box" }, substituteVars(p.content, state.varValues));
  const rawCopied = state.copiedKey === `${p.id}:raw`;
  const fillCopied = state.copiedKey === `${p.id}:fill`;

  const meta = el("div", { class: "detail-meta" },
    src && el("span", { class: "pill" }, icon("folder", 12), src.name),
    el("span", { class: "pill mono-pill" }, p.relPath),
    ...(p.tags || []).map((t) => el("span", { class: "pill" }, `#${t}`)),
    vars.length > 0 && el("span", { class: "pill var" }, icon("braces", 12), `${vars.length} ${vars.length === 1 ? "variable" : "variables"}`)
  );

  const rawCls = rawCopied ? "btn sm copied" : vars.length > 0 ? "btn sm" : "btn sm primary";
  const left = el("div", { class: "panel", style: "margin:0" },
    el("div", { class: "panel-head" },
      el("span", { class: "panel-title" }, icon("prompt", 14), "Template"),
      el("div", { class: "card-actions", style: "opacity:1" },
        btn(rawCopied ? "Copied" : "Copy Raw", rawCls, () => copyPrompt(p.id, null, `${p.id}:raw`), { "data-copy-key": `${p.id}:raw`, "data-copy-label": "Copy Raw", "data-copy-primary": vars.length === 0 ? "1" : "0" }, rawCopied ? "check" : "copy"),
        btn("Edit", "btn sm", () => { state.editingId = p.id; state.view = "editor"; render(); }, null, "edit"),
        btn(null, "icon-btn danger-txt", () => confirmDelete("Delete Markdown File", `Delete "${p.relPath}" from disk?`, async () => {
          await api("DELETE", `/api/prompts/${encodeURIComponent(p.id)}`);
          state.view = "list";
        }), { title: "Delete" }, "trash")
      )
    ),
    p.description && el("p", { class: "muted", style: "margin:0 0 12px" }, p.description),
    rawBox
  );

  if (vars.length === 0) return el("div", { class: "detail-wrap" }, meta, el("div", { class: "detail-grid" }, left));

  const right = el("div", { class: "panel", style: "margin:0" },
    el("div", { class: "panel-head" },
      el("span", { class: "panel-title" }, icon("braces", 14), "Fill Variables"),
      btn(fillCopied ? "Copied" : "Copy Filled", `btn sm${fillCopied ? " copied" : " primary"}`, () => copyPrompt(p.id, state.varValues, `${p.id}:fill`), { "data-copy-key": `${p.id}:fill`, "data-copy-label": "Copy Filled", "data-copy-primary": "1" }, fillCopied ? "check" : "copy")
    ),
    ...vars.map((v) => el("div", { class: "field" }, el("label", null, `{${v}}`),
      el("input", {
        type: "text",
        value: Object.hasOwn(state.varValues, v) ? state.varValues[v] : "",
        placeholder: `Value for ${v}`,
        oninput: (e) => { state.varValues[v] = e.target.value; processedBox.textContent = substituteVars(p.content, state.varValues); },
      })
    )),
    el("div", { class: "field" }, el("label", null, "Live Preview"), processedBox)
  );
  return el("div", { class: "detail-wrap" }, meta, el("div", { class: "detail-grid has-vars" }, left, right));
}

function render() {
  renderSidebar();
  const isList = state.view === "list";
  $("#btnBack").hidden = isList;
  $("#searchWrap").hidden = !isList;
  $("#btnNewPrompt").hidden = !isList;
  const src = state.sources.find((s) => s.path === state.source);
  $("#viewTitle").textContent =
    state.view === "settings" ? "Settings"
      : state.view === "editor" ? (state.editingId ? "Edit Prompt" : "New Prompt")
        : state.view === "detail" ? (state.prompts.find((p) => p.id === state.selectedId)?.title || "Prompt")
          : src ? src.name : state.tag ? `#${state.tag}` : "All Prompts";
  const actions = { render, reload, addSourceFolder, confirmDelete };
  $("#main").replaceChildren(
    state.view === "detail" ? renderDetail()
      : state.view === "editor" ? renderEditor(state, actions)
        : state.view === "settings" ? renderSettings(state, actions)
          : renderList()
  );
}

$("#btnBack").onclick = () => { state.view = "list"; render(); };
$("#btnNewPrompt").onclick = () => { state.editingId = ""; state.view = "editor"; render(); };
$("#btnSettings").onclick = () => { state.view = "settings"; render(); };
$("#btnAddSource").onclick = addSourceFolder;
$("#nameDialogCancel").onclick = () => $("#nameDialog").close();
$("#confirmCancel").onclick = () => $("#confirmDialog").close();
$("#searchInput").oninput = (e) => { state.query = e.target.value; render(); };

document.addEventListener("keydown", (e) => {
  if (e.key === "/" && !["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement.tagName)) {
    e.preventDefault();
    if (state.view !== "list") { state.view = "list"; render(); }
    $("#searchInput").focus();
  } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "n") {
    e.preventDefault();
    state.editingId = "";
    state.view = "editor";
    render();
  } else if (e.key === "Escape" && state.view !== "list" && !document.querySelector("dialog[open]")) {
    state.view = "list";
    render();
  }
});

reload().catch((err) => toast(err.message, true));
