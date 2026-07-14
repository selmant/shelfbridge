# Security policy

Please report suspected vulnerabilities using a GitHub issue. Include:

- a short description and impact;
- reproduction steps or a minimal proof of concept;
- the affected commit or version.

Keep exploit details to the minimum needed to reproduce the problem, and allow reasonable time for a fix before public disclosure. Never include API keys, passwords, session cookies, or private upstream URLs in an issue.

ShelfBridge is intended to run behind a trusted network boundary. Keep `API_KEY` secret, use HTTPS when exposing it outside a private network, and restrict access to `/metrics` at the network layer if it contains operational data.
