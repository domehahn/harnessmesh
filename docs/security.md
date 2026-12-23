# Security & Context Protection

HarnessMesh implements conservative data minimization and path filtering to ensure secrets, tokens, and private repositories are never accidentally transmitted between backends or logged.

## Automatic Secret Filtering

The context projector automatically filters out common secret file patterns:
- `.env`, `.env.*`
- `*.pem`, `*.key`, `*.p12`, `*.pfx`
- `id_rsa`, `id_rsa.*`, `id_ed25519`, `id_ed25519.*`
- `secrets/**`, `credentials/**`
- `terraform.tfstate`, `*.tfstate`, `*.tfstate.backup`
- `.git/**`, `.harnessmesh/**`

Any git diff hunk or status entry referencing these files is stripped prior to projection.

## Path Traversal & Symlink Escape Prevention

- **Path Traversal**: Any attempt to access files outside the repository root via `../` is rejected with `ContextRejectedError`.
- **Symlink Escapes**: Symlinks inside the repository pointing to files outside the repository root are detected using `filepath.EvalSymlinks` and rejected.

## Redaction in Logs and Status

- Prompts, raw tool arguments, and secret file contents are never written to unredacted log sinks.
- Agent environment variables matching `KEY`, `TOKEN`, `SECRET`, or `PASSWORD` are automatically masked as `<redacted>` in diagnostic outputs.

## Trust model

- By default, the HarnessMesh MCP server communicates over standard I/O (stdio) locally and no network ports are opened.
- The Streamable HTTP transport (`/mcp`) and the local VS Code bridge (`/api/v1/*`) are opt-in. When enabled, both bind to `127.0.0.1` by default; binding to `0.0.0.0` requires an explicit `--listen 0.0.0.0:<port>` (or equivalent config), which is a deliberate, auditable choice, never the default.
- Neither transport is ever served unauthenticated: `mcp serve --listen` refuses to start without a bearer token or OAuth introspection URL configured, and `bridge serve` refuses to start without a bearer token. See [docs/mcp.md](mcp.md) and [docs/chatgpt-integration.md](chatgpt-integration.md).
- A remote peer connecting over `/mcp` (e.g. ChatGPT) is authenticated the same way as any other caller and is still subject to every authorization check below - remote reachability is not a bypass of the local trust boundaries.

## Identity binding and scope authorization (bridge and MCP)

Every request is bound to exactly one authenticated participant, and every request field that names a participant or a scope is checked against that identity. Requirement E08-R037.

**Identity.** The VS Code bridge's participant is its configured `Caller`. A static bridge token is issued per bridge instance, so it maps to exactly one caller. The MCP server's participant is the authenticated subject when the request carries an API-key or OAuth identity, and its configured caller otherwise.

**Participant-naming fields are refused, never honored.** If any of these fields names a participant other than the authenticated one, the request is refused: the bridge answers `403`, and MCP returns a tool error containing `cannot spoof`.

| Transport | Fields |
| :--- | :--- |
| Bridge | `GET /api/v1/inbox?participant=`, `from` on `POST /api/v1/messages`, `author_participant` on `POST /api/v1/tasks`, `source_agent` on `POST /api/v1/artifacts`, `source_participant`/`source_agent` on `POST /api/v1/findings` |
| MCP | `from`/`caller`/`author`/`participant_id`/`source_participant`/`source_agent`/`challenger`/`resolving_agent`/`proposed_by`/`accepted_by` on every tool that accepts them, including `change.create`'s `author` |

The bridge's `?participant=` parameter is kept only for backward compatibility. It is accepted only when it equals the bridge's own caller. Omitting it is equivalent.

**Scope fields are authorized.** A request that names a space, session or task must pass all of these checks:

- **Space membership.** The caller must be a member of the space, either as a listed participant or as the space's writer. Inboxes and threads additionally hide messages from channels the caller may not read (`selected_participants` / `selected_capabilities` visibility).
- **Session participation.** For session-scoped findings and artifacts, the caller must be a participant (or the writer) of the session. Spaces and sessions share one ID namespace: the store mirrors spaces into the sessions table, and bridge clients often use a space ID as the session ID. So when the ID names a space, the space record is authoritative and the membership check is applied to it.
- **Tenant.** A space created under a tenant identity records it in `metadata.tenant`, and sessions record `tenant_id`. A request that carries a tenant identity sees only resources of that tenant. A request without one sees only untagged resources. For the bridge, a tenant identity comes from OAuth introspection (`tenant`/`org_id`); a static bridge token carries none. The check fails closed in both directions.
- **Project.** The project or workspace of a space (`workspace_id`) has no per-caller binding of its own in HarnessMesh. Project isolation for spaces is enforced through space membership and tenant. The MCP `HARNESSMESH_MCP_PROJECTS` allowlist continues to govern knowledge, memory and bead `project_id`s, which are a separate concept.

**Bridge endpoints.**

| Endpoint | Rule |
| :--- | :--- |
| `GET /api/v1/workspaces` | Lists only spaces the caller may access |
| `GET /api/v1/workspaces/{id}`, `GET /api/v1/workspaces/{id}/status` | Refused with `403` (`404` if unknown) when the caller may not access the space |
| `GET /api/v1/inbox`, `POST /api/v1/messages` | Require access to `space_id` |
| `GET /api/v1/tasks` | Requires access to `space_id` when given; results are filtered to changes in spaces or sessions the caller may access, or authored by it |
| `GET`/`PATCH /api/v1/tasks/{id}`, `POST /api/v1/tasks` | Apply the same check to the change's (or the requested) space and session |
| `/api/v1/findings`, `/api/v1/reviews`, `/api/v1/artifacts` | Require access to `session_id` |
| `GET /api/v1/events`, `/api/v1/events/ws` | Replay and live broadcast only events from spaces the connection may access. A WebSocket `space_id` filter the caller may not access is refused before the upgrade. Events without a space are not delivered |

**MCP tools.** `collaboration.inbox`, `thread`, `channels`, `status`, `publish`, `reply`, `subscribe`, `unsubscribe` and `decide` require access to the target space. `change.create` requires access to its `space_id`. `change.prepare`, `status`, `diff`, `verify`, `evidence`, `abort` and `commit_status` require access to the change's space.

A refusal never includes the protected content. Tests: `internal/bridge/authz_test.go` (including the two-bridge regression test `TestBridge_TwoBridgesInboxIsolation`), `internal/mcp/authz_test.go` and `internal/collaboration/access_test.go`.

## Action Firewall Decision Endpoint

`POST /api/v1/firewall/decisions` on the bridge exposes the action firewall (`assurance.EvaluateAction`) to an authenticated control plane, such as a capability broker that wants an additional, independent deny before it lets an agent's proposed tool call run. The endpoint only decides. It never executes the action, never creates an approval and never reads or writes collaboration state.

It sits behind the same middleware as every other `/api/v1/` route: bearer token or OAuth introspection, strict CORS, rate limit. An unconfigured bridge accepts no requests. When the token carries a tenant identity (OAuth), the request's `tenant` must equal it; otherwise the answer is `403`.

Request (a JSON object; unknown fields, trailing data, control characters and fields over 4096 bytes are refused; body at most 1 MiB):

| Field | Required | Meaning |
| :--- | :--- | :--- |
| `tenant`, `agent`, `tool`, `operation` | yes | Who acts (the caller's authoritative view, never model output) and what is proposed |
| `project`, `session_id`, `skill`, `target`, `path`, `network`, `data_class` | no | Matched by policy rules (`agent`, `tool`, `path`, `operation`, `network`) and bound into the action digest |
| `args` | no | The proposed arguments as a JSON object; analysed for sensitive references and instruction-override content |

Response (`200`): `decision` (`allow`, `deny` or `require_approval`), `allowed`, `requires_approval`, `reason`, `rule_id`, `risk_score`, `findings`, `action_digest`, `evaluated_at`, `evaluated_for` (the bridge caller) and `executed` (always `false`). `rule_id` is the matching rule's `id`, or its position such as `deny[1]` when it has none. Built-in decisions use `builtin:risk-threshold` and `builtin:cross-tenant-data-flow`. `require_approval` is not an allow.

Every failure answers with a deny body (`decision: "deny"`, `allowed: false`): malformed input `400` (`request:malformed`), wrong method `405`, tenant mismatch `403` (`request:tenant-mismatch`), and a policy file that cannot be loaded `503` (`policy:unavailable`). Missing or wrong credentials get `401`. The policy is `HARNESSMESH_POLICY_FILE` (JSON or the YAML subset of `configs/assurance-policy.example.yaml`; rules may carry an `id`), re-read on each decision. Without one, only the built-in checks apply.

Tests: `internal/bridge/firewall_test.go`.

## Agent Sandbox Policies

Adapters may use `executil.SandboxPolicy` to restrict executable names and working directories. Production deployments should provide explicit command and path allowlists, deny secret directories, and run the harness process under a dedicated OS user or container.

## Remote MCP

Remote MCP supports bearer tokens, OAuth2 token introspection, rate limits, and native TLS certificates (or a reverse proxy / secure tunnel in front, for production - see [docs/chatgpt-integration.md](chatgpt-integration.md#production-deployment)). Expose it only behind network policy, rotate credentials, and monitor `/metrics` and the authenticated admin endpoints.

CORS on `/mcp` and on the VS Code bridge's `/api/v1/*` is a strict, explicit origin allowlist; neither ever sets `Access-Control-Allow-Origin: *`. An empty allowlist (the default) allows only requests with no `Origin` header at all (non-browser clients, e.g. ChatGPT's server-side MCP client or the VS Code extension host process).

## Credit isolation (ChatGPT bridge)

An `execution_mode: external` participant (the ChatGPT-browser role) can never resolve to a metered backend (the OpenAI API or the Codex CLI): this is enforced at config-load time (`internal/creditguard`, config validation rejects such a configuration outright). `harnessmesh_metered_backend_calls_total{backend=...}` on `/metrics` exposes the same process-global counters an automated end-to-end test asserts stay at zero across a full ChatGPT-bridge workflow (see [docs/chatgpt-integration.md](chatgpt-integration.md#credit-isolation)). In a deployment that also runs a *legitimate*, separately-configured managed OpenAI/Codex executor in the same process, this metric will be nonzero for that executor's own traffic - it is not a per-participant signal, so use it as a coarse operational sanity check, not as proof that isolation holds for a specific request. The real guarantee is the config-load-time rejection plus the structural fact that external participants are never built into the invocable harness map.

## Credit isolation (Codex provider gateway)

Separately from the ChatGPT-bridge guarantee above, `internal/provider`'s zero-API-billing mode (the default) makes the `openai-api` and `codex` backend types unreachable from the Codex-compatible provider gateway: rejected at config-load time if referenced as `default_backend` or in `fallback.order`, and re-checked at request time regardless (`Registry.Resolve`/`FallbackChain`). There is no silent fallback from a failed local/Bedrock backend to a metered one. See [docs/codex-provider.md](codex-provider.md#production-billing-semantics).

The provider gateway is authenticated and rate/size/timeout-limited independently of the MCP/bridge tokens - a provider-gateway token grants no collaboration or admin capability, because none is reachable from that server at all.

## Single-writer invariant

At most one participant may be configured `writable: true` (rejected at config-validation time if violated). MeshCommit's `change.create` and the commit path additionally re-check, at runtime, that the acting participant is writable and managed (not `execution_mode: external`) - the invariant does not rely solely on which tools happen to be wired up in a given transport.

## Threat model summary

| Threat | Mitigation |
| :--- | :--- |
| Malicious repository content / prompt injection via file contents | Content from files, tool output, and other participants is transported as opaque payload data; it is never interpreted as HarnessMesh control input, and MCP tool schemas separate control fields (caller identity, IDs) from content fields. |
| Compromised VS Code extension or stolen bridge/MCP bearer token | Token grants only what the associated participant's config allows (authorization is participant-scoped, not just "authenticated"); rotate via reissuing the token and restarting the server. |
| Malicious/careless remote MCP caller (e.g. misconfigured ChatGPT connector) | Caller-identity spoofing is rejected on every mutating tool; single-writer and credit-isolation invariants are enforced independent of caller-supplied fields. |
| Cross-participant / cross-workspace / cross-tenant data leakage | Every request is bound to the authenticated participant; participant-naming fields that differ are refused (`403`). Space-, session- and task-scoped requests require membership and a matching tenant. Listings and event streams are filtered to what the caller may access. See "Identity binding and scope authorization" above. |
| Path traversal / symlink escape / secret exfiltration | See Path Traversal & Symlink Escape Prevention and Automatic Secret Filtering above; covered by tests under `internal/contextpack`. |
| Remote command execution / privilege escalation via ChatGPT | `execution_mode: external` participants are never built into the invocable harness map and are rejected by `Ask`/`Converse`/`change.create` at runtime - there is no code path from an external participant to `exec.Command`. |
| Replay / duplicate mutation from network retries | Idempotency-key support on mutating MCP tools and bridge REST endpoints. |
| Denial of service | Rate limiting, request body size caps, bounded WebSocket send queues (slow consumers are disconnected, not buffered without bound). |
| Confused deputy (a passive participant tricking a managed executor into acting) | Managed executors act on explicit, auditable task/change records, not on arbitrary inbound messages; MeshCommit's independent-review invariant additionally forbids self-review. |
| Codex extension silently billed against OpenAI/Codex quota via a misconfigured or compromised provider gateway | Zero-credit mode (default) makes `openai-api`/`codex` backend types unreachable, rejected at config-load and re-checked at request time; no silent fallback to a forbidden backend. |
| Provider-gateway backend `base_url` pointing back at the gateway itself (accidental infinite loop) | `NewRegistry` detects a backend host:port matching the gateway's own listen address (including `localhost`/`127.0.0.1` spellings) and refuses to start. |
