# Security Policy

## Reporting a Vulnerability

Please do not open a public GitHub issue for security vulnerabilities.

Instead, use the repository's private security advisory reporting feature (or contact the maintainers privately) with:

- A concise description of the issue and affected component.
- Steps to reproduce or a minimal proof of concept.
- Potential impact and any suggested remediation.

We aim to acknowledge reports promptly, validate the issue, and coordinate a fix before public disclosure.

## Hardening Defaults

- All secrets are encrypted at rest with AES-256-GCM using row-scoped AADs (`table:column:row_id`).
- API keys and deploy webhook tokens are stored strictly as SHA-256 digests.
- Passwords use PHC-formatted Argon2id hashes with per-user random salts.
- Outbound user-configured URLs are protected by a dial-time SSRF guard blocking loopback, private, and cloud metadata addresses by default.
- Docker socket bind mounts into user containers are rejected.
