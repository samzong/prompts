const state = {
  prompts: [], folders: [], tags: [],
  settings: { shortcut: "CmdOrCtrl+Shift+P", shortcutEnabled: true, theme: "system", startAtLogin: false },
  version: "", dataDir: "", desktop: false,
  view: "list", folderId: "", tag: "", query: "", selectedId: "", editingId: "",
  varValues: Object.create(null), updateInfo: null, copiedKey: "",
};

function mountStaticIcons() {
  $("#brandLockup").prepend(el("span", { class: "brand-mark" }, icon("logo", 14)));
  $("#btnHideSide").replaceChildren(icon("sidebar", 15));
  $("#btnShowSide").replaceChildren(icon("sidebar", 15));
  $("#btnAddFolder").replaceChildren(icon("plus", 14));
  $("#btnAddTag").replaceChildren(icon("plus", 14));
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
    prompts: data.prompts || [], folders: data.folders || [], tags: data.tags || [],
    settings: data.settings || state.settings, version: data.version || "", dataDir: data.dataDir || "", desktop: !!data.desktop,
  });
  applyTheme(state.settings.theme);
  if (preserveEditor && state.view === "editor") { renderSidebar(); return; }
  render();
}
window.promptsReload = () => reload(true);

function filteredPrompts() {
  const q = state.query.trim().toLowerCase();
  return state.prompts
    .filter((p) => {
      if (state.folderId && p.folderId !== state.folderId) return false;
      if (state.tag === "__uncategorized__" && ((p.tags && p.tags.length > 0) || p.folderId)) return false;
      if (state.tag && state.tag !== "__uncategorized__" && !(p.tags || []).includes(state.tag)) return false;
      if (!q) return true;
      return p.title.toLowerCase().includes(q) || p.content.toLowerCase().includes(q) ||
        (p.description || "").toLowerCase().includes(q) || (p.tags || []).some((t) => t.toLowerCase().includes(q));
    })
    .sort((a, b) => new Date(b.updatedAt) - new Date(a.updatedAt));
}

function promptNameDialog(title, initial, onSave) {
  const dlg = $("#nameDialog"), input = $("#nameDialogInput");
  $("#nameDialogTitle").textContent = title;
  input.value = initial || "";
  $("#nameForm").onsubmit = async (e) => {
    e.preventDefault();
    const v = input.value.trim();
    if (!v) return;
    dlg.close();
    try { await onSave(v); await reload(); } catch (err) { toast(err.message, true); }
  };
  dlg.showModal();
  input.focus();
  input.select();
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

function navRow(icName, label, count, active, onClick, onRename, onDelete) {
  return el("div", { class: `nav-item${active ? " active" : ""}`, onclick: onClick },
    icon(icName, 14),
    el("span", { class: "nav-item-text" }, label),
    (onRename || onDelete) && el("span", { class: "nav-item-actions" },
      onRename && btn(null, "icon-btn", (e) => { e.stopPropagation(); onRename(); }, { title: "Rename" }, "edit"),
      onDelete && btn(null, "icon-btn danger-txt", (e) => { e.stopPropagation(); onDelete(); }, { title: "Delete" }, "trash")
    ),
    el("span", { class: "nav-count" }, count)
  );
}

function renderSidebar() {
  const uncat = state.prompts.filter((p) => (!p.tags || p.tags.length === 0) && !p.folderId).length;
  $("#navBase").replaceChildren(
    navRow("layers", "All Prompts", state.prompts.length, state.view === "list" && !state.folderId && !state.tag, () => {
      state.view = "list"; state.folderId = ""; state.tag = ""; render();
    }),
    navRow("inbox", "Uncategorized", uncat, state.view === "list" && state.tag === "__uncategorized__", () => {
      state.view = "list"; state.folderId = ""; state.tag = "__uncategorized__"; render();
    })
  );

  $("#navFolders").replaceChildren(
    ...(state.folders.length
      ? state.folders.map((f) => {
          const n = state.prompts.filter((p) => p.folderId === f.id).length;
          return navRow("folder", f.name, n, state.view === "list" && state.folderId === f.id,
            () => { state.view = "list"; state.folderId = f.id; state.tag = ""; render(); },
            () => promptNameDialog("Rename Folder", f.name, (name) => api("PUT", `/api/folders/${encodeURIComponent(f.id)}`, { name })),
            () => confirmDelete("Delete Folder", `Remove folder "${f.name}"? Prompts stay uncategorized.`, async () => {
              await api("DELETE", `/api/folders/${encodeURIComponent(f.id)}`);
              if (state.folderId === f.id) state.folderId = "";
            })
          );
        })
      : [el("div", { class: "nav-empty" }, "No folders")])
  );

  const tagCounts = new Map(state.tags.map((t) => [t.name, { id: t.id, count: 0 }]));
  for (const p of state.prompts) for (const name of p.tags || []) {
    const item = tagCounts.get(name) || { id: "", count: 0 };
    item.count++;
    tagCounts.set(name, item);
  }
  const tagEntries = [...tagCounts.entries()].sort(([a], [b]) => a.localeCompare(b));
  $("#navTags").replaceChildren(
    ...(tagEntries.length
      ? tagEntries.map(([name, info]) =>
          navRow("hash", name, info.count, state.view === "list" && state.tag === name,
            () => { state.view = "list"; state.folderId = ""; state.tag = state.tag === name ? "" : name; render(); },
            info.id && (() => promptNameDialog("Rename Tag", name, async (next) => {
              await api("PUT", `/api/tags/${encodeURIComponent(info.id)}`, { name: next });
              if (state.tag === name) state.tag = next;
            })),
            info.id && (() => confirmDelete("Delete Tag", `Remove "#${name}" from all prompts?`, async () => {
              await api("DELETE", `/api/tags/${encodeURIComponent(info.id)}`);
              if (state.tag === name) state.tag = "";
            }))
          )
        )
      : [el("div", { class: "nav-empty" }, "No tags")])
  );

  $("#btnSettings").classList.toggle("active", state.view === "settings");
  const copies = state.prompts.reduce((sum, p) => sum + (p.usageCount || 0), 0);
  $("#sideStats").textContent = `${state.prompts.length} ${state.prompts.length === 1 ? "prompt" : "prompts"} · ${copies} ${copies === 1 ? "copy" : "copies"}`;
}

function renderList() {
  const items = filteredPrompts();
  const folderMap = new Map(state.folders.map((f) => [f.id, f.name]));
  if (items.length === 0) {
    const filtered = !!(state.query || state.folderId || state.tag);
    return el("div", { class: "empty" },
      el("div", { class: "empty-ic" }, icon(filtered ? "search" : "prompt", 20)),
      el("p", { class: "empty-title" }, filtered ? "No matching prompts" : "Your prompt library is empty"),
      el("p", { class: "empty-sub" }, filtered ? "Try a different keyword or clear the active filter." : "Create a reusable prompt template with {variables}."),
      !filtered && btn("Create First Prompt", "btn primary", () => { state.editingId = ""; state.view = "editor"; render(); }, null, "plus")
    );
  }
  return el("div", { class: "prompt-list" }, ...items.map((p) => {
    const copied = state.copiedKey === p.id;
    const folderName = p.folderId ? folderMap.get(p.folderId) : "";
    return el("div", { class: "card", onclick: () => { state.selectedId = p.id; state.varValues = Object.create(null); state.view = "detail"; render(); } },
      el("div", { class: "card-main" },
        el("div", { class: "card-head" }, el("div", { class: "card-title" }, p.title)),
        el("p", { class: "card-snippet" }, p.description || p.content),
        el("div", { class: "card-meta" },
          folderName && el("span", { class: "pill" }, icon("folder", 12), folderName),
          ...(p.tags || []).slice(0, 3).map((t) => el("span", { class: "pill" }, `#${t}`)),
          p.variables?.length > 0 && el("span", { class: "pill var" }, icon("braces", 12), `${p.variables.length}`),
          el("span", null, `${p.usageCount || 0} ${p.usageCount === 1 ? "use" : "uses"}`),
          el("span", { class: "meta-dot" }, "·"),
          el("span", null, new Date(p.updatedAt).toLocaleDateString())
        )
      ),
      el("div", { class: "card-actions" },
        btn(copied ? "Copied" : "Copy", `btn sm${copied ? " copied" : ""}`, (e) => { e.stopPropagation(); copyPrompt(p.id, null, p.id); }, { "data-copy-key": p.id, "data-copy-label": "Copy" }, copied ? "check" : "copy"),
        btn(null, "icon-btn", (e) => { e.stopPropagation(); state.editingId = p.id; state.view = "editor"; render(); }, { title: "Edit" }, "edit"),
        btn(null, "icon-btn danger-txt", (e) => {
          e.stopPropagation();
          confirmDelete("Delete Prompt", `Delete "${p.title}"?`, () => api("DELETE", `/api/prompts/${encodeURIComponent(p.id)}`));
        }, { title: "Delete" }, "trash")
      )
    );
  }));
}

function renderDetail() {
  const p = state.prompts.find((x) => x.id === state.selectedId);
  if (!p) { state.view = "list"; return renderList(); }
  const vars = p.variables || [];
  const folder = state.folders.find((f) => f.id === p.folderId);
  const rawBox = el("pre", { class: "code-box" });
  rawBox.append(highlightedNodes(p.content));
  const processedBox = el("pre", { class: "code-box" }, substituteVars(p.content, state.varValues));
  const rawCopied = state.copiedKey === `${p.id}:raw`;
  const fillCopied = state.copiedKey === `${p.id}:fill`;

  const meta = el("div", { class: "detail-meta" },
    folder && el("span", { class: "pill" }, icon("folder", 12), folder.name),
    ...(p.tags || []).map((t) => el("span", { class: "pill" }, `#${t}`)),
    vars.length > 0 && el("span", { class: "pill var" }, icon("braces", 12), `${vars.length} ${vars.length === 1 ? "variable" : "variables"}`),
    el("span", { class: "muted tabular" }, `${p.usageCount || 0} ${p.usageCount === 1 ? "use" : "uses"} · Updated ${new Date(p.updatedAt).toLocaleDateString()}`)
  );

  const rawCls = rawCopied ? "btn sm copied" : vars.length > 0 ? "btn sm" : "btn sm primary";
  const left = el("div", { class: "panel", style: "margin:0" },
    el("div", { class: "panel-head" },
      el("span", { class: "panel-title" }, icon("prompt", 14), "Template"),
      el("div", { class: "card-actions", style: "opacity:1" },
        btn(rawCopied ? "Copied" : "Copy Raw", rawCls, () => copyPrompt(p.id, null, `${p.id}:raw`), { "data-copy-key": `${p.id}:raw`, "data-copy-label": "Copy Raw", "data-copy-primary": vars.length === 0 ? "1" : "0" }, rawCopied ? "check" : "copy"),
        btn("Edit", "btn sm", () => { state.editingId = p.id; state.view = "editor"; render(); }, null, "edit"),
        btn(null, "icon-btn danger-txt", () => confirmDelete("Delete Prompt", `Delete "${p.title}"?`, async () => {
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
  const folder = state.folders.find((f) => f.id === state.folderId);
  $("#viewTitle").textContent =
    state.view === "settings" ? "Settings"
      : state.view === "editor" ? (state.editingId ? "Edit Prompt" : "New Prompt")
        : state.view === "detail" ? (state.prompts.find((p) => p.id === state.selectedId)?.title || "Prompt")
          : folder ? folder.name : state.tag === "__uncategorized__" ? "Uncategorized" : state.tag ? `#${state.tag}` : "All Prompts";
  const actions = { render, reload };
  $("#main").replaceChildren(
    state.view === "detail" ? renderDetail()
      : state.view === "editor" ? renderEditor(state, actions)
        : state.view === "settings" ? renderSettings(state, actions)
          : renderList()
  );
}

$("#btnHideSide").onclick = () => { $("#shell").classList.add("collapsed"); $("#btnShowSide").hidden = false; };
$("#btnShowSide").onclick = () => { $("#shell").classList.remove("collapsed"); $("#btnShowSide").hidden = true; };
$("#btnBack").onclick = () => { state.view = "list"; render(); };
$("#btnNewPrompt").onclick = () => { state.editingId = ""; state.view = "editor"; render(); };
$("#btnSettings").onclick = () => { state.view = "settings"; render(); };
$("#btnAddFolder").onclick = () => promptNameDialog("New Folder", "", (name) => api("POST", "/api/folders", { name }));
$("#btnAddTag").onclick = () => promptNameDialog("New Tag", "", (name) => api("POST", "/api/tags", { name }));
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
