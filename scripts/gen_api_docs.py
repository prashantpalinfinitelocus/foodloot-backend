#!/usr/bin/env python3
"""Turn docs/swagger/swagger.json into docs/api-reference.md and a Postman collection.

Run via `make swagger`. Both outputs are generated: edit the handler annotations, never the outputs.
"""
import json
import pathlib
import uuid

ROOT = pathlib.Path(__file__).resolve().parent.parent
SPEC = json.loads((ROOT / "docs/swagger/swagger.json").read_text())
BASE = SPEC.get("basePath", "")
DEFS = SPEC.get("definitions", {})
METHODS = ["get", "post", "put", "patch", "delete"]


def ref_name(schema):
    ref = (schema or {}).get("$ref", "")
    return ref.rsplit("/", 1)[-1] if ref else ""


def resolve(schema, depth=0):
    """Expand a schema into a plain example value."""
    if not schema or depth > 4:
        return None
    if "$ref" in schema:
        return resolve(DEFS.get(ref_name(schema), {}), depth + 1)
    if "allOf" in schema:
        merged = {}
        for part in schema["allOf"]:
            v = resolve(part, depth + 1)
            if isinstance(v, dict):
                merged.update(v)
        for k, v in (schema.get("properties") or {}).items():
            merged[k] = resolve(v, depth + 1)
        return merged
    t = schema.get("type")
    if "example" in schema:
        return schema["example"]
    if t == "object" or "properties" in schema:
        return {k: resolve(v, depth + 1) for k, v in (schema.get("properties") or {}).items()}
    if t == "array":
        return [resolve(schema.get("items"), depth + 1)]
    return {"string": "string", "integer": 0, "number": 0, "boolean": False}.get(t)


def fields(schema):
    """Flatten an object schema into (name, type, required, description) rows."""
    if "$ref" in schema:
        schema = DEFS.get(ref_name(schema), {})
    required = set(schema.get("required", []))
    rows = []
    for name, p in (schema.get("properties") or {}).items():
        t = p.get("type") or ref_name(p) or "object"
        if t == "array":
            t = "array of " + (p.get("items", {}).get("type") or ref_name(p.get("items", {})) or "object")
        if p.get("enum"):
            t += " (" + " | ".join(map(str, p["enum"])) + ")"
        rows.append((name, t, "yes" if name in required else "", p.get("description", "")))
    return rows


def operations():
    for path, item in SPEC["paths"].items():
        for m in METHODS:
            op = item.get(m)
            if op:
                yield m.upper(), path, op


def tag_of(op):
    return (op.get("tags") or ["Other"])[0]


def body_param(op):
    for p in op.get("parameters", []):
        if p.get("in") == "body":
            return p
    return None


def md():
    out = [
        f"# {SPEC['info']['title']} reference",
        "",
        f"Version {SPEC['info']['version']}. Generated from the Swagger spec by `scripts/gen_api_docs.py`; do not edit by hand.",
        "",
        f"Base path: `{BASE}`. Every response is `{{\"success\": bool, \"data\": ..., \"error\": {{\"code\", \"message\"}}}}`. Branch on `error.code`.",
        "Authentication: send `Authorization: Bearer <token>`. User tokens come from `/auth/otp/verify`, admin tokens from `/admin/auth/login`.",
        "",
    ]
    by_tag = {}
    for m, path, op in operations():
        by_tag.setdefault(tag_of(op), []).append((m, path, op))

    out += ["## Contents", ""]
    for tag, ops in by_tag.items():
        out.append(f"- **{tag}**: {len(ops)} endpoint{'s' if len(ops) != 1 else ''}")
    out += ["", f"Total: {sum(len(v) for v in by_tag.values())} endpoints.", ""]

    for tag, ops in by_tag.items():
        out += [f"## {tag}", "", "| Method | Path | Auth | Summary |", "|---|---|---|---|"]
        for m, path, op in ops:
            auth = "Bearer" if op.get("security") else "none"
            out.append(f"| {m} | `{BASE}{path}` | {auth} | {op.get('summary', '')} |")
        out.append("")
        for m, path, op in ops:
            out += [f"### {m} `{path}`", "", f"**{op.get('summary', '')}**", ""]
            if op.get("description"):
                out += [op["description"], ""]
            params = [p for p in op.get("parameters", []) if p.get("in") != "body"]
            if params:
                out += ["| Parameter | In | Type | Required | Description |", "|---|---|---|---|---|"]
                for p in params:
                    t = p.get("type", "string")
                    if p.get("enum"):
                        t += " (" + " | ".join(map(str, p["enum"])) + ")"
                    out.append(f"| `{p['name']}` | {p['in']} | {t} | {'yes' if p.get('required') else ''} | {p.get('description', '')} |")
                out.append("")
            body = body_param(op)
            if body:
                rows = fields(body["schema"])
                out += [f"Request body (`{ref_name(body['schema'])}`):", "", "| Field | Type | Required | Notes |", "|---|---|---|---|"]
                for name, t, req, desc in rows:
                    out.append(f"| `{name}` | {t} | {req} | {desc} |")
                out += ["", "```json", json.dumps(resolve(body["schema"]), indent=2), "```", ""]
            out += ["| Status | Meaning |", "|---|---|"]
            for code, r in sorted(op.get("responses", {}).items()):
                out.append(f"| {code} | {r.get('description', '')} |")
            out.append("")
    (ROOT / "docs/api-reference.md").write_text("\n".join(out))


def postman():
    def request(m, path, op):
        url_path = [seg for seg in (BASE + path).strip("/").split("/") if seg]
        url_path = [(":" + s[1:-1]) if s.startswith("{") else s for s in url_path]
        query = [
            {"key": p["name"], "value": "", "disabled": True, "description": p.get("description", "")}
            for p in op.get("parameters", []) if p.get("in") == "query"
        ]
        headers = []
        for p in op.get("parameters", []):
            if p.get("in") == "header":
                headers.append({"key": p["name"], "value": "{{$guid}}" if p["name"] == "Idempotency-Key" else ""})
        variables = [
            {"key": p["name"], "value": "", "description": p.get("description", "")}
            for p in op.get("parameters", []) if p.get("in") == "path"
        ]
        req = {
            "method": m,
            "header": headers,
            "url": {"raw": "{{baseUrl}}/" + "/".join(url_path), "host": ["{{baseUrl}}"], "path": url_path, "query": query, "variable": variables},
            "description": (op.get("summary", "") + "\n\n" + op.get("description", "")).strip(),
        }
        body = body_param(op)
        if body:
            req["header"].append({"key": "Content-Type", "value": "application/json"})
            req["body"] = {"mode": "raw", "raw": json.dumps(resolve(body["schema"]), indent=2), "options": {"raw": {"language": "json"}}}
        elif "multipart/form-data" in op.get("consumes", []):
            req["body"] = {"mode": "formdata", "formdata": [
                {"key": p["name"], "type": "file" if p.get("type") == "file" else "text", "value": ""}
                for p in op.get("parameters", []) if p.get("in") == "formData"]}
        if op.get("security"):
            token = "{{adminToken}}" if path.startswith("/admin") else "{{userToken}}"
            req["auth"] = {"type": "bearer", "bearer": [{"key": "token", "value": token, "type": "string"}]}
        else:
            req["auth"] = {"type": "noauth"}
        item = {"name": op.get("summary") or f"{m} {path}", "request": req}
        script = login_script(path)
        if script:
            item["event"] = [{"listen": "test", "script": {"type": "text/javascript", "exec": script}}]
        return item

    def login_script(path):
        if path == "/auth/otp/verify":
            return ["const d = pm.response.json().data;", "if (d) { pm.collectionVariables.set('userToken', d.access_token); pm.collectionVariables.set('refreshToken', d.refresh_token); }"]
        if path == "/auth/refresh":
            return ["const d = pm.response.json().data;", "if (d) { pm.collectionVariables.set('userToken', d.access_token); pm.collectionVariables.set('refreshToken', d.refresh_token); }"]
        if path == "/admin/auth/login":
            return ["const d = pm.response.json().data;", "if (d) { pm.collectionVariables.set('adminToken', d.access_token); }"]
        return None

    folders = {}
    for m, path, op in operations():
        folders.setdefault(tag_of(op), []).append(request(m, path, op))
    collection = {
        "info": {
            "_postman_id": str(uuid.uuid5(uuid.NAMESPACE_URL, "food-loot-be")),
            "name": SPEC["info"]["title"],
            "description": SPEC["info"].get("description", ""),
            "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
        },
        "item": [{"name": tag, "item": items} for tag, items in folders.items()],
        "variable": [
            {"key": "baseUrl", "value": "http://localhost:8080"},
            {"key": "userToken", "value": ""},
            {"key": "refreshToken", "value": ""},
            {"key": "adminToken", "value": ""},
        ],
    }
    out = ROOT / "docs/postman"
    out.mkdir(parents=True, exist_ok=True)
    (out / "food-loot.postman_collection.json").write_text(json.dumps(collection, indent=2))


if __name__ == "__main__":
    md()
    postman()
    print(f"wrote docs/api-reference.md and docs/postman/ ({sum(1 for _ in operations())} endpoints)")
