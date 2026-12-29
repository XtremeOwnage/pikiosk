"""Config flow for pikiosk."""

from __future__ import annotations

from collections.abc import Mapping
from typing import Any

import voluptuous as vol

from homeassistant.config_entries import ConfigFlow, ConfigFlowResult
from homeassistant.helpers.aiohttp_client import async_get_clientsession

from .api import KioskAuthError, KioskClient, KioskError
from .const import CONF_TOKEN, CONF_URL, DOMAIN

SCHEMA = vol.Schema({vol.Required(CONF_URL): str, vol.Required(CONF_TOKEN): str})


def _normalize(url: str) -> str:
    url = url.strip().rstrip("/")
    if "://" not in url:
        url = f"http://{url}"
    return url


class PiKioskConfigFlow(ConfigFlow, domain=DOMAIN):
    """Add a kiosk by URL and API token."""

    VERSION = 1

    async def _probe(self, url: str, token: str) -> tuple[dict[str, Any] | None, str | None]:
        client = KioskClient(async_get_clientsession(self.hass), url, token)
        try:
            cfg = await client.get("/api/config")
        except KioskAuthError:
            return None, "invalid_auth"
        except KioskError:
            return None, "cannot_connect"
        if not isinstance(cfg, dict) or not cfg.get("device_id"):
            return None, "cannot_connect"
        return cfg, None

    async def async_step_user(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        errors: dict[str, str] = {}
        if user_input is not None:
            url = _normalize(user_input[CONF_URL])
            token = user_input[CONF_TOKEN].strip()
            cfg, error = await self._probe(url, token)
            if error:
                errors["base"] = error
            else:
                await self.async_set_unique_id(cfg["device_id"])
                self._abort_if_unique_id_configured(updates={CONF_URL: url, CONF_TOKEN: token})
                return self.async_create_entry(
                    title=cfg.get("device_name") or cfg["device_id"],
                    data={CONF_URL: url, CONF_TOKEN: token},
                )
        return self.async_show_form(
            step_id="user",
            data_schema=self.add_suggested_values_to_schema(SCHEMA, user_input or {}),
            errors=errors,
        )

    async def async_step_reauth(self, entry_data: Mapping[str, Any]) -> ConfigFlowResult:
        return await self.async_step_reauth_confirm()

    async def async_step_reauth_confirm(
        self, user_input: dict[str, Any] | None = None
    ) -> ConfigFlowResult:
        errors: dict[str, str] = {}
        entry = self._get_reauth_entry()
        if user_input is not None:
            token = user_input[CONF_TOKEN].strip()
            cfg, error = await self._probe(entry.data[CONF_URL], token)
            if error:
                errors["base"] = error
            elif cfg["device_id"] != entry.unique_id:
                return self.async_abort(reason="wrong_device")
            else:
                return self.async_update_reload_and_abort(entry, data_updates={CONF_TOKEN: token})
        return self.async_show_form(
            step_id="reauth_confirm",
            data_schema=vol.Schema({vol.Required(CONF_TOKEN): str}),
            errors=errors,
        )

    async def async_step_reconfigure(
        self, user_input: dict[str, Any] | None = None
    ) -> ConfigFlowResult:
        errors: dict[str, str] = {}
        entry = self._get_reconfigure_entry()
        if user_input is not None:
            url = _normalize(user_input[CONF_URL])
            token = user_input[CONF_TOKEN].strip()
            cfg, error = await self._probe(url, token)
            if error:
                errors["base"] = error
            elif cfg["device_id"] != entry.unique_id:
                return self.async_abort(reason="wrong_device")
            else:
                return self.async_update_reload_and_abort(
                    entry, data_updates={CONF_URL: url, CONF_TOKEN: token}
                )
        return self.async_show_form(
            step_id="reconfigure",
            data_schema=self.add_suggested_values_to_schema(SCHEMA, user_input or dict(entry.data)),
            errors=errors,
        )
