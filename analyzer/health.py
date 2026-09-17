import json
import os


def with_health(rpc_app):
    """Add a readiness route to an ASGI RPC application.

    server.py calls this only after loading its NLP and embedding models, so a
    reachable probe also proves the expensive startup work completed.
    """

    async def app(scope, receive, send):
        if scope["type"] == "http" and scope["method"] == "GET" and scope["path"] == "/healthz":
            body = json.dumps(
                {"status": "ok", "release": os.environ.get("RELEASE_SHA", "")},
                separators=(",", ":"),
            ).encode()
            await send(
                {
                    "type": "http.response.start",
                    "status": 200,
                    "headers": [
                        (b"content-type", b"application/json"),
                        (b"cache-control", b"no-store"),
                        (b"content-length", str(len(body)).encode()),
                    ],
                }
            )
            await send({"type": "http.response.body", "body": body})
            return

        await rpc_app(scope, receive, send)

    return app
