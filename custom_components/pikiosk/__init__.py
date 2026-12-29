"""pikiosk: actions for toasts, picture-in-picture windows, views and more."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

import voluptuous as vol

from homeassistant.config_entries import ConfigEntry, ConfigEntryState
from homeassistant.const import ATTR_DEVICE_ID
from homeassistant.core import HomeAssistant, ServiceCall, ServiceResponse, SupportsResponse
from homeassistant.exceptions import (
    ConfigEntryAuthFailed,
    ConfigEntryNotReady,
    HomeAssistantError,
    ServiceValidationError,
)
from homeassistant.helpers import config_validation as cv, device_registry as dr
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.typing import ConfigType

from .api import KioskAuthError, KioskClient, KioskError
from .const import CONF_TOKEN, CONF_URL, CORNERS, DOMAIN, LEVELS

CONFIG_SCHEMA = cv.config_entry_only_config_schema(DOMAIN)

ATTR_OPTIONS = "options"


@dataclass
class KioskData:
    client: KioskClient
    device_id: str


type PiKioskConfigEntry = ConfigEntry[KioskData]


async def async_setup_entry(hass: HomeAssistant, entry: PiKioskConfigEntry) -> bool:
    client = KioskClient(async_get_clientsession(hass), entry.data[CONF_URL], entry.data[CONF_TOKEN])
    try:
        cfg = await client.get("/api/config")
        system = await client.get("/api/system")
    except KioskAuthError as err:
        raise ConfigEntryAuthFailed(str(err)) from err
    except KioskError as err:
        raise ConfigEntryNotReady(str(err)) from err

    device_id = cfg["device_id"]
    info = (system or {}).get("info") or {}
    dr.async_get(hass).async_get_or_create(
        config_entry_id=entry.entry_id,
        identifiers={(DOMAIN, device_id)},
        name=cfg.get("device_name") or device_id,
        manufacturer="pikiosk",
        model="Kiosk API",
        sw_version=info.get("version"),
        configuration_url=client.url,
    )
    entry.runtime_data = KioskData(client=client, device_id=device_id)
    return True


async def async_unload_entry(hass: HomeAssistant, entry: PiKioskConfigEntry) -> bool:
    return True


def _device_entry_ids(device: dr.DeviceEntry) -> set[str]:
    # Home Assistant 2026.10 replaced config_entries with a single config_entry_id.
    if (entry_id := getattr(device, "config_entry_id", None)) is not None:
        return {entry_id}
    return set(device.config_entries)


def _entries_for_call(hass: HomeAssistant, call: ServiceCall) -> list[PiKioskConfigEntry]:
    loaded = [
        e for e in hass.config_entries.async_entries(DOMAIN) if e.state is ConfigEntryState.LOADED
    ]
    device_ids = call.data.get(ATTR_DEVICE_ID)
    if not device_ids:
        if len(loaded) == 1:
            return loaded
        raise ServiceValidationError(
            translation_domain=DOMAIN,
            translation_key="device_required" if loaded else "no_kiosk",
        )
    if isinstance(device_ids, str):
        device_ids = [device_ids]
    registry = dr.async_get(hass)
    entries: list[PiKioskConfigEntry] = []
    for dev_id in device_ids:
        device = registry.async_get(dev_id)
        match = [e for e in loaded if device and e.entry_id in _device_entry_ids(device)]
        if not match:
            raise ServiceValidationError(
                translation_domain=DOMAIN,
                translation_key="not_a_kiosk",
                translation_placeholders={"device_id": dev_id},
            )
        entries.extend(match)
    return entries


DEVICE = {vol.Optional(ATTR_DEVICE_ID): vol.Any(cv.string, [cv.string])}
OPTIONS = {vol.Optional(ATTR_OPTIONS): dict}
CORNER = vol.In(CORNERS)
DURATION = vol.All(vol.Coerce(float), vol.Range(min=0))
PERCENT = vol.All(vol.Coerce(int), vol.Range(min=0, max=100))


@dataclass
class Action:
    path: str
    schema: dict
    # service field -> API field
    rename: dict[str, str] | None = None


ACTIONS: dict[str, Action] = {
    "show_toast": Action(
        "/api/toast",
        {
            vol.Optional("title"): cv.string,
            vol.Optional("message"): cv.string,
            vol.Optional("level"): vol.In(LEVELS),
            vol.Optional("icon"): cv.string,
            vol.Optional("duration"): DURATION,
            vol.Optional("sticky"): cv.boolean,
            vol.Optional("countdown"): cv.boolean,
            vol.Optional("progress"): vol.All(vol.Coerce(float), vol.Range(min=0, max=100)),
            vol.Optional("sound"): cv.string,
            vol.Optional("corner"): CORNER,
            vol.Optional("id"): cv.string,
        },
    ),
    "dismiss_toast": Action("/api/toast/dismiss", {vol.Optional("id"): cv.string}),
    "open_pip": Action(
        "/api/pip",
        {
            vol.Required("view"): cv.string,
            vol.Optional("id"): cv.string,
            vol.Optional("corner"): CORNER,
            vol.Optional("size"): vol.All(vol.Coerce(int), vol.Range(min=10, max=60)),
            vol.Optional("duration"): DURATION,
            vol.Optional("frame"): vol.All(vol.Coerce(int), vol.Range(min=-1, max=20)),
            vol.Optional("opacity"): vol.All(vol.Coerce(int), vol.Range(min=10, max=100)),
        },
        rename={"view": "name"},
    ),
    "close_pip": Action("/api/pip/close", {vol.Required("id"): cv.string}),
    "show_view": Action(
        "/api/view",
        {vol.Required("view"): cv.string, vol.Optional("duration"): DURATION},
        rename={"view": "name"},
    ),
    "show_url": Action(
        "/api/url", {vol.Required("url"): cv.string, vol.Optional("duration"): DURATION}
    ),
    "play_stream": Action(
        "/api/stream", {vol.Required("url"): cv.string, vol.Optional("duration"): DURATION}
    ),
    "stop_stream": Action("/api/stream/stop", {}),
    "start_rotation": Action(
        "/api/rotation", {vol.Required("rotation"): cv.string}, rename={"rotation": "name"}
    ),
    "next_rotation": Action("/api/rotation/next", {}),
    "resume_rotation": Action("/api/rotation/resume", {}),
    "stop_rotation": Action("/api/rotation/stop", {}),
    "play_sound": Action(
        "/api/sound/play",
        {vol.Required("sound"): cv.string, vol.Optional("volume"): PERCENT},
        rename={"sound": "path"},
    ),
    "stop_sound": Action("/api/sound/stop", {}),
    "reload": Action("/api/reload", {}),
    "command": Action("/api/command", {vol.Required("action"): cv.string}),
}


def _build_body(action: Action, data: dict[str, Any]) -> dict[str, Any]:
    body: dict[str, Any] = dict(data.get(ATTR_OPTIONS) or {})
    rename = action.rename or {}
    for key, value in data.items():
        if key not in (ATTR_DEVICE_ID, ATTR_OPTIONS):
            body[rename.get(key, key)] = value
    return body


async def async_setup(hass: HomeAssistant, config: ConfigType) -> bool:
    for name, action in ACTIONS.items():

        async def handle(call: ServiceCall, action: Action = action) -> ServiceResponse:
            body = _build_body(action, dict(call.data))
            results: dict[str, Any] = {}
            for entry in _entries_for_call(hass, call):
                try:
                    resp = await entry.runtime_data.client.post(action.path, body)
                except KioskAuthError as err:
                    entry.async_start_reauth(hass)
                    raise HomeAssistantError(f"{entry.title}: {err}") from err
                except KioskError as err:
                    raise HomeAssistantError(f"{entry.title}: {err}") from err
                results[entry.runtime_data.device_id] = resp if isinstance(resp, dict) else {}
            if len(results) == 1:
                return next(iter(results.values()))
            return {"kiosks": results}

        hass.services.async_register(
            DOMAIN,
            name,
            handle,
            schema=vol.Schema({**DEVICE, **OPTIONS, **action.schema}),
            supports_response=SupportsResponse.OPTIONAL,
        )
    return True
