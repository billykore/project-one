#!/usr/bin/env python3
"""
Generate a Postman Collection v2.1 JSON from:
  - test/api/test-cases.md (markdown table of test cases)
  - api/swagger/swagger.yaml (endpoint definitions for auth/params context)

Usage:
  python3 scripts/generate-postman-collection.py [--input-md test/api/test-cases.md]
                                                 [--swagger api/swagger/swagger.yaml]
                                                 [--output test/api/postman-collection.json]
"""

import argparse
import csv
import io
import json
import re
import sys
from pathlib import Path

try:
    import yaml
except ImportError:
    print("Error: PyYAML is required. Install with: pip install pyyaml", file=sys.stderr)
    sys.exit(1)


# ---------------------------------------------------------------------------
# Markdown table parser
# ---------------------------------------------------------------------------

def parse_md_table(md_path: Path) -> list[dict]:
    """Parse the test case markdown table and return a list of test case dicts."""
    text = md_path.read_text()
    rows = []

    # Find the table section: lines that start with "| TC-"
    for line in text.splitlines():
        stripped = line.strip()
        if not stripped.startswith("| TC-"):
            continue

        # Split on | but handle backtick-delimited content carefully
        cells = _split_table_row(stripped)
        if len(cells) < 10:
            continue

        tc = {
            "id": cells[1].strip(),
            "endpoint": cells[2].strip(),
            "method": cells[3].strip().upper(),
            "scenario": cells[4].strip(),
            "type": cells[5].strip(),
            "precondition": cells[6].strip(),
            "request_raw": cells[7].strip(),
            "expected_status": cells[8].strip(),
            "expected_response": cells[9].strip(),
        }
        rows.append(tc)

    return rows


def _split_table_row(line: str) -> list[str]:
    """Split a markdown table row into cells."""
    # ponytail: csv.reader handles | splitting + backtick quoting, no custom state machine
    return next(csv.reader(io.StringIO(line), delimiter="|"))


# ---------------------------------------------------------------------------
# Swagger spec loader
# ---------------------------------------------------------------------------

def load_swagger(spec_path: Path) -> dict:
    """Load swagger spec and index endpoints by (method, path_pattern)."""
    with open(spec_path) as f:
        spec = yaml.safe_load(f)

    base_path = spec.get("basePath", "").rstrip("/")
    indexed = {}

    for path, methods in spec.get("paths", {}).items():
        for method, details in methods.items():
            method = method.upper()

            # Determine if this endpoint requires auth
            has_security = "security" in details

            # Collect path parameter names
            path_params = []
            body_params = []
            for p in details.get("parameters", []):
                if p.get("in") == "path":
                    path_params.append(p["name"])
                elif p.get("in") == "body":
                    body_params.append(p)

            # Collect responses for status code reference
            responses = {}
            for code, resp_data in details.get("responses", {}).items():
                responses[code] = resp_data

            indexed[(method, path)] = {
                "path": path,
                "method": method,
                "requires_auth": has_security,
                "path_params": path_params,
                "body_params": body_params,
                "responses": responses,
            }

    return indexed


# ---------------------------------------------------------------------------
# Request body/params parser
# ---------------------------------------------------------------------------

def _extract_json_body(raw: str) -> tuple[str | None, str]:
    """
    Extract JSON body and query string from the raw request column.
    Returns (body_json_string_or_None, query_string).
    """
    # ponytail: simple regex for backtick-wrapped content; markdown cells never
    # contain a bare backtick inside a body/query snippet
    body = None
    for prefix in ("Body: `", "Body:`"):
        m = re.search(re.escape(prefix) + r"([^`]+)`", raw)
        if m:
            body = m.group(1).strip()
            break
    if body is None:
        m = re.search(r"`(\{[^`]+\})`", raw)
        if m:
            body = m.group(1)

    # ---- Parse "Query:" pattern ----
    query = ""
    query_match = re.search(r"Query:\s*`([^`]+)`", raw)
    if query_match:
        query = query_match.group(1).strip()
        if query.startswith("?"):
            query = query[1:]

    return body, query


def _parse_request_params(tc: dict, swagger_entry: dict | None) -> dict:
    """
    Parse the raw request column into actionable request parts.
    Returns dict with keys: body, query_params, path_values, headers, url_path
    """
    raw = tc["request_raw"]
    method = tc["method"]
    endpoint = tc["endpoint"]

    result = {
        "body": None,
        "query_params": "",
        "path_values": {},
        "headers": [],
        "url_path": endpoint,  # defaults
    }

    # ---- Determine if this test has auth ----
    # ponytail: trust swagger for auth, only override is precondition=="none"
    precondition = tc["precondition"].lower()
    is_auth_required = precondition != "none"
    if swagger_entry and not swagger_entry["requires_auth"]:
        is_auth_required = False

    # Security cases intentionally exercise unauthenticated access. An
    # explicit Authorization header is also sent as a normal header so an
    # invalid or malformed token does not get combined with bearer auth.
    if tc["type"].strip().lower() == "security" and precondition == "none":
        is_auth_required = False
    if re.search(r"Header:\s*`Authorization\s*:", raw, re.IGNORECASE):
        is_auth_required = False

    result["requires_auth"] = is_auth_required

    # ---- Handle "No body" and "No query params" ----
    if raw.lower() in ("no body", "no query params", ""):
        return result

    # ---- Special case: Header injection for auth variations ----
    header_match = re.search(r"Header:\s*`([^`]+)`", raw)
    if header_match:
        header_spec = header_match.group(1).strip()
        if ":" in header_spec:
            key, value = header_spec.split(":", 1)
            result["headers"].append({"key": key.strip(), "value": value.strip()})
        else:
            result["headers"].append({"key": "Authorization", "value": header_spec})

    # ---- Parse path params ----
    # Pattern: Path: `id=X`, Path: `username=Y`
    path_matches = re.findall(r"Path:\s*`([^`]+)`", raw)
    for pm in path_matches:
        # Could be "id=1" or "id={placeholder}" or "username=johndoe"
        parts = pm.split(",")
        for part in parts:
            part = part.strip()
            if "=" in part:
                k, v = part.split("=", 1)
                k = k.strip()
                v = v.strip()
                result["path_values"][k] = v

    # ---- Multipart file upload ----
    # Pattern: Form: `file=@fixtures/images/plain.png` (path relative to test/api)
    form_match = re.search(r"Form:\s*`([A-Za-z0-9_-]+)=@([^`]+)`", raw)
    if form_match:
        result["form_file"] = (form_match.group(1), form_match.group(2).strip())

    # ---- Parse body and query ----
    body, query = _extract_json_body(raw)
    if body:
        result["body"] = body
    if query:
        result["query_params"] = query

    # ---- Build url_path by substituting path params ----
    url_path = endpoint
    for k, v in result["path_values"].items():
        placeholder = "{" + k + "}"
        if placeholder in url_path:
            url_path = url_path.replace(placeholder, v)
        else:
            # Append as query param if not a path param
            pass

    result["url_path"] = url_path

    return result


# ---------------------------------------------------------------------------
# Status code parsing
# ---------------------------------------------------------------------------

def _parse_expected_status(raw: str) -> int | str | list[int]:
    """Parse expected status: '200', '201', '400 or 404', etc."""
    raw = raw.strip()
    # Try simple integer
    try:
        return int(raw)
    except ValueError:
        pass
    # Multi-status: "200 or 401"
    if " or " in raw:
        return [int(s.strip()) for s in raw.split(" or ")]
    return raw


# ---------------------------------------------------------------------------
# Test script generation
# ---------------------------------------------------------------------------

def _generate_test_script(tc: dict, status, expected_response: str, body_str: str | None) -> str:
    """Generate a Postman pm.test() JavaScript string."""
    parts = []

    # Status check
    if isinstance(status, list):
        codes = ", ".join(str(s) for s in status)
        parts.append(
            f'pm.test("Status code is one of [{codes}]", function () {{'
            f"\n    pm.expect(pm.response.code).to.be.oneOf({json.dumps(status)});"
            f"\n}});"
        )
    else:
        parts.append(
            f'pm.test("Status code is {status}", function () {{'
            f"\n    pm.response.to.have.status({status});"
            f"\n}});"
        )

    # Response time
    parts.append(
        'pm.test("Response time is less than 1000ms", function () {'
        "\n    pm.expect(pm.response.responseTime).to.be.below(1000);"
        "\n});"
    )

    # ---- Response schema / field validation ----
    resp = expected_response.strip()

    # Detect ProblemDetail pattern
    is_problem_detail = (
        '"type"' in resp
        and '"title"' in resp
        and '"status"' in resp
        and '"detail"' in resp
    )

    if is_problem_detail:
        parts.append(
            'pm.test("Response is ProblemDetail", function () {'
            "\n    const r = pm.response.json();"
            '\n    pm.expect(r).to.have.property("status");'
            '\n    pm.expect(r).to.have.property("title");'
            "\n});"
        )

    # Detect JSON schema pattern: `{"key":"type","key2":"type"}`
    json_schema_match = re.match(r"^`(\{.*\})`$", resp)
    if json_schema_match:
        schema_str = json_schema_match.group(1)
        try:
            schema = json.loads(schema_str)
        except json.JSONDecodeError:
            schema = None

        if schema and isinstance(schema, dict):
            parts.append(
                'pm.test("Response matches expected schema", function () {'
                "\n    const r = pm.response.json();"
            )
            for key, val in schema.items():
                if val == "absent":
                    # The key must be omitted, e.g. images on text-only posts.
                    parts.append(f'    pm.expect(r).to.not.have.property("{key}");')
                    continue
                js_type = _json_type_to_js(val)
                parts.append(f'    pm.expect(r).to.have.property("{key}");')
                if js_type:
                    parts.append(
                        f"    pm.expect(r.{key}).to.be.a"
                        f'("{js_type}");'
                    )
            parts.append("});")
            if schema.get("images") == "array":
                parts.append(POST_IMAGES_ASSERTIONS)

    # Image bytes served by GET /media/images/{id}/{variant}
    elif resp.lower() == "image bytes":
        parts.append(IMAGE_BYTES_ASSERTIONS)

    # 304 Not Modified / 204 No Content carry no body
    elif resp.lower() in ("not modified", "no content"):
        parts.append(
            'pm.test("Response has no body", function () {'
            '\n    pm.expect(pm.response.text()).to.equal("");'
            "\n});"
        )

    # Detect "Array of X objects" or "Array (may be empty)"
    elif resp.lower().startswith("array"):
        parts.append(
            'pm.test("Response is an array", function () {'
            "\n    pm.expect(pm.response.json()).to.be.an("
            '"array");'
            "\n});"
        )

    # Detect "Empty array `[]`"
    elif "empty array" in resp.lower() or resp == "`[]`":
        parts.append(
            'pm.test("Response is an array", function () {'
            "\n    const r = pm.response.json();"
            '\n    pm.expect(r).to.be.an("array");'
            "\n});"
        )

    # Detect JSON response with backtick-wrapped JSON like `{"message":"...","username":"..."}`
    elif resp.startswith("`{") and resp.endswith("}`"):
        inner = resp[1:-1]  # strip backticks
        try:
            example = json.loads(inner)
        except json.JSONDecodeError:
            example = None

        if example and isinstance(example, dict):
            parts.append(
                'pm.test("Response has expected fields", function () {'
                "\n    const r = pm.response.json();"
            )
            for key, val in example.items():
                parts.append(f'    pm.expect(r).to.have.property("{key}");')
                js_type = _json_type_to_js(val)
                if js_type:
                    parts.append(
                        f"    pm.expect(r.{key}).to.be.a"
                        f'("{js_type}");'
                    )
            parts.append("});")

    # Detect "PostResponse object with `...`" or "Object with keys: `...`"
    elif "object with" in resp.lower() and "`" in resp:
        key_match = re.search(r"`([a-z_,]+)`", resp, re.IGNORECASE)
        if key_match:
            keys = [k.strip() for k in key_match.group(1).split(",")]
            parts.append(
                'pm.test("Response has expected fields", function () {'
                "\n    const r = pm.response.json();"
            )
            for key in keys:
                parts.append(f'    pm.expect(r).to.have.property("{key}");')
            parts.append("});")

    # Detect SSE / stream responses by content type expectation
    elif "event-stream" in resp.lower():
        parts.append(
            'pm.test("Response is event-stream", function () {'
            "\n    pm.expect(pm.response.headers.get(\"Content-Type\") || \"\").to.include(\"text/event-stream\");"
            "\n});"
        )

    # Detect "(no schema, success)" or "(object)" or "JSON object"
    elif (
        "(no schema" in resp.lower()
        or resp in ("(object)", "`{}` (object)")
        or resp.lower().startswith("json object")
        or resp.lower() == "empty or success response"
    ):
        if status not in (400, 401, 403, 404, 500):
            if isinstance(status, int):
                code = status
            elif isinstance(status, list):
                code = status[0]
            else:
                code = 200
            if code == 201:
                parts.append(
                    'pm.test("Response received successfully", function () {'
                    f"\n    pm.expect(pm.response.code).to.equal(201);"
                    "\n});"
                )
            else:
                parts.append(
                    'pm.test("Response is valid object", function () {'
                    "\n    const r = pm.response.json();"
                    '\n    pm.expect(r).to.be.an("object");'
                    "\n});"
                )

    # ---- Token extraction for login ----
    tc_scenario_lower = tc["scenario"].lower()
    tc_type_lower = tc["type"].lower()
    is_contract_test = tc_type_lower == "contract"
    is_login_endpoint = tc["method"] == "POST" and "/auth/login" in tc["endpoint"]
    is_positive_or_edge = tc_type_lower in ("positive", "edge case")

    if is_login_endpoint and is_positive_or_edge and not is_contract_test and "200" in str(status):
        parts.append(
            "// Extract token from cookies set by the API\n"
            "const cookies = pm.cookies.toObject();\n"
            'if (cookies.access_token) {\n'
            '    pm.collectionVariables.set("token", cookies.access_token);\n'
            "}"
        )

    # ---- Post ID extraction for comment requests that chain off a created post ----
    is_create_post_endpoint = tc["method"] == "POST" and tc["endpoint"] == "/posts"
    if (
        is_create_post_endpoint
        and is_positive_or_edge
        and not is_contract_test
        and str(status) == "201"
    ):
        parts.append(
            "// Extract post id so later requests can chain off it\n"
            "const created = pm.response.json();\n"
            "if (created && created.id) {\n"
            '    pm.collectionVariables.set("post_id", created.id);\n'
            "}"
        )

    # ---- Upload id extraction: keep the latest two pending uploads ----
    if tc["method"] == "POST" and tc["endpoint"] == "/posts/images" and str(status) == "201":
        parts.append(
            "// Keep the two most recent uploads for later attach requests\n"
            "const upload = pm.response.json();\n"
            "if (upload && upload.upload_id) {\n"
            '    pm.collectionVariables.set("previous_upload_id", pm.collectionVariables.get("upload_id") || "");\n'
            '    pm.collectionVariables.set("upload_id", upload.upload_id);\n'
            "}"
        )

    # ---- Image id extraction from a post read that returns images ----
    if (
        tc["method"] == "GET"
        and tc["endpoint"] == "/posts/{id}"
        and str(status) == "200"
        and '"images":"array"' in resp.replace(" ", "")
    ):
        parts.append(
            "// Remember the post's image ids for the media and edit requests\n"
            "const read = pm.response.json();\n"
            "if (read && Array.isArray(read.images) && read.images.length > 0) {\n"
            '    pm.collectionVariables.set("image_id", read.images[0].id);\n'
            '    pm.collectionVariables.set("second_image_id", read.images.length > 1 ? read.images[1].id : "");\n'
            "}"
        )

    return "\n".join(parts)


# Structure and order of the images in a post response (FR-019, FR-023).
POST_IMAGES_ASSERTIONS = (
    'pm.test("Images are ordered and complete", function () {'
    "\n    const images = pm.response.json().images;"
    '\n    pm.expect(images).to.be.an("array").that.is.not.empty;'
    "\n    images.forEach(function (image, i) {"
    "\n        pm.expect(image.position).to.equal(i + 1);"
    '\n        pm.expect(image.id).to.be.a("string");'
    "\n        pm.expect(image.width).to.be.above(0);"
    "\n        pm.expect(image.height).to.be.above(0);"
    '\n        ["thumb", "display", "full"].forEach(function (variant) {'
    '\n            pm.expect(image.urls[variant]).to.equal("/media/images/" + image.id + "/" + variant);'
    "\n        });"
    "\n    });"
    "\n});"
)

# Image bytes and their cache/safety headers (FR-015, FR-017).
IMAGE_BYTES_ASSERTIONS = (
    'pm.test("Response is image bytes with safe cache headers", function () {'
    '\n    pm.expect(pm.response.headers.get("Content-Type")).to.match(/^image\\/(jpeg|png)$/);'
    '\n    pm.expect(pm.response.headers.get("Cache-Control")).to.equal("public, max-age=60");'
    '\n    pm.expect(pm.response.headers.get("X-Content-Type-Options")).to.equal("nosniff");'
    '\n    pm.expect(pm.response.headers.get("ETag")).to.be.a("string");'
    "\n    pm.expect(pm.response.responseSize).to.be.above(0);"
    "\n});"
)


def _json_type_to_js(val) -> str | None:
    """Map a JSON literal to a JavaScript typeof string."""
    if val == "...":
        return None  # placeholder, don't assert type
    if isinstance(val, bool):
        return "boolean"
    if isinstance(val, int):
        return "number"
    if isinstance(val, float):
        return "number"
    if isinstance(val, str):
        # Test-case tables use readable OpenAPI-style markers in addition to
        # concrete example values, e.g. "integer" and "boolean".
        type_markers = {
            "boolean": "boolean",
            "integer": "number",
            "number": "number",
            "object": "object",
            "array": "array",
            "string": "string",
        }
        if val in type_markers:
            return type_markers[val]
        return "string"
    if isinstance(val, list):
        return None  # could be array or object
    if isinstance(val, dict):
        return "object"
    return None


def type_label(tc: dict) -> str:
    return tc.get("type", "").strip()


# ---------------------------------------------------------------------------
# Postman collection builder
# ---------------------------------------------------------------------------

# Test-case id prefixes whose rows form one ordered, chained flow.
FLOW_FOLDERS = {"TC-IMG-": "post-images (ordered flow)"}


def build_collection(test_cases: list[dict], swagger_index: dict) -> dict:
    """Build the Postman Collection v2.1 JSON structure."""
    collection = {
        "info": {
            "name": "Project One API - Test Cases",
            "description": (
                "Postman collection auto-generated from "
                "test/api/test-cases.md and api/swagger/swagger.yaml"
            ),
            "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
        },
        "variable": [
            {"key": "base_url", "value": "http://localhost:8080"},
            {"key": "token", "value": ""},
            {"key": "test_email", "value": "geralt@gmail.com"},
            {"key": "test_password", "value": "p@ssw0Rd"},
            {"key": "post_id", "value": ""},
            {"key": "upload_id", "value": ""},
            {"key": "previous_upload_id", "value": ""},
            {"key": "image_id", "value": ""},
            {"key": "second_image_id", "value": ""},
            # Set per run (for example --env-var) for the cross-account check.
            {"key": "other_users_post_id", "value": ""},
        ],
        "item": [],
    }

    # Group by endpoint. Flow suites (see FLOW_FOLDERS) stay together in
    # table order because their requests chain collection variables.
    groups: dict[str, list[dict]] = {}
    for tc in test_cases:
        endpoint = tc["endpoint"]
        # Normalize endpoint for grouping: strip leading / and replace {placeholder} with {param}
        key = endpoint.lstrip("/")
        for prefix, folder in FLOW_FOLDERS.items():
            if tc["id"].startswith(prefix):
                key = folder
        if key not in groups:
            groups[key] = []
        groups[key].append(tc)

    for folder_name, cases in groups.items():
        folder = {"name": folder_name, "item": []}

        for tc in cases:
            method = tc["method"]
            endpoint = tc["endpoint"]
            status = _parse_expected_status(tc["expected_status"])

            # Find the operation-specific Swagger entry. A path may expose
            # multiple methods with different authentication requirements.
            swagger_key = _find_swagger_key(endpoint, method, swagger_index)
            swagger_entry = swagger_index.get(swagger_key)

            # Parse request params
            params = _parse_request_params(tc, swagger_entry)

            # Build URL
            url_path = params["url_path"]
            full_url = "{{base_url}}" + url_path
            if params["query_params"]:
                full_url += "?" + params["query_params"]

            # Parse URL path segments
            path_segments = url_path.strip("/").split("/")

            # Build request
            request = {
                "method": method,
                "header": [
                    {"key": "Content-Type", "value": "application/json"}
                ],
                "url": {
                    "raw": full_url,
                    "host": ["{{base_url}}"],
                    "path": path_segments,
                },
            }

            # Auth
            if params["requires_auth"]:
                request["auth"] = {
                    "type": "bearer",
                    "bearer": [
                        {
                            "key": "token",
                            "value": "{{token}}",
                            "type": "string",
                        }
                    ],
                }
            else:
                request["auth"] = {"type": "noauth"}

            # Extra headers (e.g., invalid token for security tests)
            if params["headers"]:
                request["header"].extend(params["headers"])

            # Body
            if params.get("form_file"):
                # Postman sets the multipart Content-Type and boundary itself.
                field, src = params["form_file"]
                request["header"] = [h for h in request["header"] if h["key"].lower() != "content-type"]
                request["body"] = {
                    "mode": "formdata",
                    "formdata": [{"key": field, "type": "file", "src": src}],
                }
            elif params["body"] is not None:
                request["body"] = {
                    "mode": "raw",
                    "raw": params["body"],
                }
            elif method in ("POST", "PUT", "PATCH") and params["body"] is None:
                # Some POST/PUT with path params only (e.g., follow) have no body
                pass

            # Build test script
            test_script = _generate_test_script(
                tc, status, tc["expected_response"], params["body"]
            )

            name = f"{tc['id']} - {tc['scenario']}"
            item = {
                "name": name,
                "request": request,
                "response": [],
                "event": [
                    {
                        "listen": "test",
                        "script": {
                            "exec": [test_script],
                            "type": "text/javascript",
                        },
                    }
                ],
            }

            folder["item"].append(item)

        collection["item"].append(folder)

    return collection


def _find_swagger_key(endpoint: str, method: str, swagger_index: dict) -> tuple | None:
    """
    Find the swagger key that matches the test case endpoint.
    Test case endpoints have {placeholder} but swagger paths have {param}.
    Both use {name} syntax so they should match directly,
    but we try exact match first, then fallback.
    """
    # Try the requested method first. This matters for paths such as
    # /posts/{id}, where GET is public but PUT and DELETE require auth.
    candidates = []
    for (candidate_method, path) in swagger_index:
        if candidate_method != method.upper():
            continue
        # Normalize both for comparison
        norm_ep = endpoint.rstrip("/")
        norm_path = path.rstrip("/")
        if norm_ep == norm_path:
            candidates.append((candidate_method, path))

    # Return the one matching a method in the candidates
    # (same endpoint can have GET/POST/PUT/DELETE)
    for (candidate_method, path) in candidates:
        return (candidate_method, path)

    # Fallback: try matching by base path ignoring path param values
    ep_parts = endpoint.strip("/").split("/")
    for (candidate_method, path) in swagger_index:
        if candidate_method != method.upper():
            continue
        sw_parts = path.strip("/").split("/")
        if len(ep_parts) != len(sw_parts):
            continue
        match = True
        for a, b in zip(ep_parts, sw_parts):
            if a == b:
                continue
            if a.startswith("{") and b.startswith("{"):
                continue
            match = False
            break
        if match:
            return (candidate_method, path)

    return None


# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------


def main():
    parser = argparse.ArgumentParser(
        description="Generate Postman Collection from test case markdown"
    )
    parser.add_argument(
        "--input-md",
        default="test/api/test-cases.md",
        help="Path to test cases markdown file",
    )
    parser.add_argument(
        "--swagger",
        default="api/swagger/swagger.yaml",
        help="Path to swagger spec YAML",
    )
    parser.add_argument(
        "--output",
        default="test/api/postman-collection.json",
        help="Output path for Postman collection JSON",
    )
    args = parser.parse_args()

    repo_root = Path(__file__).resolve().parent.parent
    md_path = repo_root / args.input_md
    swagger_path = repo_root / args.swagger
    out_path = repo_root / args.output

    # Validate inputs
    if not md_path.exists():
        print(f"Error: Test cases file not found: {md_path}", file=sys.stderr)
        sys.exit(1)
    if not swagger_path.exists():
        print(f"Error: Swagger spec not found: {swagger_path}", file=sys.stderr)
        sys.exit(1)

    # Parse
    print(f"Parsing test cases from: {md_path}")
    test_cases = parse_md_table(md_path)
    print(f"  Found {len(test_cases)} test cases")

    print(f"Loading swagger spec from: {swagger_path}")
    swagger_index = load_swagger(swagger_path)
    print(f"  Found {len(swagger_index)} endpoint definitions")

    # Build collection
    collection = build_collection(test_cases, swagger_index)

    total_requests = sum(
        len(folder["item"]) for folder in collection["item"]
    )
    print(f"Generated collection with {len(collection['item'])} folders, {total_requests} requests")

    # Write output
    out_path.parent.mkdir(parents=True, exist_ok=True)
    with open(out_path, "w") as f:
        json.dump(collection, f, indent=2)
    print(f"Written to: {out_path}")


if __name__ == "__main__":
    main()
