#!/usr/bin/env python3
"""Prints the Chrome extension ID that a manifest's "key" gives (sha256 of the key, first 32 hex digits as a-p)."""
import base64, hashlib, json, sys

key = json.load(open(sys.argv[1]))["key"]
digest = hashlib.sha256(base64.b64decode(key)).hexdigest()[:32]
print("".join(chr(ord("a") + int(c, 16)) for c in digest))
