---
title: Toasts
description: Notification cards over the screen, with levels, icons, progress and countdown bars.
---

# Toasts

A toast is a notification card drawn over whatever is showing, in a screen corner. Up to four show per corner, newest nearest the corner; more wait their turn. Tapping a toast dismisses it.

| Field | |
| --- | --- |
| `title`, `message` | At least one. The message wraps to two lines. |
| `level` | `info` (default), `success`, `warning`, `error`, `critical`. Sets the color, the default icon and the default duration. `critical` pulses. |
| `icon` | A built-in name (`info`, `success`, `check`, `warning`, `error`, `critical`, `bell`, `printer`, `camera`, `door`, `home`, `lock`, `power`, `bolt`, `thermometer`, `water`, `fire`, `download`, `clock`), an emoji, or an `http(s)` image URL. |
| `duration` | Seconds on screen. Default per level: 8 for `info` and `success`, 15 for `warning`; `error` and `critical` stay until dismissed. |
| `sticky` | `true` keeps the toast until dismissed. |
| `countdown` | `true` draws a bar that runs out when the toast closes. |
| `progress` | 0-100: a progress bar and percentage. |
| `id` | Sending the same id again updates that toast; fields left out keep their values. Useful for progress. |
| `corner` | `top-left`, `top-right` (default), `bottom-left`, `bottom-right`. |

## Defaults

*Display & sleep → Picture-in-picture and toasts* sets the default corner and the seconds for each level, and the PiP frame. The API is `PUT /api/config/toasts`:

```json
{"corner": "top-right", "seconds": {"info": 8, "success": 8, "warning": 15, "error": 0, "critical": 0}}
```

0 seconds stays until dismissed; a missing level uses the default.
| `sound` | A sound to play with it, as for `play_sound`. |

The toasts of a corner share one Chromium window, sized to the cards, placed nearest the corner before any [picture-in-picture](picture-in-picture.md) window there.

## Sending

```sh
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"title": "Front door", "message": "Someone is at the door", "level": "warning", "icon": "door", "countdown": true}' \
  http://pikiosk.local/api/toast
```

```json
{"action": "toast", "id": "print", "title": "Benchy", "icon": "printer", "progress": 42, "sticky": true}
{"action": "toast", "id": "print", "progress": 43}
{"action": "dismiss_toast", "id": "print"}
```

The second and third lines go to the MQTT `…/cmd` topic. `…/cmd/toast` takes a plain message, and `…/cmd/dismiss_toast` an id (empty dismisses all). The Control page has a form to send a test toast.
