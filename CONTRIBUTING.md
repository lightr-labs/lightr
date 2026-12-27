# Contributing to lightr

Thank you for contributing to `lightr`.

## Architecture & Naming Rules

- **Strict monorepo boundaries**: Backend engine code lives under `install/` (`module install`, static Linux build with `CGO_ENABLED=0`, zero CGo dependencies). Frontend code is reserved under `ops/`.
- **Single-word lowercase naming**: Every folder and every non-test `.go` file inside `install/` must be a single lowercase English word (only `_test.go` suffixes are allowed).
- **Schema discipline**: Keep `PRAGMA foreign_keys = ON` with real relational constraints, 16-char lowercase hex IDs, 64-char hex bearer/webhook tokens stored as SHA-256 hashes, and AES-256-GCM encryption with row-scoped AADs (`table:column:row_id`).
- **Tests**: Place all Go tests strictly under `install/tests/`.
- **Zero hardcoded values**: Never commit real domains, IP addresses, emails, credentials, tokens, or local machine paths.

## Living Documentation

Whenever a schema, foreign-key relationship, HTTP endpoint, builder, security rule, CLI command, or workflow changes inside an app, update the matching single-word documentation files under `docs/<app>/` and append an entry to `docs/<app>/changelog.md` in the same change set.

## Verification Checklist

Run from `install/`:

```sh
CGO_ENABLED=0 go build -o /tmp/lightr ./cmd
go vet ./...
go test -v ./tests/...
bash -n scripts/install.sh && bash -n scripts/bundle.sh
```
