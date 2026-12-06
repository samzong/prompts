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
  const validSources = state.sources.filter((s) => s.valid);
  const defaultSrc = cur ? cur.source : (state.source || validSources[0]?.path || "");
  const titleIn = el("input", { type: "text", class: "title-input", value: cur?.title || "", placeholder: "Prompt title or command name", required: true });
  const sourceSel = el("select", null,
    ...validSources.map((s) => el("option", { value: s.path, selected: defaultSrc === s.path }, `${s.name} (${s.path})`))
  );
  const contentIn = el("textarea", { placeholder: "Write your prompt in Markdown. Use {variable} for inputs, {clipboard} or {date} for auto values." }, cur?.content || "");
  const varsRow = el("div", { class: "card-meta" });
  const tagsBox = el("div", { class: "tag-picker" });
  const newTagIn = el("input", {
    type: "text", placeholder: "Add tag + Enter",
    onkeydown: (e) => {
      if (e.isComposing || e.keyCode === 229 || e.key !== "Enter") return;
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
    const pills = extractVariables(txt).map((v) => el("span", { class: "pill var" }, `{${v}}`));
    if (/\{\s*clipboard\s*\}/i.test(txt)) pills.push(el("span", { class: "pill" }, "{clipboard}"));
    if (/\{\s*date\s*\}/i.test(txt)) pills.push(el("span", { class: "pill" }, "{date}"));
    varsRow.replaceChildren(...pills);
  };
  const renderTags = () => {
    const names = [...new Set([...state.prompts.flatMap((p) => p.tags || []), ...selectedTags])].sort();
    tagsBox.replaceChildren(...names.map((name) => {
      const active = selectedTags.includes(name);
      return btn(`#${name}`, `tag-chip${active ? " active" : ""}`, () => {
        selectedTags = active ? selectedTags.filter((x) => x !== name) : [...selectedTags, name];
        renderTags();
      }, null, active ? "check" : null);
    }), newTagIn);
  };
  contentIn.addEventListener("input", renderVars);
  renderVars();
  renderTags();

  const save = async (e) => {
    if (e) e.preventDefault();
    const payload = {
      title: titleIn.value.trim(),
      description: cur?.description || "",
      content: contentIn.value.trim(),
      source: sourceSel.value || defaultSrc,
      tags: selectedTags,
    };
    if (!payload.title || !payload.content) return toast("Title and content are required", true);
    try {
      const saved = cur ? await api("PUT", `/api/prompts/${encodeURIComponent(cur.id)}`, payload) : await api("POST", "/api/prompts", payload);
      state.selectedId = saved.id;
      state.view = "detail";
      toast(cur ? "Saved to Markdown" : "Created Markdown file");
      await actions.reload();
    } catch (err) { toast(err.message, true); }
  };

  const form = el("form", { class: "panel", onsubmit: save },
    el("div", { class: "field" }, el("label", null, "Title"), titleIn),
    validSources.length > 0 && el("div", { class: "field" }, el("label", null, "Source Folder"), el("div", { class: "select-wrap" }, sourceSel, el("span", { class: "select-ic" }, icon("chevronDown", 14)))),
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

  const themeModes = [
    ["system", "System", "monitor"],
    ["light", "Light", "sun"],
    ["dark", "Dark", "moon"],
  ];

  const isMacDesktop = state.desktop && state.platform === "darwin";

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
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Global Quick Picker"), el("div", { class: "row-sub" }, "Summon the floating launcher from any app")),
        el("div", { class: "row-actions" },
          switchToggle(s.shortcutEnabled, (v) => saveSettings({ shortcutEnabled: v })),
          shortcutBox
        )
      ),
      isMacDesktop && el("div", { class: "row" },
        el("div", { class: "row-text" },
          el("div", { class: "row-title" }, "Auto-Paste on Enter"),
          el("div", { class: "row-sub" }, state.axTrusted
            ? "Pastes directly into the previous app and restores clipboard"
            : "Grant macOS Accessibility permission to paste directly on Enter")
        ),
        el("div", { class: "row-actions" },
          state.axTrusted
            ? el("span", { class: "pill ok" }, icon("check", 12), "Granted")
            : btn("Grant Permission", "btn", async () => {
                try {
                  const res = await api("POST", "/api/accessibility/prompt");
                  state.axTrusted = !!res.trusted;
                  toast(state.axTrusted ? "Accessibility granted" : "Enable Prompts in System Settings → Accessibility");
                  actions.render();
                } catch (err) { toast(err.message, true); }
              }),
          switchToggle(s.autoPaste, (v) => saveSettings({ autoPaste: v }))
        )
      ),
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Start at Login"), el("div", { class: "row-sub" }, "Launch Prompts automatically when you sign in")),
        switchToggle(s.startAtLogin, (v) => saveSettings({ startAtLogin: v }))
      )
    ),
    el("div", { class: "section-heading" }, "Prompt Folders"),
    el("div", { class: "panel group-panel" },
      ...state.sources.map((src) => el("div", { class: "row" },
        el("div", { class: "row-text" },
          el("div", { class: "row-title" }, src.name, " ", el("span", { class: "muted tabular" }, `(${src.count})`)),
          el("div", { class: "mono-path" }, src.path)
        ),
        state.desktop && el("div", { class: "row-actions" },
          btn(null, "icon-btn", () => api("POST", "/api/open-data-dir", { path: src.path }).catch((err) => toast(err.message, true)), { title: "Open in Finder" }, "folderOpen"),
          btn("Unmount", "btn sm ghost danger-txt", () => actions.confirmDelete("Unmount Folder", `Remove "${src.name}" from Prompts? Markdown files on disk are not deleted.`, async () => {
            await api("DELETE", "/api/sources", { path: src.path });
            if (state.source === src.path) state.source = "";
          }))
        )
      )),
      state.desktop && el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Mount Markdown Folder"), el("div", { class: "row-sub" }, "Reads *.md files live without polluting Git history")),
        btn("Add Folder", "btn row-btn", actions.addSourceFolder, null, "plus")
      )
    ),
    el("div", { class: "section-heading" }, "Storage"),
    el("div", { class: "panel group-panel" },
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Config Directory"), el("div", { class: "mono-path" }, state.dataDir)),
        state.desktop && btn("Open Folder", "btn row-btn", () => api("POST", "/api/open-data-dir").catch((err) => toast(err.message, true)), null, "folderOpen")
      ),
      el("div", { class: "row" },
        el("div", { class: "row-text" }, el("div", { class: "row-title" }, "Version"), el("div", { class: "row-sub" }, "Local-only storage, zero background network calls")),
        el("span", { class: "pill tabular" }, `v${state.version}`)
      )
    )
  );
}
