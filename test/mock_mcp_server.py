#!/usr/bin/env python3
"""Minimal MCP filesystem server mock for integration tests."""
import json
import os
import sys


def respond(req_id, result):
    msg = {"jsonrpc": "2.0", "id": req_id, "result": result}
    print(json.dumps(msg), flush=True)


def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        req = json.loads(line)
        method = req.get("method")
        req_id = req.get("id")

        if method == "initialize":
            respond(
                req_id,
                {
                    "protocolVersion": "2024-11-05",
                    "serverInfo": {"name": "mock-filesystem", "version": "1.0.0"},
                },
            )
        elif method == "tools/list":
            respond(
                req_id,
                {
                    "tools": [
                        {
                            "name": "list_files",
                            "description": "List files in a directory",
                            "inputSchema": {
                                "type": "object",
                                "properties": {
                                    "path": {"type": "string", "description": "Directory path"}
                                },
                                "required": ["path"],
                            },
                        }
                    ]
                },
            )
        elif method == "tools/call":
            params = req.get("params", {})
            tool_name = params.get("name")
            args = params.get("arguments", {})
            if tool_name == "list_files":
                path = args.get("path", ".")
                try:
                    entries = os.listdir(path)
                    text = "\n".join(sorted(entries)) if entries else "(empty)"
                except Exception as e:
                    text = str(e)
                respond(req_id, {"content": [{"type": "text", "text": text}]})


if __name__ == "__main__":
    main()
