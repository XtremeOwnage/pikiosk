---
title: Picture-in-picture
description: Small windows over the main view, and the 3D printer view.
---

# Picture-in-picture

A picture-in-picture (PiP) window shows a view in a corner of the screen, over whatever is showing: a web page, a stream or a rotation. Any view can open as one.

| Setting | |
| --- | --- |
| View | Any view. Web and printer views open in a Chromium window, streams in an mpv window. |
| Corner | `top-left`, `top-right`, `bottom-left` or `bottom-right` (default). Windows in the same corner stack toward the middle of the screen. |
| Size | Width in percent of the screen, 10-60, default 25. The height is 9/16 of the width. Chromium windows are at least 500 px wide. |
| Duration | Seconds until it closes; none keeps it open until closed. |
| Frame | Border width in pixels, -1 for none; overrides the default frame width. |

## Frame

Windows have a border so they stand apart from the view behind them. *Display & sleep → Picture-in-picture and toasts*, or `PUT /api/config/pip_frame` with `{"width": 3, "color": "#5a6472"}`, sets the default width (0-20 px, 0 for none) and the color for all windows; both are the defaults shown. A window's `frame` overrides the width. Toasts have no frame.

*Keep PiPs beside the view*, or `"beside": true` in the same request, narrows the main view on one side so the windows there cover none of it: the side whose windows are wider. Windows on the other side and toasts stay over the view. The view goes back to full width when the last window closes.

*PiP opacity* and *Toast opacity* (10-100 %, default 100) set how much of the view shows through. API: `opacity` in `PUT /api/config/pip_frame` and `PUT /api/config/toasts`; a PiP's own `opacity` overrides the default.

## Opening and closing

| From | |
| --- | --- |
| Control → *Picture-in-picture* | Pick a view, corner, width and duration. *Keep open across restarts* saves it in the configuration instead. Open windows are listed below, each with a close button. |
| REST | `POST /api/pip` and `POST /api/pip/close`, see the [REST API](../reference/rest-api.md#commands). |
| MQTT | `…/cmd/pip`, `…/cmd/close_pip`, or `{"action": "pip", …}` on `…/cmd`, see [MQTT](../reference/mqtt.md#commands). |
| Configuration | `pips` in `PUT /api/config/pips`: windows that open at boot and stay open. |

Giving a window an `id` replaces the window with that id, so an automation can move or resize its own window without opening another.

## Screen layout

Sway hides floating windows behind a full-screen one. While a PiP window or a toast is open, the browser and the stream window leave full-screen mode and cover the screen as borderless floating windows, the browser with its toolbar above the top edge; they go back to full screen when the last one closes.

Web windows and toasts belong to a second Chromium with its own profile (`chromium-windows` in the state directory) and DevTools port (the main port + 1). It starts with the first window and exits with the last. Sign-ins made in the main browser do not carry over; use the view's auth or headers settings.

## Printer view

The *3D printer* view type shows a Klipper printer's progress from its Moonraker API: state, file, percent done, elapsed time, time left, finish time, layers and filament. It fits any window size, so it works full screen and as a PiP.

| Field | |
| --- | --- |
| URL | Moonraker's base URL, such as `http://printer.lan:7125`. |

The page polls `/printer/objects/query?print_stats&display_status&virtual_sdcard` every 3 s while printing and every 15 s otherwise, and `/server/files/metadata` once per file for the slicer's estimate and layer count. The kiosk page calls Moonraker from another origin, so Moonraker (`cors_domains` in `moonraker.conf`) or a proxy in front of it must answer with `Access-Control-Allow-Origin`.
