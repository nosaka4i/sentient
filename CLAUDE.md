# sentient

- **Monorepo.** `pro/` is the Go product (sentient pro; run `make`, `go test` and `go vet` from there), `apps/` holds the native Mac apps, `docs/` and `site/` are shared. See `docs/monorepo.md`.
- **Unit tests, ≥70% coverage.** All code ships with adequate unit tests; keep statement coverage at 70% or above per package (generated protobuf code excluded). Check with `go test -cover ./...` from `pro/`. The prompts page's script has its own tests: `make jstest` (node).
- **Mockups** follow the global rule: UI mockups in `.mocks/` (gitignored; pulled to the Mac with `mocks sentient`), CLI mockups in `docs/mocks/cli/<command>.md` (and shown in the session).
