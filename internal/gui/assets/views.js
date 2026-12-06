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

function renderEditor(state, actions) {
  const cur = state.prompts.find((x) => x.id === state.editingId);
  let selectedTags = [...(cur?.tags || [])];
  const titleIn = el("input", { type: "text", class: "title-input", value: cur?.title || "", placeholder: "Prompt title", required: true });
  const descIn = el("input", { type: "text", value: cur?.description || "", placeholder: "Short description (optional)" });
  const folderSel = el("select", null, el("option", { value: "" }, "No folder"),
    ...state.folders.map((f) => el("option", { value: f.id, selected: (cur ? cur.folderId : state.folderId) === f.id }, f.name))
  );
  const contentIn = el("textarea", { placeholder: "Write your prompt here. Use {variable} placeholders for dynamic inputs." }, cur?.content || "");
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
  const renderVars = () => {
    const txt = contentIn.value;
    const words = txt.trim() ? txt.trim().split(/\s+/).length : 0;
    const lines = txt ? txt.split("\n").length : 0;
    varsRow.replaceChildren(
      el("span", { class: "muted tabular" }, `${txt.length} chars · ${words} words · ${lines} lines`),
      ...extractVariables(txt).map((v) => el("span", { class: "pill var" }, `{${v}}`))
    );
  };
  const renderTags = () => {
    const names = [...new Set([...state.tags.map((t) => t.name), ...selectedTags])].sort();
    tagsBox.replaceChildren(...names.map((name) => {
      const active = selectedTags.includes(name);
      return btn(`#${name}`, `tag-chip${active ? " active" : ""}`, () => {
        selectedTags = active ? selectedTags.filter((x) => x !== name) : [...selectedTags, name];
        renderTags();
      }, null, active ? "check" : "");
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
      const saved = cur ? await api("PUT", `/api/prompts/${encodeURIComponent(cur.id)}`, payload) : await api("POST", "/api/prompts", payload);
      state.selectedId = saved.id;
      state.view = "detail";
      toast(cur ? "Prompt updated" : "Prompt created");
      await actions.reload();
    } catch (err) { toast(err.message, true); }
  };

  const form = el("form", { class: "panel", onsubmit: save },
    el("div", { class: "field" }, el("label", null, "Title"), titleIn),
    el("div", { class: "field field-grid" },
      el("div", null, el("label", null, "Folder"), el("div", { class: "select-wrap" }, folderSel, el("span", { class: "select-ic" }, icon("chevronDown", 14)))),
      el("div", null, el("label", null, "Description"), descIn)
    ),
    el("div", { class: "field" }, el("label", null, "Tags"), tagsBox),
    el("div", { class: "field" }, el("label", null, "Content"), contentIn),
    el("div", { class: "editor-foot" },
      varsRow,
      el("div", { class: "top-right" },
        btn("Cancel", "btn ghost", () => { state.view = cur ? "detail" : "list"; actions.render(); }),
        el("button", { type: "submit", class: "btn primary" }, icon("check", 14), cur ? "Save Changes" : "Create Prompt")
      )
    )
  );
  form.addEventListener("keydown", (e) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") { e.preventDefault(); save(); } });
  setTimeout(() => titleIn.focus(), 0);
  return form;
}

function renderSettings(state, actions) {
  const s = state.settings;
  const saveSettings = async (patch) => {
    try {
      state.settings = await api("PUT", "/api/settings", { ...state.settings, ...patch });
      applyTheme(state.settings.theme);
      toast("Settings saved");
    } catch (err) { toast(err.message, true); }
    actions.render();
  };

  const shortcutBox = el("div", {
    class: `shortcut-box${!s.shortcutEnabled || !state.desktop ? " disabled" : ""}`,
    tabindex: s.shortcutEnabled && state.desktop ? "0" : "-1",
    role: "button",
    title: "Click and press shortcut",
    onfocus: () => shortcutBox.replaceChildren(el("span", { class: "muted" }, "Press keys…")),
    onblur: () => shortcutBox.replaceChildren(...shortcutCaps(s.shortcut)),
    onkeydown: (e) => {
      if (e.key === "Tab") return;
      e.stopPropagation();
      if (e.key === "Escape") { e.preventDefault(); shortcutBox.blur(); return; }
      const combo = recordShortcut(e);
      if (combo) { shortcutBox.blur(); saveSettings({ shortcut: combo }); }
    },
  }, ...shortcutCaps(s.shortcut));

  const updateStatus = el("div", { class: "row-sub" });
  if (state.updateInfo) {
    const u = state.updateInfo;
    updateStatus.replaceChildren(u.hasUpdate
      ? el("span", null, `v${u.latest} available · `, el("code", null, u.homebrew), u.url && " · ",
          u.url && btn("Open Release", "btn sm ghost", () => (state.desktop ? api("POST", "/api/open-url", { url: u.url }).catch((e) => toast(e.message, true)) : window.open(u.url, "_blank", "noopener,noreferrer")), null, "external"))
      : el("span", { class: "pill ok" }, icon("check", 12), `Up to date (v${u.current})`));
  } else {
    updateStatus.textContent = "Checks GitHub Releases without background polling";
  }

  const themeModes = [
    ["system", "System", "monitor"],
    ["light", "Light", "sun"],
    ["dark", "Dark", "moon"],
  ];

  return el("div", null,
    el("div", { class: "section-heading" }, "Appearance"),
    el("div", { class: "panel group-panel" },
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Theme"), el("div", { class: "row-sub" }, "Switches immediately across Main Window and Quick Picker")),
        el("div", { class: "seg" }, ...themeModes.map(([m, label, ic]) =>
          btn(label, s.theme === m ? "active" : "", () => saveSettings({ theme: m }), null, ic)
        ))
      )
    ),
    state.desktop && el("div", { class: "section-heading" }, "Desktop"),
    state.desktop && el("div", { class: "panel group-panel" },
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Global Quick Picker"), el("div", { class: "row-sub" }, "Summon the floating search panel from any app")),
        el("div", { class: "row-actions" },
          switchToggle(s.shortcutEnabled, (v) => saveSettings({ shortcutEnabled: v })),
          shortcutBox
        )
      ),
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Start at Login"), el("div", { class: "row-sub" }, "Launch Prompts automatically when you sign in")),
        switchToggle(s.startAtLogin, (v) => saveSettings({ startAtLogin: v }))
      )
    ),
    el("div", { class: "section-heading" }, "Storage & Updates"),
    el("div", { class: "panel group-panel" },
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Data Directory"), el("div", { class: "mono-path" }, state.dataDir)),
        state.desktop && btn("Open Folder", "btn row-btn", () => api("POST", "/api/open-data-dir").catch((err) => toast(err.message, true)), null, "folderOpen")
      ),
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title tabular" }, `Prompts v${state.version}`), updateStatus),
        btn("Check for Updates", "btn row-btn", async () => {
          try { state.updateInfo = await api("GET", "/api/update"); actions.render(); } catch (err) { toast(err.message, true); }
        }, null, "refresh")
      )
    )
  );
}
