const input = $("#q");
const list = $("#list");
const count = $("#count");
let items = [], active = 0, seq = 0;

$("#pickerSearchIcon").replaceChildren(icon("search", 16));

function highlight(text, q) {
  const frag = document.createDocumentFragment();
  if (!q) { frag.append(document.createTextNode(text)); return frag; }
  const lower = text.toLowerCase(), needle = q.toLowerCase();
  let pos = 0, idx;
  while ((idx = lower.indexOf(needle, pos)) !== -1) {
    if (idx > pos) frag.append(document.createTextNode(text.slice(pos, idx)));
    frag.append(el("mark", { class: "hl" }, text.slice(idx, idx + needle.length)));
    pos = idx + needle.length;
  }
  if (pos < text.length) frag.append(document.createTextNode(text.slice(pos)));
  return frag;
}

function updateActive() {
  for (let i = 0; i < list.children.length; i++) list.children[i].classList.toggle("active", i === active);
  list.children[active]?.scrollIntoView({ block: "nearest" });
}

function render() {
  const q = input.value.trim();
  count.textContent = items.length ? `${items.length} ${items.length === 1 ? "result" : "results"}` : "0 results";
  if (!items.length) {
    list.replaceChildren(
      el("div", { class: "empty", style: "padding:44px 16px" },
        el("div", { class: "empty-ic" }, icon(q ? "search" : "prompt", 18)),
        el("p", { class: "empty-title" }, q ? "No matching prompts" : "No prompts yet"),
        el("p", { class: "empty-sub" }, q ? `Nothing matched "${q}".` : "Add prompts from the main window or CLI.")
      )
    );
    return;
  }
  list.replaceChildren(...items.map((item, i) =>
    el("div", {
      class: `picker-item${i === active ? " active" : ""}`,
      onmouseenter: () => { active = i; updateActive(); },
      onclick: () => copyAndClose(item),
    },
      el("span", { class: "picker-item-ic" }, icon("prompt", 14)),
      el("div", { class: "picker-item-body" },
        el("div", { class: "picker-item-title" }, highlight(item.title, q)),
        el("div", { class: "picker-item-sub" }, highlight(item.content.replace(/\s+/g, " ").slice(0, 100), q))
      ),
      el("div", { class: "picker-item-end" },
        item.tags?.[0] && el("span", { class: "pill" }, `#${item.tags[0]}`),
        item.variables?.length > 0 && el("span", { class: "pill var" }, icon("braces", 11), `${item.variables.length}`),
        el("span", { class: "picker-enter" }, icon("enter", 14))
      )
    )
  ));
}

async function queryNow() {
  const id = ++seq, q = input.value.trim();
  const res = await fetch(`/api/search?q=${encodeURIComponent(q)}&limit=${q ? 20 : 8}`);
  if (!res.ok || id !== seq) return;
  items = await res.json();
  active = 0;
  render();
}

async function copyAndClose(item) {
  if (!item) return;
  const res = await fetch(`/api/prompts/${encodeURIComponent(item.id)}/copy`, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: "{}",
  });
  if (res.ok) {
    const data = await res.json();
    if (!data.copied && navigator.clipboard) await navigator.clipboard.writeText(data.content).catch(() => {});
  }
  await fetch("/api/picker/hide", { method: "POST" });
}

async function syncTheme() {
  const res = await fetch("/api/state");
  if (res.ok) {
    const data = await res.json();
    if (data.settings?.theme) applyTheme(data.settings.theme);
  }
}

window.promptsPickerWake = () => { input.value = ""; input.focus(); syncTheme(); queryNow(); };
window.promptsReload = () => { syncTheme(); queryNow(); };

input.addEventListener("input", queryNow);
document.addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown" && items.length) { e.preventDefault(); active = Math.min(active + 1, items.length - 1); updateActive(); }
  else if (e.key === "ArrowUp" && items.length) { e.preventDefault(); active = Math.max(active - 1, 0); updateActive(); }
  else if (e.key === "Enter") { e.preventDefault(); copyAndClose(items[active]); }
  else if (e.key === "Escape") { e.preventDefault(); fetch("/api/picker/hide", { method: "POST" }); }
});

syncTheme();
queryNow();
