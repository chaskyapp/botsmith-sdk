"""The management client. Bodies are built field by field, never serialised whole."""

from __future__ import annotations

import uuid
from dataclasses import dataclass
from typing import Any, Callable

import httpx

from .errors import AdminError, AdminTransportError, DeveloperKey, code_for
from .types import DeveloperKeyReveal, DeveloperKeyView
from .types import (
    BotView,
    Capability,
    CommandKind,
    CommandResult,
    DialogueEvent,
    GrantView,
    Page,
    SecretReveal,
    WebhookRebindResult,
    bot_from_wire,
    event_from_wire,
    rebind_result_from_wire,
)


@dataclass(slots=True)
class PageParams:
    """Only cursor and limit exist; the server rejects any other query key."""

    cursor: str | None = None
    limit: int | None = None


@dataclass(slots=True)
class CommandParams:
    command: CommandKind
    expected_revision: int
    value: str | None = None
    bot_id: str | None = None
    expected_credential_version: int | None = None
    #: Reused verbatim on a retry, exactly like the runtime's Idempotency-Key.
    operation_id: str | None = None


#: The header a developer key travels in. Never ``Authorization``: sharing that
#: header with the session would make "brought two credentials" indistinguishable
#: from "brought one".
DEVELOPER_KEY_HEADER = "X-Chasky-Dev-Secret"


class AdminClient:
    def __init__(
        self,
        *,
        base_url: str,
        developer_key: DeveloperKey | None = None,
        bearer_token: str | None = None,
        http: httpx.AsyncClient | None = None,
        new_operation_id: Callable[[], str] | None = None,
    ) -> None:
        # EXACTLY ONE credential. Not zero, not both.
        #
        # The server rejects a request carrying two credentials instead of
        # picking one, because picking by precedence hides a misconfiguration.
        # This mirrors that rule at construction time, so the mistake surfaces
        # where it was made rather than as an anonymous 401 on the first call.
        if developer_key and bearer_token:
            raise ValueError(
                "pass a developer_key or a bearer_token, not both: the server "
                "rejects a request carrying two credentials rather than "
                "choosing between them"
            )
        if not developer_key and not bearer_token:
            raise ValueError("a developer_key or a bearer_token is required")
        self._base_url = base_url.rstrip("/")
        self._developer_key = developer_key
        self._bearer_token = bearer_token
        self._owns_http = http is None
        self._http = http or httpx.AsyncClient(timeout=30)
        self._new_operation_id = new_operation_id or (lambda: str(uuid.uuid4()))

    async def __aenter__(self) -> "AdminClient":
        return self

    async def __aexit__(self, *_exc: object) -> None:
        await self.aclose()

    async def aclose(self) -> None:
        if self._owns_http:
            await self._http.aclose()

    def __repr__(self) -> str:
        # The API secret and the session token must not surface here.
        return f"AdminClient(base_url={self._base_url!r}, <credentials redacted>)"

    async def capability(self) -> Capability:
        data = await self._request("GET", "/capability")
        return Capability(
            enabled=data.get("enabled", False),
            can_manage_administrators=data.get("canManageAdministrators", False),
            max_bots=data.get("maxBots", 0),
            webhook_enabled=data.get("webhookEnabled", False),
            developer_keys_enabled=data.get("developerKeysEnabled", False),
        )

    async def bots(self, params: PageParams | None = None) -> Page[BotView]:
        data = await self._request("GET", "/bots", page=params)
        return Page(
            items=[bot_from_wire(item) for item in data.get("items") or []],
            has_more=data.get("hasMore", False),
            next_cursor=data.get("nextCursor"),
        )

    async def bot(self, bot_id: str) -> BotView:
        return bot_from_wire(await self._request("GET", f"/bots/{bot_id}"))

    async def dialogue(self, params: PageParams | None = None) -> tuple[DialogueEvent, Page[DialogueEvent]]:
        data = await self._request("GET", "/dialogue", page=params)
        page = Page(
            items=[event_from_wire(item) for item in data.get("items") or []],
            has_more=data.get("hasMore", False),
            next_cursor=data.get("nextCursor"),
        )
        return event_from_wire(data.get("current") or {}), page

    async def developer_keys(self) -> list[DeveloperKeyView]:
        """The caller's developer keys, revoked ones included.

        Each carries a publishable preview, never the hash or the value: the
        value exists once, in the confirm that issued it.
        """
        data = await self._request("GET", "/developer-keys")
        # The first management response whose data is a LIST. _request returns
        # `data or {}`, which turns an empty list into a dict, so the type is
        # checked here instead of trusted.
        items = data if isinstance(data, list) else []
        return [
            DeveloperKeyView(
                preview=item.get("preview", ""),
                created_at=item.get("createdAt", ""),
                label=item.get("label"),
                revoked_at=item.get("revokedAt"),
            )
            for item in items
        ]

    async def command(self, params: CommandParams) -> CommandResult:
        # Built key by key, and ONLY when set.
        #
        # This is where Python differs from the other two SDKs and why the m1
        # case exists: json.dumps writes None as null, and the server rejects a
        # null even where the field is optional. Serialising a dataclass whole
        # would produce 400 INVALID_INPUT for a call the caller wrote correctly.
        body: dict[str, Any] = {
            "operationID": params.operation_id or self._new_operation_id(),
            "expectedRevision": params.expected_revision,
            "command": params.command,
        }
        if params.value is not None:
            body["value"] = params.value
        if params.bot_id is not None:
            body["botID"] = params.bot_id
        if params.expected_credential_version is not None:
            body["expectedCredentialVersion"] = params.expected_credential_version

        data = await self._request("POST", "/commands", body=body)
        secret = data.get("secret")
        developer_key = data.get("developerKey")
        return CommandResult(
            event=event_from_wire(data.get("event") or {}),
            secret=SecretReveal(
                bot_id=secret.get("botID", ""),
                token=secret.get("token", ""),
                version=secret.get("version", 0),
            )
            if secret
            else None,
            developer_key=DeveloperKeyReveal(
                value=developer_key.get("value", ""),
                owner_id=developer_key.get("ownerID", ""),
                created_at=developer_key.get("createdAt", ""),
            )
            if developer_key
            else None,
            recovery_required=data.get("recoveryRequired", False),
        )

    async def create_bot(self, params: "CreateBotParams") -> "CreateBotResult":
        """Create a bot in one call, driving the four-step dialogue.

        See facade.py for what this can and cannot hide.
        """
        from .facade import create_bot as _create_bot

        return await _create_bot(self, params)

    async def rebind(self, *, from_: str, to: str | None = None) -> WebhookRebindResult:
        """Bind every webhook on the key ``from_`` to another key, so ``from_``
        can be revoked without suspending any of them.

        Keys are named by their preview (``sk_`` + 6 hex). Only the bound key
        changes: the URL, the secret, the state and the delivery in flight stay
        as they are, so a rotation cuts nothing. With a developer key, call it
        authenticated with the NEW key and leave ``to`` unset: the destination is
        the key itself, and naming any other answers 403 WEBHOOK_KEY_MISMATCH.

        ``from_`` carries the underscore because ``from`` is a keyword. A
        ``409 WEBHOOK_KEY_REVOKED`` still carries what moved, on
        ``AdminError.rebound``.
        """
        # ``to`` only when set: json.dumps would write None as null, which the
        # server rejects, and with a key an omitted ``to`` means "to me".
        body: dict[str, Any] = {"from": from_}
        if to is not None:
            body["to"] = to
        return rebind_result_from_wire(await self._request("POST", "/webhooks/rebind", body=body))

    async def grant(self, target_id: str, *, enabled: bool, expected_revision: int,
                    operation_id: str | None = None) -> GrantView:
        body = {
            "operationID": operation_id or self._new_operation_id(),
            "expectedRevision": expected_revision,
            "enabled": enabled,
        }
        data = await self._request("PUT", f"/administrators/{target_id}", body=body)
        return GrantView(
            target_id=data.get("targetID", ""),
            revision=data.get("revision", 0),
            enabled=data.get("enabled", False),
        )

    async def _request(
        self,
        method: str,
        path: str,
        *,
        body: dict[str, Any] | None = None,
        page: PageParams | None = None,
    ) -> dict[str, Any]:
        params: dict[str, str] = {}
        if page is not None:
            if page.cursor is not None:
                params["cursor"] = page.cursor
            if page.limit is not None:
                params["limit"] = str(page.limit)

        # ONE credential leaves this client, never two. The server treats a key
        # next to a session as a misconfiguration and answers 401 instead of
        # choosing, so sending both would turn a working key into a mystery.
        headers: dict[str, str] = {}
        if self._developer_key:
            headers[DEVELOPER_KEY_HEADER] = self._developer_key
        elif self._bearer_token:
            headers["Authorization"] = f"Bearer {self._bearer_token}"

        label = f"{method} {path}"
        try:
            response = await self._http.request(
                method,
                f"{self._base_url}/bot-management{path}",
                params=params or None,
                headers=headers,
                # httpx sets Content-Type: application/json for `json=`, with no
                # charset — which is what the server's media-type check needs.
                json=body if body is not None else None,
            )
        except Exception as error:  # noqa: BLE001
            raise AdminTransportError(f"{label} could not reach the server: {error}") from error

        try:
            envelope = response.json()
        except Exception as error:  # noqa: BLE001
            raise AdminTransportError(
                f"{label} returned a body that is not JSON (HTTP {response.status_code})"
            ) from error

        if not isinstance(envelope, dict) or not envelope.get("ok"):
            code = code_for(((envelope or {}).get("error") or {}).get("code"), response.status_code)
            # The one failure that carries data: a rebind whose destination key
            # was revoked mid-call answers 409 with the same data a success does.
            data = (envelope or {}).get("data") if isinstance(envelope, dict) else None
            rebound = (
                rebind_result_from_wire(data)
                if code == "WEBHOOK_KEY_REVOKED" and isinstance(data, dict)
                else None
            )
            raise AdminError(code, response.status_code, label, rebound)
        return envelope.get("data") or {}
