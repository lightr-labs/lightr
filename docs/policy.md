# Documentation Policy

Documentation mirrors the top-level repository folders so control engine, frontend workspace, and standalone setup documentation stay isolated and unambiguous.

## Structure

- `policy`: Repository documentation policy.
- `engine`: Documentation for the backend control engine.
- `panel`: Status note for the decoupled frontend workspace.
- `setup`: Documentation for the standalone server installer and release packager.

## Rules

1. **Mirror Top-Level Folders**: Every top-level folder has a matching subfolder under docs. Never mix documentation from different components.
2. **Document Only What Exists**: Write strictly from implemented code, schemas, endpoints, and workflows. Unbuilt workspaces contain only a brief status note.
3. **Single-Word Lowercase Names**: Every folder and markdown document inside docs uses a single lowercase word.
4. **No Hardcoded Values**: Never include real domains, IP addresses, email addresses, credentials, tokens, or local machine paths.
5. **Same-Changeset Updates**: Whenever code, schema, relationships, APIs, security controls, or workflows change, update matching docs and changelog in the same change set.
