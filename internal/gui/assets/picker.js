const input = $("#q");
const list = $("#list");
const count = $("#count");
let items = [], active = 0, seq = 0;

function highlight(text, q) {
  const frag = document.createDocumentFragment();
  if (!q) { frag.append(document.createTextNode(text)); return frag; }
  const lower = text.toLowerCase(), needle = q.toLowerCase();
  let pos = 0, idx;
  while ((idx = lower.indexOf(needle, pos)) !== -1) {
    if (idx > pos) frag.append(document.createTextNode(text.slice(pos, idx)));
    const mark = document.createElement("mark");
    mark.className = "hl";
    mark.textContent = text.slice(idx, idx + needle.length);
    frag.append(mark);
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
  count.textContent = items.length ? `${items.length} ${items.length === 1 ? "result" : "results"}` : "";
  if (!items.length) {
    const empty = document.createElement("div");
    empty.className = "empty";
    empty.textContent = q ? "No matching prompts" : "No prompts yet";
    list.replaceChildren(empty);
    return;
  }
  list.replaceChildren(...items.map((item, i) => {
    const row = document.createElement("div");
    row.className = `picker-item${i === active ? " active" : ""}`;
    const left = document.createElement("div");
    left.style.minWidth = "0";
    const title = document.createElement("div");
    title.className = "picker-item-title";
    title.append(highlight(item.title, q));
    const sub = document.createElement("div");
    sub.className = "picker-item-sub";
    sub.append(highlight(item.content.slice(0, 90), q));
    left.append(title, sub);
    row.append(left);
    if (item.variables?.length > 0) {
      const badge = document.createElement("span");
      badge.className = "pill var";
      badge.textContent = `${item.variables.length} vars`;
      row.append(badge);
    }
    row.onmouseenter = () => { active = i; updateActive(); };
    row.onclick = () => copyAndClose(item);
    return row;
  }));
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
