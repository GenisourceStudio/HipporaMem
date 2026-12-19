#!/usr/bin/env python3
"""Local HTTP cross-encoder reranker service for HipporaMem.

Serves POST /rerank {"query": "...", "candidates": ["..."]} ->
{"scores": [float, ...]} using a sentence-transformers CrossEncoder
(default BAAI/bge-reranker-v2-m3).

Usage:
  python3 scripts/reranker_service.py --port 8765
"""

import argparse
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

_model = None
_model_name = "BAAI/bge-reranker-v2-m3"


def _load(name: str):
    from sentence_transformers import CrossEncoder

    return CrossEncoder(name, max_length=512)


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):  # quieter logging
        return

    def do_GET(self):
        if self.path == "/health":
            self._send(200, {"status": "ok", "model": _model_name})
            return
        self._send(404, {"error": "not found"})

    def do_POST(self):
        if self.path != "/rerank":
            self._send(404, {"error": "not found"})
            return
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length)
        try:
            payload = json.loads(raw)
            query = payload["query"]
            candidates = payload["candidates"]
            if not isinstance(candidates, list):
                raise ValueError("candidates must be a list")
        except Exception as exc:  # noqa: BLE001
            self._send(400, {"error": str(exc)})
            return
        if not candidates:
            self._send(200, {"scores": []})
            return
        try:
            pairs = [(query, c) for c in candidates]
            scores = [float(s) for s in _model.predict(pairs)]
        except Exception as exc:  # noqa: BLE001
            self._send(500, {"error": str(exc)})
            return
        self._send(200, {"scores": scores})

    def _send(self, code, body):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def main():
    global _model, _model_name
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8765)
    parser.add_argument("--model", default="BAAI/bge-reranker-v2-m3")
    args = parser.parse_args()
    _model_name = args.model
    _model = _load(args.model)
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"reranker service on {args.host}:{args.port} model={args.model}")
    server.serve_forever()


if __name__ == "__main__":
    main()
