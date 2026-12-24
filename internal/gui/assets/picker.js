const input = $("#q"), list = $("#list"), countEl = $("#count"), fillView = $("#fillView"), fillTitle = $("#fillTitle"), pickerBack = $("#pickerBack"), pickerIcon = $("#pickerIcon"), hintsEl = $("#pickerHints"), pickerEsc = $("#pickerEsc"), pickerTop = $("#pickerTop"), pickerFoot = $(".picker-foot");
let items = [], active = 0, seq = 0, pendingQuery = null, pendingQueryText = null, lastRenderedQuery = null, resetEpoch = 0, submitting = false, fillPrompt = null, fillVars = Object.create(null);
let lastPointerX = null, lastPointerY = null;
let runtime = { platform: "", autoPaste: false, axTrusted: false };

pickerIcon.replaceChildren(icon("search", 16));
pickerBack.replaceChildren(icon("back", 15));

function canAutoPaste() {
  return runtime.autoPaste && runtime.axTrusted;
}

function needsAXPrompt() {
  return runtime.platform === "darwin" && runtime.autoPaste && !runtime.axTrusted;
}

function hidePicker() {
  api("POST", "/api/picker/hide").catch(() => {});
}

function focusActiveInput() {
  if (fillPrompt) {
    const cur = document.activeElement;
    if (cur && cur.tagName === "INPUT" && fillView.contains(cur)) {
      cur.focus({ preventScroll: true });
      return;
    }
    const first = fillView.querySelector("input");
    if (first) first.focus({ preventScroll: true });
    return;
  }
  input.focus({ preventScroll: true });
}

function scheduleFocus() {
  window.focus();
  focusActiveInput();
  requestAnimationFrame(() => focusActiveInput());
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
  pickerEsc.title = "Back (Esc)";
  list.hidden = true;
  fillView.hidden = false;
  fillView.scrollTop = 0;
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
        if (e.key === "Tab") {
          e.preventDefault();
          e.stopPropagation();
          const step = e.shiftKey ? -1 : 1;
          inputs[(idx + step + inputs.length) % inputs.length].inp.focus({ preventScroll: true });
        } else if (e.key === "Enter") {
          e.preventDefault();
          e.stopPropagation();
          submitPrompt(p, fillVars, !(e.metaKey || e.ctrlKey));
        } else if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          exitFill();
        }
      },
    });
    return { v, inp };
  });

  fillView.replaceChildren(
    ...inputs.map(({ v, inp }) => el("div", { class: "picker-field" }, el("label", null, `{${v}}`), inp)),
    el("div", { class: "picker-field" }, el("label", null, "Preview"), preview)
  );
  scheduleFocus();
}

function exitFill({ skipRender = false, skipFocus = false } = {}) {
  fillPrompt = null;
  fillVars = Object.create(null);
  pickerBack.hidden = true;
  fillTitle.hidden = true;
  pickerIcon.hidden = false;
  input.hidden = false;
  pickerEsc.title = "Close (Esc)";
  fillView.hidden = true;
  list.hidden = false;
  renderHints();
  if (!skipRender) render();
  if (!skipFocus) {
    input.focus({ preventScroll: true });
    const end = input.value.length;
    input.setSelectionRange(end, end);
  }
}

pickerBack.onclick = () => exitFill();
pickerEsc.onmousedown = (e) => e.preventDefault();
pickerEsc.onclick = () => { if (fillPrompt) exitFill(); else hidePicker(); };
for (const bar of [pickerTop, pickerFoot]) {
  bar.addEventListener("mousedown", (e) => {
    if (!e.target.closest("input, textarea, button")) {
      e.preventDefault();
      focusActiveInput();
    }
  });
}

function updateActive(scroll = false) {
  Array.from(list.children).forEach((node, idx) => node.classList.toggle("active", idx === active));
  if (scroll) list.children[active]?.scrollIntoView({ block: "nearest" });
}

function moveActive(delta, wrap) {
  if (!items.length) return;
  if (wrap) active = ((active + delta) % items.length + items.length) % items.length;
  else active = Math.max(0, Math.min(items.length - 1, active + delta));
  updateActive(true);
}

function pageStep() {
  return Math.max(1, Math.floor(list.clientHeight / 54));
}

function render() {
  const q = input.value.trim();
  active = items.length ? Math.max(0, Math.min(items.length - 1, active)) : 0;
  countEl.textContent = items.length ? `${items.length} ${items.length === 1 ? "result" : "results"}` : "";
  if (!items.length) {
    list.replaceChildren(el("div", { class: "empty", style: "padding:44px 16px" },
      el("div", { class: "empty-ic" }, icon("search", 18)),
      el("p", { class: "empty-title" }, q ? "No matching prompts" : "No prompts yet"),
      el("p", { class: "empty-sub" }, q ? "Try another keyword or press Esc to close." : "Create a prompt or mount a folder in Prompts.")
    ));
    return;
  }
  list.replaceChildren(...items.map((p, idx) => {
    const title = el("div", { class: "picker-item-title" });
    title.append(highlight(p.title, q));
    const sub = el("div", { class: "picker-item-sub" });
    sub.append(highlight((p.description || p.content).replace(/\s+/g, " ").slice(0, 110), q));
    return el("div", {
      class: `picker-item${idx === active ? " active" : ""}`,
      "data-index": String(idx),
      onmousedown: (e) => e.preventDefault(),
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
  }));
  if (active === 0) list.scrollTop = 0;
  else list.children[active]?.scrollIntoView({ block: "nearest" });
}

list.addEventListener("mousemove", (e) => {
  if (e.clientX === lastPointerX && e.clientY === lastPointerY) return;
  lastPointerX = e.clientX;
  lastPointerY = e.clientY;
  const row = e.target.closest(".picker-item");
  if (!row || !list.contains(row)) return;
  const idx = Number(row.dataset.index);
  if (Number.isInteger(idx) && idx !== active) {
    active = idx;
    updateActive(false);
  }
});

function activateItem(p, wantPaste) {
  if (!p) return;
  if (p.variables && p.variables.length > 0) {
    enterFill(p);
    return;
  }
  submitPrompt(p, null, wantPaste);
}

async function activateActive(wantPaste) {
  const targetQ = input.value.trim();
  const epoch = resetEpoch;
  if (targetQ !== lastRenderedQuery) {
    if (pendingQuery && pendingQueryText === targetQ) await pendingQuery;
    else await queryNow();
  } else if (pendingQuery) {
    await pendingQuery;
  }
  if (fillPrompt || resetEpoch !== epoch || input.value.trim() !== targetQ || targetQ !== lastRenderedQuery) return;
  activateItem(items[active], wantPaste);
}

async function submitPrompt(p, variables, wantPaste) {
  if (submitting) return;
  submitting = true;
  try {
    const body = { paste: !!wantPaste, hide: true };
    if (variables) body.variables = variables;
    const res = await api("POST", `/api/prompts/${encodeURIComponent(p.id)}/copy`, body);
    if (res.needsAccessibility) {
      toast("Copied — grant Accessibility in Settings for Auto-Paste");
    }
  } catch (e) { toast(e.message, true); }
  finally { submitting = false; }
}

function queryNow() {
  const id = ++seq;
  const q = input.value.trim();
  const promise = (async () => {
    try {
      const res = await api("GET", `/api/search?q=${encodeURIComponent(q)}`);
      if (id !== seq) return;
      items = res;
      active = 0;
      lastRenderedQuery = q;
      render();
    } catch (e) {
      if (id === seq) toast(e.message, true);
    } finally {
      if (id === seq) {
        pendingQuery = null;
        pendingQueryText = null;
      }
    }
  })();
  pendingQuery = promise;
  pendingQueryText = q;
  return promise;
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

function resetPicker({ focus, refresh }) {
  const hadQuery = input.value !== "";
  const wasFilled = !!fillPrompt;
  resetEpoch++;
  submitting = false;
  lastPointerX = null;
  lastPointerY = null;
  $("#toasts").replaceChildren();
  if (wasFilled) exitFill({ skipRender: true, skipFocus: true });
  input.value = "";
  active = 0;
  list.scrollTop = 0;
  if (refresh || hadQuery || wasFilled || lastRenderedQuery !== "") queryNow();
  else updateActive(false);
  if (focus) scheduleFocus();
}

input.addEventListener("input", () => { queryNow(); });
window.addEventListener("focus", () => focusActiveInput());

document.addEventListener("keydown", (e) => {
  if (e.isComposing || e.keyCode === 229) return;
  if (fillPrompt) {
    if (e.key === "Escape") { e.preventDefault(); exitFill(); }
    else if (e.key === "Enter" && document.activeElement !== pickerBack) {
      e.preventDefault();
      submitPrompt(fillPrompt, fillVars, !(e.metaKey || e.ctrlKey));
    } else if (e.key === "Tab") {
      e.preventDefault();
      focusActiveInput();
    }
    return;
  }
  const low = e.key.toLowerCase();
  if (e.key === "ArrowDown" || (e.ctrlKey && !e.metaKey && !e.altKey && low === "n")) { e.preventDefault(); moveActive(1, true); }
  else if (e.key === "ArrowUp" || (e.ctrlKey && !e.metaKey && !e.altKey && low === "p")) { e.preventDefault(); moveActive(-1, true); }
  else if (e.key === "PageDown") { e.preventDefault(); moveActive(pageStep(), false); }
  else if (e.key === "PageUp") { e.preventDefault(); moveActive(-pageStep(), false); }
  else if (e.key === "Tab") { e.preventDefault(); focusActiveInput(); }
  else if (e.key === "Enter") { e.preventDefault(); activateActive(!(e.metaKey || e.ctrlKey)); }
  else if (e.key === "Escape") { e.preventDefault(); hidePicker(); }
  else if (document.activeElement !== input && ((!e.metaKey && !e.ctrlKey && !e.altKey && e.key.length === 1) || e.key === "Backspace")) {
    input.focus({ preventScroll: true });
  }
});

window.promptsPickerReset = () => resetPicker({ focus: false, refresh: false });
window.promptsPickerWake = () => { resetPicker({ focus: true, refresh: true }); syncState(); };
window.promptsReload = () => { syncState(); if (!fillPrompt) queryNow(); };

if (!window._wailsRuntimeLoaded) {
  window._wailsRuntimeLoaded = true;
  import("/wails/runtime.js").catch(() => {});
}
syncState();
queryNow();
