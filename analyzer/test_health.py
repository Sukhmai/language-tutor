import asyncio
import json
import os
from unittest import TestCase, mock


class HealthTest(TestCase):
    def test_health_reports_release(self):
        from health import with_health

        messages = []

        async def rpc_app(scope, receive, send):
            self.fail("RPC app should not handle /healthz")

        app = with_health(rpc_app)

        async def receive():
            return {"type": "http.request", "body": b"", "more_body": False}

        async def send(message):
            messages.append(message)

        scope = {
            "type": "http",
            "method": "GET",
            "path": "/healthz",
            "headers": [],
        }
        with mock.patch.dict(os.environ, {"RELEASE_SHA": "abc123"}):
            asyncio.run(app(scope, receive, send))

        self.assertEqual(200, messages[0]["status"])
        self.assertEqual(
            {"status": "ok", "release": "abc123"},
            json.loads(messages[1]["body"]),
        )
