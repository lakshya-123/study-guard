#!/usr/bin/env python3
"""Pushes a folder to a branch through the GitHub REST API (git data: blobs, tree, commit, ref).

Used by the e2e workflow when `git push` to github.com can't connect from the runner.
Usage: GITHUB_TOKEN=... publish.py <owner/repo> <branch> <folder> <message>
The branch is replaced by one commit holding exactly the folder's files.
"""
import base64
import json
import os
import sys
import urllib.error
import urllib.request

API = os.environ.get("GITHUB_API_URL", "https://api.github.com")


def call(method, path, body=None):
    req = urllib.request.Request(API + path, method=method,
                                 data=None if body is None else json.dumps(body).encode())
    req.add_header("Authorization", "Bearer " + os.environ["GITHUB_TOKEN"])
    req.add_header("Accept", "application/vnd.github+json")
    req.add_header("X-GitHub-Api-Version", "2022-11-28")
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"null")


def main():
    repo, branch, folder, message = sys.argv[1:5]
    entries = []
    for root, _, files in os.walk(folder):
        for name in sorted(files):
            full = os.path.join(root, name)
            rel = os.path.relpath(full, folder).replace(os.sep, "/")
            with open(full, "rb") as f:
                data = f.read()
            st, blob = call("POST", f"/repos/{repo}/git/blobs",
                            {"content": base64.b64encode(data).decode(), "encoding": "base64"})
            if st != 201:
                sys.exit(f"blob {rel}: {st} {blob}")
            entries.append({"path": rel, "mode": "100644", "type": "blob", "sha": blob["sha"]})
    st, tree = call("POST", f"/repos/{repo}/git/trees", {"tree": entries})
    if st != 201:
        sys.exit(f"tree: {st} {tree}")
    st, commit = call("POST", f"/repos/{repo}/git/commits", {"message": message, "tree": tree["sha"], "parents": []})
    if st != 201:
        sys.exit(f"commit: {st} {commit}")
    st, ref = call("PATCH", f"/repos/{repo}/git/refs/heads/{branch}", {"sha": commit["sha"], "force": True})
    if st == 422 or st == 404:
        st, ref = call("POST", f"/repos/{repo}/git/refs", {"ref": f"refs/heads/{branch}", "sha": commit["sha"]})
    if st not in (200, 201):
        sys.exit(f"ref: {st} {ref}")
    print(f"pushed {len(entries)} files to {branch} as {commit['sha'][:7]}")


if __name__ == "__main__":
    main()
