# License

The repository uses a dual-license open-core model separating the free open-source control engine from isolated commercial enterprise extensions.

## Free Open-Source Core

Core runtime orchestration, single-server operations, standard authentication, passkeys, two-factor authentication, basic OAuth, default organization roles, built-in audit logging, backups, migrations, reverse proxy management, host firewall protection, and update tooling remain free under the open-source core license with zero license key required.

## Commercial Enterprise Capabilities

Isolated enterprise capabilities require an active cryptographically signed commercial license key in production:

- **Enterprise Single Sign-On and Directory Sync**: Enterprise identity policies, directory provisioning, and strict domain bindings.
- **Granular Custom Roles**: Fine-grained custom project, environment, and action permission policies beyond default roles.
- **Multi-Node Cluster Orchestration**: Attaching remote worker nodes beyond the local host and enforcing licensed node limits.
- **Compliance Exports and Event Drains**: Structured long-term compliance audit exports and external event drain integration.
- **White-Label Branding**: Custom panel identity, login branding, and transactional email branding.
- **Organization Quotas and Approval Gates**: Hard per-organization compute, memory, storage, and service quotas plus production approval workflows.

## Offline Verification and Non-Destructive Behavior

Only the public verification key is embedded in the engine; signing keys stay strictly outside the repository. Activated license keys are encrypted at rest with domain-bound associated data and never returned in read responses.

- **Missing Key**: Operates cleanly in Community mode with every core capability unrestricted.
- **Tampered or Forged Key**: Rejected immediately without altering running workloads, emitting an immutable security audit entry and alert event.
- **Expired Key**: Enters a configurable grace period (default 14 days) with full entitlement and warning banners; after grace expires, only enterprise capabilities lock gracefully while all core workloads, databases, and backups remain live.
- **Optional Revocation Check**: Non-blocking and fails open when unreachable so transient network outages never interrupt paying deployments.
