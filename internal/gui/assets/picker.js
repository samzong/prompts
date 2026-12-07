const input = $("#q"), list = $("#list"), countEl = $("#count"), fillView = $("#fillView"), fillTitle = $("#fillTitle"), pickerBack = $("#pickerBack"), pickerIcon = $("#pickerIcon"), hintsEl = $("#pickerHints");
let items = [], active = 0, timer = null, seq = 0, fillPrompt = null, fillVars = Object.create(null);
let runtime = { platform: "", autoPaste: false, axTrusted: false };

pickerIcon.replaceChildren(icon("search", 16));
pickerBack.replaceChildren(icon("back", 15));

function canAutoPaste() {
  return runtime.autoPaste && runtime.axTrusted;
}

function needsAXPrompt() {
  return runtime.platform === "darwin" && runtime.autoPaste && !runtime.axTrusted;
}

function renderHints() {
  const primaryAction = canAutoPaste() ? "Paste" : "Copy";
  const axBtn = needsAXPrompt() && btn("Enable Auto-Paste", "picker-ax-btn", async (e) => {
    e.stopPropagation();
    try {
      const res = await api("POST", "/api/accessibility/prompt");
      runtime.axTrusted = !!res.trusted;
      if (!runtime.axTrusted) toast("Enable Prompts in System Settings → Accessibility");
      renderHints();
    } catch {}
  }, { tabindex: -1, onmousedown: (e) => e.preventDefault() });
  const nodes = fillPrompt
    ? [
        el("span", null, el("kbd", null, "Tab"), " Next"),
        el("span", null, el("kbd", null, "↵"), ` ${primaryAction}`),
        canAutoPaste() && el("span", null, el("kbd", null, IS_MAC ? "⌘↵" : "Ctrl↵"), " Copy"),
        el("span", null, el("kbd", null, "Esc"), " Back"),
        axBtn,
      ]
    : [
        el("span", null, el("kbd", null, "↑"), el("kbd", null, "↓"), " Navigate"),
        el("span", null, el("kbd", null, "↵"), ` ${primaryAction}`),
        canAutoPaste() && el("span", null, el("kbd", null, IS_MAC ? "⌘↵" : "Ctrl↵"), " Copy"),
        el("span", null, el("kbd", null, "Esc"), " Close"),
        axBtn,
      ];
  hintsEl.replaceChildren(...nodes.filter(Boolean));
}

function highlight(text, q) {
  const frag = document.createDocumentFragment();
  if (!q) { frag.append(document.createTextNode(text)); return frag; }
  const low = text.toLowerCase(), ql = q.toLowerCase();
  let i = 0;
  while (true) {
    const pos = low.indexOf(ql, i);
    if (pos < 0) break;
    if (pos > i) frag.append(document.createTextNode(text.slice(i, pos)));
    frag.append(el("mark", { class: "hl" }, text.slice(pos, pos + ql.length)));
    i = pos + ql.length;
  }
  if (i < text.length) frag.append(document.createTextNode(text.slice(i)));
  return frag;
}

function enterFill(p) {
  fillPrompt = p;
  fillVars = Object.create(null);
  input.hidden = true;
  pickerIcon.hidden = true;
  pickerBack.hidden = false;
  fillTitle.hidden = false;
  fillTitle.textContent = p.title;
  list.hidden = true;
  fillView.hidden = false;
  countEl.textContent = `${p.variables.length} ${p.variables.length === 1 ? "variable" : "variables"}`;
  renderHints();

  const preview = el("pre", { class: "picker-preview" }, substituteVars(p.content, fillVars));
  const inputs = p.variables.map((v, idx) => {
    const inp = el("input", {
      type: "text",
      placeholder: `Value for ${v}`,
      oninput: (e) => {
        fillVars[v] = e.target.value;
        preview.textContent = substituteVars(p.content, fillVars);
      },
      onkeydown: (e) => {
        if (e.isComposing || e.keyCode === 229) return;
        if (e.key === "Enter") {
          e.preventDefault();
          e.stopPropagation();
          const forceCopyOnly = e.metaKey || e.ctrlKey;
          submitPrompt(p, fillVars, !forceCopyOnly);
        } else if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          exitFill();
        }
      },
    });
    return { v, inp, idx };
  });

  fillView.replaceChildren(
    ...inputs.map(({ v, inp }) => el("div", { class: "picker-field" }, el("label", null, `{${v}}`), inp)),
    el("div", { class: "picker-field" }, el("label", null, "Preview"), preview)
  );
  if (inputs[0]) inputs[0].inp.focus();
}

function exitFill() {
  fillPrompt = null;
  fillVars = Object.create(null);
  pickerBack.hidden = true;
  fillTitle.hidden = true;
  pickerIcon.hidden = false;
  input.hidden = false;
  fillView.hidden = true;
  list.hidden = false;
  renderHints();
  render();
  input.focus();
}

pickerBack.onclick = exitFill;

function updateActive(scroll = false) {
  Array.from(list.children).forEach((node, idx) => node.classList.toggle("active", idx === active));
  if (scroll) list.children[active]?.scrollIntoView({ block: "nearest" });
}

function render() {
  const q = input.value.trim();
  countEl.textContent = items.length ? `${items.length} ${items.length === 1 ? "result" : "results"}` : "";
  if (!items.length) {
    list.replaceChildren(el("div", { class: "empty", style: "padding:44px 16px" },
      el("div", { class: "empty-ic" }, icon("search", 18)),
      el("p", { class: "empty-title" }, "No matching prompts"),
      el("p", { class: "empty-sub" }, "Try another keyword or press Esc to close.")
    ));
    return;
  }
  list.replaceChildren(...items.map((p, idx) => {
    const title = el("div", { class: "picker-item-title" });
    title.append(highlight(p.title, q));
    const sub = el("div", { class: "picker-item-sub" });
    sub.append(highlight((p.description || p.content).replace(/\s+/g, " ").slice(0, 110), q));
    const row = el("div", {
      class: `picker-item${idx === active ? " active" : ""}`,
      onmouseenter: () => { if (active !== idx) { active = idx; updateActive(false); } },
      onclick: (e) => activateItem(p, !(e.metaKey || e.ctrlKey)),
    },
      el("span", { class: "picker-item-ic" }, icon("prompt", 14)),
      el("div", { class: "picker-item-body" }, title, sub),
      el("div", { class: "picker-item-end" },
        p.tags?.[0] && el("span", { class: "pill" }, `#${p.tags[0]}`),
        p.variables?.length > 0 && el("span", { class: "pill var" }, icon("braces", 11), `${p.variables.length}`),
        el("span", { class: "picker-enter" }, icon("enter", 13))
      )
    );
    return row;
  }));
  if (active === 0) list.scrollTop = 0;
  else list.children[active]?.scrollIntoView({ block: "nearest" });
}

function activateItem(p, wantPaste) {
  if (!p) return;
  if (p.variables && p.variables.length > 0) {
    enterFill(p);
    return;
  }
  submitPrompt(p, null, wantPaste);
}

async function submitPrompt(p, variables, wantPaste) {
  try {
    const body = { paste: !!wantPaste, hide: true };
    if (variables) body.variables = variables;
    const res = await api("POST", `/api/prompts/${encodeURIComponent(p.id)}/copy`, body);
    if (res.needsAccessibility) {
      toast("Copied — grant Accessibility in Settings for Auto-Paste");
    }
  } catch (e) { toast(e.message, true); }
}

async function queryNow() {
  const id = ++seq;
  try {
    const q = input.value.trim();
    const res = await api("GET", `/api/search?q=${encodeURIComponent(q)}`);
    if (id !== seq) return;
    items = res;
    active = 0;
    render();
  } catch (e) { if (id === seq) toast(e.message, true); }
}

async function syncState() {
  try {
    const data = await api("GET", "/api/state");
    runtime.platform = data.platform || "";
    runtime.autoPaste = !!data.settings?.autoPaste;
    runtime.axTrusted = !!data.accessibilityTrusted;
    if (data?.settings?.theme) applyTheme(data.settings.theme);
    renderHints();
  } catch {}
}

input.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(queryNow, 40); });
document.addEventListener("keydown", (e) => {
  if (e.isComposing || e.keyCode === 229) return;
  if (fillPrompt) {
    if (e.key === "Escape") { e.preventDefault(); exitFill(); }
    else if (e.key === "Enter" && document.activeElement !== pickerBack) {
      e.preventDefault();
      submitPrompt(fillPrompt, fillVars, !(e.metaKey || e.ctrlKey));
    }
    return;
  }
  if (e.key === "ArrowDown") { e.preventDefault(); if (items.length) { active = (active + 1) % items.length; updateActive(true); } }
  else if (e.key === "ArrowUp") { e.preventDefault(); if (items.length) { active = (active - 1 + items.length) % items.length; updateActive(true); } }
  else if (e.key === "Enter") { e.preventDefault(); activateItem(items[active], !(e.metaKey || e.ctrlKey)); }
  else if (e.key === "Escape") { e.preventDefault(); api("POST", "/api/picker/hide").catch(() => {}); }
});

window.promptsPickerWake = () => {
  if (fillPrompt) exitFill();
  input.value = "";
  input.focus();
  syncState();
  queryNow();
};
window.promptsReload = () => { syncState(); if (!fillPrompt) queryNow(); };

syncState();
queryNow();
