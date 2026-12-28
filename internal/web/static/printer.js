"use strict";
const params = new URLSearchParams(location.search);
const base = (params.get("url") || "").replace(/\/+$/, "");
const $ = (id) => document.getElementById(id);
const LABELS = { standby: "Idle", printing: "Printing", paused: "Paused", complete: "Complete", cancelled: "Cancelled", error: "Error", offline: "Offline" };

$("name").textContent = params.get("name") || "Printer";
document.title = $("name").textContent;

let meta = null;
let metaFile = "";

function fileLabel(path) {
  if (!path) return "";
  const parts = path.split("/");
  // Sliced 3MF projects: <name>.gcode/Metadata/plate_1.gcode
  const m = parts.indexOf("Metadata");
  let name = m > 0 ? parts[m - 1] : parts[parts.length - 1];
  return name.replace(/\.(gcode|3mf)$/i, "");
}

function dur(s) {
  if (!isFinite(s) || s < 0) return "–";
  s = Math.round(s);
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
  if (h > 0) return `${h}h ${String(m).padStart(2, "0")}m`;
  if (m > 0) return `${m}m`;
  return `${s}s`;
}

function clock(d) {
  return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

async function getJSON(path) {
  const res = await fetch(base + path, { cache: "no-store" });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return (await res.json()).result;
}

async function loadMeta(file) {
  if (file === metaFile) return;
  metaFile = file;
  meta = null;
  if (!file) return;
  try {
    meta = await getJSON("/server/files/metadata?filename=" + encodeURIComponent(file));
  } catch (e) {
    meta = null;
  }
}

function progressOf(st) {
  const sd = st.virtual_sdcard || {};
  if (meta && meta.gcode_start_byte && meta.gcode_end_byte > meta.gcode_start_byte && sd.file_position) {
    const p = (sd.file_position - meta.gcode_start_byte) / (meta.gcode_end_byte - meta.gcode_start_byte);
    return Math.min(1, Math.max(0, p));
  }
  return sd.progress || 0;
}

function render(st) {
  const ps = st.print_stats || {};
  const state = ps.state || "standby";
  document.body.className = "state-" + state;
  $("state").textContent = LABELS[state] || state;
  $("file").textContent = fileLabel(ps.filename);
  const active = state === "printing" || state === "paused";
  const done = state === "complete";
  let p = progressOf(st);
  if (done) p = 1;
  const shown = active || done || state === "cancelled" || state === "error";
  $("pct").textContent = shown ? Math.floor(p * 100) + "%" : "";
  $("bar").style.width = (shown ? p * 100 : 0) + "%";

  const elapsed = ps.print_duration || 0;
  let left = NaN;
  if (active) {
    const slicer = meta && meta.estimated_time ? meta.estimated_time - elapsed : NaN;
    const byFile = p > 0 ? elapsed / p - elapsed : NaN;
    left = p < 0.15 && isFinite(slicer) ? slicer : byFile;
    if (!isFinite(left) && isFinite(slicer)) left = slicer;
    left = Math.max(0, left);
  }
  $("elapsed").textContent = shown ? dur(done ? ps.total_duration || elapsed : elapsed) : "–";
  $("left").textContent = active && isFinite(left) ? dur(left) : "–";
  $("eta").textContent = state === "printing" && isFinite(left) ? clock(new Date(Date.now() + left * 1000)) : "–";

  const info = ps.info || {};
  const total = info.total_layer || (meta && meta.layer_count) || 0;
  if (info.current_layer != null && total) $("layers").textContent = `${info.current_layer} / ${total}`;
  else if (total && shown) $("layers").textContent = String(total);
  else $("layers").textContent = "–";

  const colors = (meta && meta.filament_colors) || [];
  $("swatch").style.background = shown && colors[0] ? colors[0] : "transparent";
  $("filament-name").textContent = shown && meta ? meta.filament_type || "" : "";
  $("message").textContent = ps.message || (state === "error" ? "Printer reported an error" : "");
  return active;
}

async function poll() {
  let active = false;
  try {
    const st = await getJSON("/printer/objects/query?print_stats&display_status&virtual_sdcard");
    await loadMeta((st.status.print_stats || {}).filename || "");
    active = render(st.status);
  } catch (e) {
    document.body.className = "state-offline";
    $("state").textContent = LABELS.offline;
    $("message").textContent = base ? `${base}: ${e.message}` : "No printer URL";
  }
  setTimeout(poll, active ? 3000 : 15000);
}

poll();
