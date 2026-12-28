"use strict";
const corner = new URLSearchParams(location.search).get("corner") || "top-right";
const bottom = corner.startsWith("bottom");
const MAX = 4;
const ICONS = {
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-5M12 8h.01"/>',
  success: '<circle cx="12" cy="12" r="10"/><path d="m8 12 3 3 5-6"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  warning: '<path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4M12 17h.01"/>',
  error: '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6M9 9l6 6"/>',
  critical: '<path d="M7.9 2h8.2L22 7.9v8.2L16.1 22H7.9L2 16.1V7.9z"/><path d="M12 8v4M12 16h.01"/>',
  bell: '<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.9 1.9 0 0 0 3.4 0"/>',
  printer: '<path d="M6 9V2h12v7M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/><path d="M6 14h12v8H6z"/>',
  camera: '<path d="M14.5 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3z"/><circle cx="12" cy="13" r="3"/>',
  door: '<path d="M13 4h3a2 2 0 0 1 2 2v14M2 20h3M13 20h9M10 12v.01"/><path d="M13 4.6v16.2a1 1 0 0 1-1.2 1L5 20V5.6a2 2 0 0 1 1.5-1.9l4-1A2 2 0 0 1 13 4.6z"/>',
  home: '<path d="m3 10 9-7 9 7v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M9 22V12h6v10"/>',
  lock: '<rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  power: '<path d="M12 2v10M18.4 6.6a9 9 0 1 1-12.8 0"/>',
  bolt: '<path d="M13 2 3 14h9l-1 8 10-12h-9z"/>',
  thermometer: '<path d="M14 4v10.5a4 4 0 1 1-4 0V4a2 2 0 0 1 4 0z"/>',
  water: '<path d="M12 2.7 6.3 8.4a8 8 0 1 0 11.4 0z"/>',
  fire: '<path d="M8.5 14.5A2.5 2.5 0 0 0 11 12c0-1.4-.5-2-1-3-1.1-2.1-.2-4 2-6 .5 2.5 2 4.9 4 6.5 2 1.6 3 3.5 3 5.5a7 7 0 1 1-14 0c0-1.2.4-2.3 1-3.4.2 1.5 1.2 2.9 2.5 2.9z"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3"/>',
  clock: '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
};
const DEFAULT_ICON = { info: "info", success: "success", warning: "warning", error: "error", critical: "critical" };

let toasts = [];
let skew = 0;

function iconEl(t) {
  const box = document.createElement("div");
  box.className = "icon";
  const name = t.icon || DEFAULT_ICON[t.level] || "info";
  if (/^https?:\/\//.test(name)) {
    const img = document.createElement("img");
    img.src = name;
    img.alt = "";
    box.append(img);
  } else if (ICONS[name]) {
    box.innerHTML = `<svg viewBox="0 0 24 24">${ICONS[name]}</svg>`;
  } else {
    box.textContent = name;
  }
  return box;
}

function bar(cls) {
  const b = document.createElement("div");
  b.className = "bar " + cls;
  b.append(document.createElement("div"));
  return b;
}

function render() {
  const list = toasts.filter((t) => t.corner === corner).slice(0, MAX);
  if (bottom) list.reverse();
  const main = document.getElementById("toasts");
  main.replaceChildren(...list.map((t) => {
    const el = document.createElement("div");
    el.className = "toast " + t.level;
    el.dataset.id = t.id;
    el.append(iconEl(t));
    const text = document.createElement("div");
    text.className = "text";
    if (t.title) {
      const h = document.createElement("div");
      h.className = "title";
      h.textContent = t.title;
      text.append(h);
    }
    if (t.message) {
      const p = document.createElement("div");
      p.className = "msg";
      p.textContent = t.message;
      text.append(p);
    }
    el.append(text);
    const hasProgress = typeof t.progress === "number";
    if (hasProgress) {
      const pct = document.createElement("div");
      pct.className = "pct";
      pct.textContent = Math.round(t.progress) + "%";
      el.append(pct);
      const b = bar("progress" + (t.countdown && t.until ? " both" : ""));
      b.firstChild.style.width = t.progress + "%";
      el.append(b);
    }
    if (t.countdown && t.until) {
      const b = bar("countdown");
      b.dataset.until = t.until;
      b.dataset.duration = t.duration;
      el.append(b);
    }
    el.addEventListener("click", () => dismiss(t.id));
    return el;
  }));
  tick();
}

function tick() {
  const now = Date.now() + skew;
  document.querySelectorAll(".bar.countdown").forEach((b) => {
    const left = new Date(b.dataset.until).getTime() - now;
    const frac = Math.max(0, Math.min(1, left / (Number(b.dataset.duration) * 1000)));
    b.firstChild.style.width = frac * 100 + "%";
  });
}

function dismiss(id) {
  fetch("/api/toasts/live/dismiss", { method: "POST", headers: { "Content-Type": "application/json", "X-Pikiosk": "1" }, body: JSON.stringify({ id }) });
}

function connect() {
  const es = new EventSource("/api/toasts/live");
  es.onmessage = (e) => {
    const d = JSON.parse(e.data);
    skew = new Date(d.now).getTime() - Date.now();
    toasts = d.toasts || [];
    render();
  };
  es.onerror = () => {
    es.close();
    setTimeout(connect, 2000);
  };
}

setInterval(tick, 100);
connect();
