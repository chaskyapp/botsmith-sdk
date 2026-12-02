"""The conformance suite, as a stdlib unittest.

Nothing has to be installed to check the SDK. pytest picks these up too.
"""

from __future__ import annotations

import asyncio
import unittest
from pathlib import Path

from .runner import load_cases, run_case
from .sdk_adapter import factory

CASES_DIR = Path(__file__).resolve().parents[2] / "conformance" / "cases"


class ConformanceTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self) -> None:
        # IsolatedAsyncioTestCase runs the loop in debug mode, which reports any
        # await over 100ms as a slow callback. Every case here is a long poll
        # deliberately waiting, so that warning fires constantly and says
        # nothing. Turning it off keeps a green run readable.
        asyncio.get_running_loop().set_debug(False)

    async def test_conformance(self) -> None:
        cases = load_cases(CASES_DIR)
        self.assertTrue(cases, f"no cases found in {CASES_DIR}")

        for case in cases:
            with self.subTest(case=case["id"]):
                failures = await run_case(case, factory)
                if not failures:
                    continue
                lines = [f"{case['guarantee']} — {case['title']}"]
                lines += [f"  · {failure}" for failure in failures]
                # Printed only on failure: at the moment someone is deciding
                # whether this case is worth keeping, they should be reading
                # what breaks in production if it goes.
                lines.append(f"  why: {case['why']}")
                self.fail("\n".join(lines))

    async def test_runner_detects_a_mismatch(self) -> None:
        """Keeps the suite honest.

        A runner that has never failed a case is not a tested runner: it might
        report PASS because it checks nothing. The TypeScript side proves this
        with a deliberately naive bot; here it is cheaper to take a passing
        case, make one expectation impossible, and require the runner to
        notice.
        """
        cases = {case["id"]: case for case in load_cases(CASES_DIR)}
        target = cases.get("g2-offset-advances-when-handler-throws")
        self.assertIsNotNone(target, "g2 is missing; this guard needs it")

        # The first poll cannot possibly carry offset 999.
        target["exchanges"][0]["expect"]["body"]["offset"] = 999

        failures = await run_case(target, factory)
        self.assertTrue(
            failures,
            "the runner passed a case whose first expectation was impossible; "
            "it is not checking requests",
        )


    async def test_runner_detects_a_resend_that_did_not_wait(self) -> None:
        """Keeps waitedAtLeastMs honest: an unmeetable wait must fail a passing case."""
        cases = {case["id"]: case for case in load_cases(CASES_DIR)}
        target = cases.get("g11-429-does-not-stop-the-bot")
        self.assertIsNotNone(target, "g11 is missing; this guard needs it")

        # retry_after is 1s and the SDK waits about that; 60s is out of reach.
        target["exchanges"][1]["expect"]["waitedAtLeastMs"] = 60000

        failures = await run_case(target, factory)
        self.assertTrue(
            failures,
            "the runner passed a request that came far sooner than waitedAtLeastMs; "
            "it is not measuring arrival gaps",
        )


    async def test_management_runner_detects_a_null_optional(self) -> None:
        """Keeps the management half honest.

        Python is where this matters most: json.dumps writes None as null, and
        the server rejects a null even where the field is optional. A client
        that serialises its params wholesale looks correct and gets 400
        INVALID_INPUT. m1 must fail against one.
        """
        from .admin_adapter import ReportedAdminError
        from .runner import run_management_case

        cases = {case["id"]: case for case in load_cases(CASES_DIR)}
        target = cases.get("m1-omits-optionals-never-sends-null")
        self.assertIsNotNone(target, "m1 is missing; this guard needs it")

        class BrokenManagement:
            """Sends null for every unset optional instead of omitting it."""

            def __init__(self, base_url: str) -> None:
                self.base_url = base_url
                self.results: list[object] = []
                self.errors: list[ReportedAdminError] = []
                self.warnings: list[str] = []

            async def invoke(self, method: str, args: dict[str, object]) -> None:
                import httpx

                body = {
                    "operationID": "00000000-0000-4000-8000-000000000000",
                    "expectedRevision": args.get("expectedRevision"),
                    "command": args.get("command"),
                    "value": args.get("value"),
                    "botID": args.get("botID"),
                    "expectedCredentialVersion": args.get("expectedCredentialVersion"),
                }
                async with httpx.AsyncClient() as http:
                    response = await http.post(f"{self.base_url}/bot-management/commands", json=body)
                self.results.append(response.json())

            def describe(self) -> str:
                return "BrokenManagement"

            async def aclose(self) -> None:
                return None

        failures = await run_management_case(target, BrokenManagement)
        self.assertTrue(
            failures,
            "the runner passed a client that sends null for every optional; it is not checking bodies",
        )


if __name__ == "__main__":
    unittest.main()


class PollingDefaultTimeoutTest(unittest.IsolatedAsyncioTestCase):
    """An unset timeout_seconds must not become short polling.

    The server's own default is 0 (answer at once), so forwarding it would make
    the loop ask again with no pause. The runtime fills in
    DEFAULT_POLL_TIMEOUT_SECONDS; an explicit value, 0 included, is the author's
    choice and is left alone.
    """

    async def _timeout_sent(self, **options: int) -> int | None:
        from chasky_botsmith.polling import Polling, TransportDeps

        seen: list[int | None] = []

        class StubClient:
            async def get_updates(self, **kwargs: int | None) -> list[object]:
                seen.append(kwargs["timeout_seconds"])
                raise asyncio.CancelledError  # one request is enough

        deps = TransportDeps(client=StubClient(), on_update=_noop, on_error=lambda _e: None)  # type: ignore[arg-type]
        with self.assertRaises(asyncio.CancelledError):
            await Polling(**options).run(deps)
        return seen[0]

    async def test_unset_uses_the_long_poll_default(self) -> None:
        from chasky_botsmith.polling import DEFAULT_POLL_TIMEOUT_SECONDS

        self.assertEqual(await self._timeout_sent(), DEFAULT_POLL_TIMEOUT_SECONDS)

    async def test_explicit_values_are_kept(self) -> None:
        self.assertEqual(await self._timeout_sent(timeout_seconds=10), 10)
        self.assertEqual(await self._timeout_sent(timeout_seconds=0), 0)


async def _noop(_update: object) -> None:
    return None
