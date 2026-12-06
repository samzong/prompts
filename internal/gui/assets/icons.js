const SVG_NS = "http://www.w3.org/2000/svg";

const ICONS = {
  logo: ["M4 3.5h8a1.5 1.5 0 0 1 1.5 1.5v6a1.5 1.5 0 0 1-1.5 1.5H7.2L4.5 14.5v-2H4A1.5 1.5 0 0 1 2.5 11V5A1.5 1.5 0 0 1 4 3.5Z", "M5.5 7h5", "M5.5 9.5h3.2"],
  sidebar: ["M2.5 3.5h11a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1Z", "M6 3.5v9"],
  layers: ["M8 2.2 2 5.4l6 3.2 6-3.2-6-3.2Z", "M2 8.4l6 3.2 6-3.2", "M2 11.2l6 3.2 6-3.2"],
  inbox: ["M2.5 9.5h3l1.2 1.8h2.6l1.2-1.8h3", "M3.7 3.5h8.6l1.2 6v3a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1v-3l1.2-6Z"],
  folder: ["M2 4.5a1.2 1.2 0 0 1 1.2-1.2h3l1.3 1.5h5.3A1.2 1.2 0 0 1 14 6v5.8A1.2 1.2 0 0 1 12.8 13H3.2A1.2 1.2 0 0 1 2 11.8V4.5Z"],
  folderOpen: ["M2 4.5a1.2 1.2 0 0 1 1.2-1.2h2.8l1.2 1.4h5.3a1 1 0 0 1 1 1V7H3.6L2 12V4.5Z", "M2.4 12.6 4 7h10.2l-1.5 5.6a1 1 0 0 1-1 .7H3.2a.8.8 0 0 1-.8-.7Z"],
  hash: ["M6.2 2.5 4.8 13.5", "M11.2 2.5 9.8 13.5", "M2.5 6h11", "M2 10h11"],
  sliders: ["M2.5 4.5h11", "M2.5 8h11", "M2.5 11.5h11", "M5.5 3v3", "M10.5 6.5v3", "M7 10v3"],
  search: ["M7.2 12.2a5 5 0 1 0 0-10 5 5 0 0 0 0 10Z", "M13.8 13.8 10.9 10.9"],
  plus: ["M8 3.2v9.6", "M3.2 8h9.6"],
  copy: ["M5.8 5.8h6.7a1 1 0 0 1 1 1v6.7a1 1 0 0 1-1 1H5.8a1 1 0 0 1-1-1V6.8a1 1 0 0 1 1-1Z", "M3.5 10.2h-.3a1 1 0 0 1-1-1V3.5a1 1 0 0 1 1-1h5.7a1 1 0 0 1 1 1v.3"],
  check: ["M3.2 8.4 6.5 11.7 12.8 4.8"],
  edit: ["M11.2 2.6a1.4 1.4 0 0 1 2 2L6 11.8l-3 .8.8-3 7.4-7Z"],
  trash: ["M3 4.5h10", "M6 4.5V3.2a.7.7 0 0 1 .7-.7h2.6a.7.7 0 0 1 .7.7v1.3", "M4.5 4.5l.6 8.3a1 1 0 0 0 1 .9h3.8a1 1 0 0 0 1-.9l.6-8.3"],
  back: ["M10 3.5 5.5 8 10 12.5"],
  chevronDown: ["M4.5 6.2 8 9.8l3.5-3.6"],
  braces: ["M5.8 3c-1.1 0-1.6.6-1.6 1.7v1.7c0 .8-.5 1.3-1.2 1.6.7.3 1.2.8 1.2 1.6v1.7c0 1.1.5 1.7 1.6 1.7", "M10.2 3c1.1 0 1.6.6 1.6 1.7v1.7c0 .8.5 1.3 1.2 1.6-.7.3-1.2.8-1.2 1.6v1.7c0 1.1-.5 1.7-1.6 1.7"],
  refresh: ["M13 8a5 5 0 1 1-1.3-3.4", "M13 2.5v2.8h-2.8"],
  external: ["M9.5 2.5h4v4", "M7.5 8.5l6-6", "M12.5 9.2v3.3a1 1 0 0 1-1 1h-8a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1h3.3"],
  sun: ["M8 10.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Z", "M8 1.8v1.4", "M8 12.8v1.4", "M1.8 8h1.4", "M12.8 8h1.4", "M3.6 3.6l1 1", "M11.4 11.4l1 1", "M12.4 3.6l-1 1", "M4.6 11.4l-1 1"],
  moon: ["M12.8 9.8A5.2 5.2 0 0 1 6.2 3.2a5.4 5.4 0 1 0 6.6 6.6Z"],
  monitor: ["M2.5 3h11a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1Z", "M5.5 13.5h5", "M8 11.5v2"],
  prompt: ["M3.5 2.5h9a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1Z", "M5.2 6h5.6", "M5.2 8.5h4.2", "M5.2 11h2.6"],
  enter: ["M12.5 4v4a1.5 1.5 0 0 1-1.5 1.5H4", "M6.5 7 4 9.5 6.5 12"],
  close: ["M4 4l8 8", "M12 4l-8 8"],
};

function icon(name, size = 15, cls = "") {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("width", String(size));
  svg.setAttribute("height", String(size));
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.45");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", cls ? `ic ${cls}` : "ic");
  for (const d of (Object.hasOwn(ICONS, name) ? ICONS[name] : [])) {
    const p = document.createElementNS(SVG_NS, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}
