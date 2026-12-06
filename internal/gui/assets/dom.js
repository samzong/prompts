const $ = (s) => document.querySelector(s);
const IS_MAC = /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent);

function applyTheme(theme) {
  localStorage.setItem("prompts.theme", theme || "system");
  if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
  else delete document.documentElement.dataset.theme;
}
applyTheme(localStorage.getItem("prompts.theme") || "system");

async function api(method, path, body) {
  const opts = { method, headers: {} };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `Request failed (${res.status})`);
  return data;
}

function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") node.className = v;
    else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
    else if (k === "checked" || k === "disabled" || k === "selected" || k === "value") node[k] = v;
    else node.setAttribute(k, v === true ? "" : String(v));
  }
  for (const child of children.flat()) {
    if (child !== null && child !== undefined && child !== false) {
      node.append(typeof child === "string" || typeof child === "number" ? document.createTextNode(String(child)) : child);
    }
  }
  return node;
}

const btn = (label, cls, onclick, extra, ic) =>
  el("button", { type: "button", class: cls, onclick, ...extra }, ic && icon(ic, 14), label);

function switchToggle(checked, onchange) {
  return el("label", { class: "switch" },
    el("input", { type: "checkbox", checked, onchange: (e) => onchange(e.target.checked) }),
    el("span", { class: "switch-track" })
  );
}

function shortcutCaps(combo) {
  if (!combo) return [el("span", { class: "muted" }, "Click to record")];
  const map = IS_MAC
    ? { CmdOrCtrl: "⌘", Cmd: "⌘", Ctrl: "⌃", Alt: "⌥", Shift: "⇧", Space: "Space" }
    : { CmdOrCtrl: "Ctrl", Cmd: "Win", Ctrl: "Ctrl", Alt: "Alt", Shift: "Shift", Space: "Space" };
  return combo.split("+").filter(Boolean).map((p) => el("kbd", null, Object.hasOwn(map, p) ? map[p] : p));
}

function toast(msg, err) {
  const t = el("div", { class: err ? "toast err" : "toast" }, icon(err ? "close" : "check", 14), msg);
  $("#toasts").append(t);
  setTimeout(() => t.remove(), 2400);
}

function isDynamicVar(name) {
  const low = name.trim().toLowerCase();
  return low === "clipboard" || low === "date";
}

function extractVariables(content) {
  const out = [];
  for (const m of content.matchAll(/\{([^{\r\n}]+)\}/g)) {
    const name = m[1].trim();
    if (name && !isDynamicVar(name) && !out.includes(name)) out.push(name);
  }
  return out;
}

function substituteVars(content, values) {
  const today = new Date();
  const dateStr = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`;
  return content.replace(/\{([^{\r\n}]+)\}/g, (match, raw) => {
    const key = raw.trim();
    const val = values && Object.hasOwn(values, key) ? values[key] : "";
    if (val !== "") return val;
    if (key.toLowerCase() === "date") return dateStr;
    return match;
  });
}

function highlightedNodes(text) {
  const frag = document.createDocumentFragment();
  let last = 0;
  for (const m of text.matchAll(/\{([^{\r\n}]+)\}/g)) {
    if (m.index > last) frag.append(document.createTextNode(text.slice(last, m.index)));
    frag.append(el("mark", { class: "hl" }, m[0]));
    last = m.index + m[0].length;
  }
  if (last < text.length) frag.append(document.createTextNode(text.slice(last)));
  return frag;
}
