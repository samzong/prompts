const state = {
  prompts: [], folders: [], tags: [],
  settings: { shortcut: "CmdOrCtrl+Shift+P", shortcutEnabled: true, theme: "system", startAtLogin: false },
  version: "", dataDir: "", desktop: false,
  view: "list", folderId: "", tag: "", query: "", selectedId: "", editingId: "", varValues: {}, updateInfo: null,
};

async function copyPrompt(id, variables) {
  try {
    const res = await api("POST", `/api/prompts/${encodeURIComponent(id)}/copy`, variables ? { variables } : {});
    if (!res.copied && navigator.clipboard) await navigator.clipboard.writeText(res.content);
    toast("Copied to clipboard");
    await reload();
  } catch (e) { toast(e.message, true); }
}

async function reload(preserveEditor = false) {
  const data = await api("GET", "/api/state");
  Object.assign(state, {
    prompts: data.prompts || [], folders: data.folders || [], tags: data.tags || [],
    settings: data.settings || state.settings, version: data.version || "", dataDir: data.dataDir || "", desktop: !!data.desktop,
  });
  applyTheme(state.settings.theme);
  if (preserveEditor && state.view === "editor") {
    renderSidebar();
    return;
  }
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

function navRow(label, count, active, onClick, onRename, onDelete) {
  return el("div", { class: `nav-item${active ? " active" : ""}`, onclick: onClick },
    el("span", { class: "nav-item-text" }, label),
    (onRename || onDelete) && el("span", { class: "nav-item-actions" },
      onRename && btn("✎", "icon-btn", (e) => { e.stopPropagation(); onRename(); }, { title: "Rename" }),
      onDelete && btn("×", "icon-btn", (e) => { e.stopPropagation(); onDelete(); }, { title: "Delete" })
    ),
    el("span", { class: "muted" }, count)
  );
}

function renderSidebar() {
  const uncat = state.prompts.filter((p) => (!p.tags || p.tags.length === 0) && !p.folderId).length;
  $("#navBase").replaceChildren(
    navRow("All", state.prompts.length, state.view === "list" && !state.folderId && !state.tag, () => { state.view = "list"; state.folderId = ""; state.tag = ""; render(); }),
    navRow("Uncategorized", uncat, state.view === "list" && state.tag === "__uncategorized__", () => { state.view = "list"; state.folderId = ""; state.tag = "__uncategorized__"; render(); })
  );
  $("#navFolders").replaceChildren(...state.folders.map((f) => {
    const n = state.prompts.filter((p) => p.folderId === f.id).length;
    return navRow(f.name, n, state.view === "list" && state.folderId === f.id,
      () => { state.view = "list"; state.folderId = f.id; state.tag = ""; render(); },
      () => promptNameDialog("Rename Folder", f.name, (name) => api("PUT", `/api/folders/${f.id}`, { name })),
      () => confirmDelete("Delete Folder", `Remove folder "${f.name}"? Prompts stay uncategorized.`, async () => {
        await api("DELETE", `/api/folders/${f.id}`);
        if (state.folderId === f.id) state.folderId = "";
      })
    );
  }));
  const tagCounts = new Map(state.tags.map((t) => [t.name, { id: t.id, count: 0 }]));
  for (const p of state.prompts) for (const name of p.tags || []) {
    const item = tagCounts.get(name) || { id: "", count: 0 };
    item.count++;
    tagCounts.set(name, item);
  }
  $("#navTags").replaceChildren(...[...tagCounts.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([name, info]) =>
    navRow(`#${name}`, info.count, state.view === "list" && state.tag === name,
      () => { state.view = "list"; state.folderId = ""; state.tag = state.tag === name ? "" : name; render(); },
      info.id && (() => promptNameDialog("Rename Tag", name, async (next) => {
        await api("PUT", `/api/tags/${info.id}`, { name: next });
        if (state.tag === name) state.tag = next;
      })),
      info.id && (() => confirmDelete("Delete Tag", `Remove "#${name}" from all prompts?`, async () => {
        await api("DELETE", `/api/tags/${info.id}`);
        if (state.tag === name) state.tag = "";
      }))
    )
  ));
  $("#btnSettings").classList.toggle("active", state.view === "settings");
  const copies = state.prompts.reduce((sum, p) => sum + (p.usageCount || 0), 0);
  $("#sideStats").textContent = `${state.prompts.length} ${state.prompts.length === 1 ? "prompt" : "prompts"} · ${copies} ${copies === 1 ? "copy" : "copies"}`;
}

function renderList() {
  const items = filteredPrompts();
  if (items.length === 0) {
    return el("div", { class: "empty" },
      el("p", null, state.query || state.folderId || state.tag ? "No matching prompts." : "No prompts yet."),
      !state.query && btn("Create First Prompt", "btn primary", () => { state.editingId = ""; state.view = "editor"; render(); })
    );
  }
  return el("div", { class: "prompt-list" }, ...items.map((p) =>
    el("div", { class: "card", onclick: () => { state.selectedId = p.id; state.varValues = {}; state.view = "detail"; render(); } },
      el("div", { class: "card-main" },
        el("div", { class: "card-title" }, p.title),
        el("p", { class: "card-snippet" }, p.description || p.content),
        el("div", { class: "card-meta" },
          ...(p.tags || []).slice(0, 4).map((t) => el("span", { class: "pill" }, `#${t}`)),
          p.variables?.length > 0 && el("span", { class: "pill var" }, `${p.variables.length} vars`),
          el("span", null, `${p.usageCount || 0} uses`),
          el("span", null, new Date(p.updatedAt).toLocaleDateString())
        )
      ),
      el("div", { class: "card-actions" },
        btn("Copy", "btn sm", (e) => { e.stopPropagation(); copyPrompt(p.id); }),
        btn("Edit", "btn sm ghost", (e) => { e.stopPropagation(); state.editingId = p.id; state.view = "editor"; render(); }),
        btn("Delete", "btn sm ghost", (e) => {
          e.stopPropagation();
          confirmDelete("Delete Prompt", `Delete "${p.title}"?`, () => api("DELETE", `/api/prompts/${p.id}`));
        })
      )
    )
  ));
}

function renderDetail() {
  const p = state.prompts.find((x) => x.id === state.selectedId);
  if (!p) { state.view = "list"; return renderList(); }
  const vars = p.variables || [];
  const rawBox = el("pre", { class: "code-box" });
  rawBox.append(highlightedNodes(p.content));
  const processedBox = el("pre", { class: "code-box" }, substituteVars(p.content, state.varValues));
  const left = el("div", { class: "panel", style: "margin:0" },
    el("div", { class: "row" }, el("strong", null, "Template"),
      el("div", { class: "card-actions" },
        btn("Copy Raw", "btn sm primary", () => copyPrompt(p.id)),
        btn("Edit", "btn sm", () => { state.editingId = p.id; state.view = "editor"; render(); }),
        btn("Delete", "btn sm ghost", () => confirmDelete("Delete Prompt", `Delete "${p.title}"?`, async () => {
          await api("DELETE", `/api/prompts/${p.id}`);
          state.view = "list";
        }))
      )
    ),
    p.description && el("p", { class: "muted" }, p.description),
    rawBox
  );
  if (vars.length === 0) return el("div", { class: "detail-grid" }, left);
  const right = el("div", { class: "panel", style: "margin:0" },
    el("div", { class: "row" }, el("strong", null, "Variables"), btn("Copy Filled", "btn sm primary", () => copyPrompt(p.id, state.varValues))),
    ...vars.map((v) => el("div", { class: "field" }, el("label", null, `{${v}}`),
      el("input", {
        type: "text", value: state.varValues[v] || "", placeholder: `Value for ${v}`,
        oninput: (e) => { state.varValues[v] = e.target.value; processedBox.textContent = substituteVars(p.content, state.varValues); },
      })
    )),
    el("div", { class: "field" }, el("label", null, "Preview"), processedBox)
  );
  return el("div", { class: "detail-grid has-vars" }, left, right);
}

function renderEditor() {
  const cur = state.prompts.find((x) => x.id === state.editingId);
  let selectedTags = [...(cur?.tags || [])];
  const titleIn = el("input", { type: "text", value: cur?.title || "", placeholder: "Descriptive title", required: true });
  const descIn = el("input", { type: "text", value: cur?.description || "", placeholder: "Optional summary" });
  const folderSel = el("select", null, el("option", { value: "" }, "No folder"),
    ...state.folders.map((f) => el("option", { value: f.id, selected: (cur ? cur.folderId : state.folderId) === f.id }, f.name))
  );
  const contentIn = el("textarea", { placeholder: "Use {variable} placeholders for dynamic fields." }, cur?.content || "");
  const varsRow = el("div", { class: "card-meta" });
  const tagsBox = el("div", { class: "tag-picker" });
  const newTagIn = el("input", {
    type: "text", placeholder: "Add tag + Enter",
    onkeydown: (e) => {
      if (e.key !== "Enter") return;
      e.preventDefault();
      e.stopPropagation();
      const t = newTagIn.value.trim();
      if (t && !selectedTags.includes(t)) { selectedTags.push(t); renderTags(); }
      newTagIn.value = "";
      newTagIn.focus();
    },
  });
  const renderVars = () => varsRow.replaceChildren(
    el("span", { class: "muted" }, `${contentIn.value.length} chars`),
    ...extractVariables(contentIn.value).map((v) => el("span", { class: "pill var" }, `{${v}}`))
  );
  const renderTags = () => {
    const names = [...new Set([...state.tags.map((t) => t.name), ...selectedTags])].sort();
    tagsBox.replaceChildren(...names.map((name) => {
      const active = selectedTags.includes(name);
      return btn(`#${name}`, `btn sm${active ? " primary" : ""}`, () => {
        selectedTags = active ? selectedTags.filter((x) => x !== name) : [...selectedTags, name];
        renderTags();
      });
    }), newTagIn);
  };
  contentIn.addEventListener("input", renderVars);
  renderVars();
  renderTags();
  const save = async (e) => {
    if (e) e.preventDefault();
    const payload = { title: titleIn.value.trim(), description: descIn.value.trim(), content: contentIn.value.trim(), folderId: folderSel.value, tags: selectedTags };
    if (!payload.title || !payload.content) return toast("Title and content are required", true);
    try {
      for (const name of selectedTags) {
        if (!state.tags.some((t) => t.name.toLowerCase() === name.toLowerCase())) await api("POST", "/api/tags", { name });
      }
      const saved = cur ? await api("PUT", `/api/prompts/${cur.id}`, payload) : await api("POST", "/api/prompts", payload);
      state.selectedId = saved.id;
      state.view = "detail";
      toast(cur ? "Prompt updated" : "Prompt created");
      await reload();
    } catch (err) { toast(err.message, true); }
  };
  const form = el("form", { class: "panel", onsubmit: save },
    el("div", { class: "field" }, el("label", null, "Title"), titleIn),
    el("div", { class: "field" }, el("label", null, "Description"), descIn),
    el("div", { class: "field" }, el("label", null, "Folder"), folderSel),
    el("div", { class: "field" }, el("label", null, "Tags"), tagsBox),
    el("div", { class: "field" }, el("label", null, "Content"), contentIn, varsRow),
    el("div", { class: "modal-actions" },
      btn("Cancel", "btn ghost", () => { state.view = cur ? "detail" : "list"; render(); }),
      el("button", { type: "submit", class: "btn primary" }, cur ? "Save Changes" : "Create Prompt")
    )
  );
  form.addEventListener("keydown", (e) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") { e.preventDefault(); save(); } });
  setTimeout(() => titleIn.focus(), 0);
  return form;
}

function recordShortcut(e) {
  e.preventDefault();
  if (["Control", "Meta", "Alt", "Shift"].includes(e.key)) return "";
  const parts = [];
  if (e.metaKey || e.ctrlKey) parts.push("CmdOrCtrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  if (!parts.length) return "";
  const code = e.code || "";
  let key = "";
  if (code.startsWith("Key") && code.length === 4) key = code.slice(3);
  else if (code.startsWith("Digit") && code.length === 6) key = code.slice(5);
  else if (code === "Space") key = "Space";
  else if (code.startsWith("Arrow")) key = code.slice(5);
  else if (code === "PageUp") key = "Page Up";
  else if (code === "PageDown") key = "Page Down";
  else if (/^F([1-9]|1[0-2])$/.test(code)) key = code;
  else key = e.key === " " ? "Space" : e.key.length === 1 ? e.key.toUpperCase() : e.key;
  parts.push(key);
  return parts.join("+");
}

function renderSettings() {
  const s = state.settings;
  const saveSettings = async (patch) => {
    try {
      state.settings = await api("PUT", "/api/settings", { ...state.settings, ...patch });
      applyTheme(state.settings.theme);
      toast("Settings saved");
    } catch (err) { toast(err.message, true); }
    render();
  };
  const shortcutIn = el("input", {
    type: "text", value: s.shortcut, readOnly: true, disabled: !s.shortcutEnabled || !state.desktop,
    style: "width:210px;padding:6px 10px;border:1px solid var(--border);border-radius:6px;background:var(--bg);cursor:pointer",
    onkeydown: (e) => { const combo = recordShortcut(e); if (combo) saveSettings({ shortcut: combo }); },
  });
  const updateStatus = el("div", { class: "muted" });
  if (state.updateInfo) {
    const u = state.updateInfo;
    updateStatus.replaceChildren(u.hasUpdate
      ? el("span", null, `New version v${u.latest} available · `, el("code", null, u.homebrew),
          u.url && " · ",
          u.url && btn("Open Release", "btn sm ghost", () => (state.desktop ? api("POST", "/api/open-url", { url: u.url }) : window.open(u.url, "_blank", "noopener,noreferrer"))))
      : `Up to date (v${u.current})`);
  }
  return el("div", null,
    el("div", { class: "panel" },
      el("div", { class: "row" },
        el("div", null, el("strong", null, "Theme"), el("div", { class: "muted" }, "Applied immediately across windows")),
        el("div", { class: "seg" }, ...["system", "light", "dark"].map((m) =>
          btn(m[0].toUpperCase() + m.slice(1), s.theme === m ? "active" : "", () => saveSettings({ theme: m }))
        ))
      ),
      state.desktop && el("div", { class: "row" },
        el("div", null, el("strong", null, "Global Quick Picker"), el("div", { class: "muted" }, "Focus box and press modifier + key")),
        el("div", { class: "top-right" },
          el("input", { type: "checkbox", checked: s.shortcutEnabled, onchange: (e) => saveSettings({ shortcutEnabled: e.target.checked }) }),
          shortcutIn
        )
      ),
      state.desktop && el("div", { class: "row" },
        el("div", null, el("strong", null, "Start at Login"), el("div", { class: "muted" }, "Launch Prompts automatically at sign-in")),
        el("input", { type: "checkbox", checked: s.startAtLogin, onchange: (e) => saveSettings({ startAtLogin: e.target.checked }) })
      )
    ),
    el("div", { class: "panel" },
      el("div", { class: "row" },
        el("div", null, el("strong", null, "Data Directory"), el("div", { class: "muted" }, state.dataDir)),
        state.desktop && btn("Open Folder", "btn", () => api("POST", "/api/open-data-dir").catch((err) => toast(err.message, true)))
      ),
      el("div", { class: "row" },
        el("div", null, el("strong", null, `Version ${state.version}`), updateStatus),
        btn("Check for Updates", "btn", async () => {
          try { state.updateInfo = await api("GET", "/api/update"); render(); } catch (err) { toast(err.message, true); }
        })
      )
    )
  );
}

function render() {
  renderSidebar();
  const isList = state.view === "list";
  $("#btnBack").hidden = isList;
  $("#searchWrap").hidden = !isList;
  const folder = state.folders.find((f) => f.id === state.folderId);
  $("#viewTitle").textContent =
    state.view === "settings" ? "Settings"
      : state.view === "editor" ? (state.editingId ? "Edit Prompt" : "New Prompt")
        : state.view === "detail" ? (state.prompts.find((p) => p.id === state.selectedId)?.title || "Prompt")
          : folder ? folder.name : state.tag === "__uncategorized__" ? "Uncategorized" : state.tag ? `#${state.tag}` : "All Prompts";
  $("#main").replaceChildren(
    state.view === "detail" ? renderDetail() : state.view === "editor" ? renderEditor() : state.view === "settings" ? renderSettings() : renderList()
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
  if (e.key === "/" && !["INPUT", "TEXTAREA"].includes(document.activeElement.tagName)) {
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
