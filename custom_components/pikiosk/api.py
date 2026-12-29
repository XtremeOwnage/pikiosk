"""HTTP client for the kioskd REST API."""

from __future__ import annotations

from typing import Any

import aiohttp


class KioskError(Exception):
    """The kiosk returned an error or could not be reached."""


class KioskAuthError(KioskError):
    """The API token was rejected."""


class KioskClient:
    """Calls one kiosk's /api endpoints with a bearer token."""

    def __init__(self, session: aiohttp.ClientSession, url: str, token: str) -> None:
        self._session = session
        self.url = url.rstrip("/")
        self._token = token

    async def request(
        self, method: str, path: str, body: dict[str, Any] | None = None
    ) -> Any:
        try:
            async with self._session.request(
                method,
                f"{self.url}{path}",
                json=body,
                headers={"Authorization": f"Bearer {self._token}"},
                timeout=aiohttp.ClientTimeout(total=15),
            ) as resp:
                if resp.status == 401:
                    raise KioskAuthError("API token rejected")
                try:
                    data: Any = await resp.json(content_type=None)
                except ValueError:
                    data = None
                if resp.status >= 400:
                    msg = data.get("error") if isinstance(data, dict) else None
                    raise KioskError(msg or f"HTTP {resp.status}")
                return data
        except (aiohttp.ClientError, TimeoutError) as err:
            raise KioskError(str(err) or type(err).__name__) from err

    async def get(self, path: str) -> Any:
        return await self.request("GET", path)

    async def post(self, path: str, body: dict[str, Any] | None = None) -> Any:
        return await self.request("POST", path, body or {})
