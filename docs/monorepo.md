# monorepo

**Status:** built (files moved, module path changed, builds, vet and tests pass; the release workflow is updated but not yet run on a real tag). The repo is a monorepo for two products: **sentient** (Swift app, for everyone) and **sentient pro** (this Go product: one user, kernel-level capture). **Sentient enterprise** is reserved for a later product that collates across many users for a large company; it is not in the repo yet. The whole repo is open source, so anyone can build either from source. See [lite.md](lite.md) for the Swift app.

## layout

```
sentient/
  apps/
    sentient/          the Swift app (not created yet; mirrors nosaka's apps/ios)
    pro-mac/           the Endpoint Security Xcode project (was apps/mac)
  pro/                 the Go product: cmd, internal, web, deploy, testdata, tools,
                       go.mod, go.sum, Makefile, .goreleaser.yaml, buf*.yaml
  docs/  site/         shared (docs paths such as internal/... are relative to pro/)
  .github/             workflow paths point into pro/
  LICENSE, README.md, CLAUDE.md   at the top
```

`packages/` was left out on purpose: it is a JS-workspace convention, and Go has no such folder. `tools/` moved into `pro/tools/`: `tools/dev/es-replay` is Go code that imports pro's internal packages, so it has to live inside the module.

## decisions

* **Go module path** is `github.com/nosaka4i/sentient/pro` (matches the folder). Imports in 131 Go files, the ldflags in the Makefile and `.goreleaser.yaml`, `go_package` in the proto, `buf.gen.yaml` and the regenerated protobuf code were updated.
* **Release tags stay plain `v*`** for sentient pro. No GoReleaser Pro (its monorepo support is paid) and no workflow workaround: the workflow runs tests from `pro/` and goreleaser from the repository root with `-f pro/.goreleaser.yaml` (builds use `dir: pro`). The Swift app is versioned in Xcode and shipped through the App Store, so it needs no release tag; if one is wanted to mark a submission, use a prefix like `app/v1.0.0`, which triggers nothing. v0.1.0 and v0.0.3 stay as history on the old layout.
* **Build from source:** `git clone`, then `make` from `pro/`. `go install ...@latest` resolves to the latest commit, not a numbered release (tags are not prefixed); cloning is the documented route.
* **Open source and the Xcode projects:** no signing team ID, provisioning profile or personal bundle ID committed. Signing settings live in a local, gitignored file.
* **Dev scratch stays at the top:** `.claudetmp/` and `logs/` are at the repo root; `pro/tools/dev/sentient.sh` keeps the binaries in `pro/bin/` and the scratch data and logs at the top.
* **Naming:** sentient (the app), sentient pro (this Go product), sentient enterprise (reserved, multi-user). The folder `pro/` and the module path follow the product name. The Go binaries are still `sen` and `sentientd`.

## open: how sentient enterprise relates to pro

Too early to tell; nothing is decided. Two shapes: enterprise as a layer on top of many pros, or enterprise sharing certain code with pro. The user's leaning on efficiency: each computer processes its own data and pushes the results to a central server, which points at the first shape (each machine runs pro; the server collects). Related backlog: `f8cabac` (a central server over many users). One practical note for later: Go's `internal/` rule means code under `pro/internal` cannot be imported from a different module, so sharing code would mean moving it to a shared module (or putting enterprise in the same module). Decide when enterprise is designed. Agreed approach if sharing is needed: pull the common packages out of `pro/internal` into their own module in a new top-level folder of the monorepo, and have pro and enterprise import it (mostly an import-path rename, like the move to `pro/`).

## open: license and charging a fee

The earlier decision was that the whole repo is open source. Concern raised: open sourcing sentient pro might prevent charging a fee later. Facts to decide with: the repo is MIT and v0.0.3 and v0.1.0 are already public (those stay MIT); the owner can relicense future versions only while there are no outside contributors without a CLA, so decide before taking pull requests. Ways to charge while open: paid App Store build and prebuilt signed binaries, open core (enterprise closed), support or hosting, or a source-available license such as BSL. Not decided; not legal advice.

## not yet done

* the first real tag on the new layout. The local snapshot `goreleaser release --snapshot --clean -f pro/.goreleaser.yaml` from the repo root succeeded (about 7 minutes at one job on this box) and the archives hold `sen`, `sentientd`, `sentientd.service`, `README.md` and `LICENSE`; the GitHub workflow itself has not run on the new layout.
* the README layout section and the site's build instructions, which still describe the old layout
* docs that mention `internal/...` paths (they are relative to `pro/` now)
