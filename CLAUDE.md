# wohin

Personal inventory (what you own and where it is): Go server with SQLite, a no-build web UI, P-touch labels and an MCP
endpoint with its own OAuth authorization server.

## Rules

1. **No personal data in the repository**: no real names, emails, hostnames, domains, addresses, network details or
   inventory contents of a real person. Examples and tests use made-up names, `example.com`, 192.0.2.x / 10.x.
   Deployment specifics (stack files, proxy setup, keys) live outside this repo.
2. Keep it generic: everything site-specific is configuration (`WOHIN_*` env).
3. Secrets: the proxy key is only compared in constant time; OAuth codes and tokens are stored as SHA-256 hashes only.
   Never log tokens, codes or the proxy key.
4. Identity comes from the reverse proxy's user header and is trusted **only** together with the proxy key. The open
   paths (`/mcp`, `/token`, `/register`, `/.well-known/`, `/u/`) never see a user – they authenticate with OAuth, or (`/u/<secret>`,
   upload links in `store/uploads.go` + `server/upload.go`) with a hashed single-entry secret that only adds photos.
5. UI: plain HTML/CSS/JS in `internal/server/web` (embedded), Stipple design system vendored unchanged
   (`stipple.css`, `stipple-bg.js`, v1.1.1 – update by copying `src/` from the Stipple repo), product styles in
   `app.css`. User text only via `textContent`, no inline scripts or `style=""` attributes (strict CSP).
   UI strings in German and English (`T` in `app.js`).
6. Keep Go dependencies minimal (today: `modernc.org/sqlite`, `golang.org/x/image`, `golang.org/x/text`, `rsc.io/qr`).
7. Push, tag and release only with the owner's OK (a standing OK for routine releases exists).

## Layout

- `cmd/wohin`: config from env, HTTP server, `healthcheck` / `version` subcommands.
- `internal/store`: SQLite schema + all data access. Entries (one tree: site → place → box → item; nesting rules in
  `allowedParents` – mirrored in `app.js` `PARENTS`), codes
  (`code_norm` unique; extra codes in `aliases`; uniqueness across both via `codeOwner`), photos (downscale + EXIF
  orientation, files in `photos/`), history, search (FTS5 trigram table `entries_fts` maintained by `refreshFTS`, plus
  a fuzzy fallback with trigram Dice + edit distance), suggestions, export, OAuth state + API tokens (`oauth.go`),
  ports (`ports.go`: standards with aliases + seed catalogue in `standards_seed*.go` – bump `standardsSeedVersion` on change, `TestSeedStandardsResolve` catches name/alias collisions – `NormalizeStandard`, sides plug/socket/neutral) and the
  chain search / what-fits (`connect.go`, BFS over items with ≥ 2 port slots, respects quantity), in use + loans
  (`loans.go`; columns `in_use*` added by migration, table `loans`; summaries carry status for every list).
  Uses + projects (`projects.go`): table `uses` (open/ended, project, quantity) is the truth for "in use"; the
  entry columns `in_use*` are a cache (`syncUseCache`); built-in project = `builtin=1` ("with me"), lending to "me"
  becomes a use of it. Accessories (`accessories.go`): `entries.goes_with` (main item) + `attached`; attached ones
  share the main item's parent and move along (`Move`), a lone move takes them out; uses/loans started together carry
  `with_use`/`with_loan` and end with the main one; attaching to a busy main item joins its use/loan (`JoinOpts`, default yes),
  leaving it (take-out, lone move) ends that; take-out with the link kept needs another place than the main item's; nested up to `maxAccessoryDepth` (5), no loops (`checkAccessoryPlace`),
  attached subtrees move along recursively (`moveAlong`), uses/loans chain via `with_use`/`with_loan`; FTS of an accessory includes all its main items' names. Types (`types.go`): items reference `types` (`type_id`, own `label`); shared fields + ports (`type_ports`) live on the
  type and are overlaid on read (`overlayType`); entries keep a mirror of name/category/unit for lists (`syncTypeItems`).
  The bag (`bag.go`): a built-in site that is itself a place (`entries.bag = 1`, created on first use, hidden from the
  sites list, `Locations` and `Suggest`); its direct children carry `bag_from`/`bag_since`, packing state is in `meta`
  (`bag_open`, `bag_project`). Plain `Move`/`MoveQuantity` into the bag are refused (use `BagAdd`); `moveTx` clears
  `bag_from`. Unpack/return go through `placeFromBag` (plain counted stock rejoins matching stock, the bag entry is deleted).
  Never run a query while another one's rows are open – one DB connection, it deadlocks.
- Loose stock ("many"): `entries.bulk` (added by `ensureBulk` right after `ensureLoans`, it is in `entryCols`/`summaryCols`),
  quantity NULL; refused by `startUse`, `lendTx`, `SetInUse`, `BagAdd`, `AdjustQuantity`, attaching (`errBulk`); `connect.go` treats
  it as always available. `merge.go` `MergeEntry` folds one item into another (photos, codes – the own code becomes an alias –,
  notes, pieces; deletes an emptied type).
- `internal/namer`: name from a photo – `Client` (server → worker, bearer token) and `Worker` (`wohin worker`: runs Claude
  Code headless, image as a stream-json content block, `--tools ""`, `--json-schema`; one request at a time). Server side
  `server/photoname.go`: shrinks the photo (`store.SmallJPEG`), sends all type names, accepts only type ids that exist.
  Image `wohin-worker` (`Dockerfile.worker`, Claude Code version pinned there).
- `internal/label`: label PNG (1-bit, 360 dpi pHYs, QR via `rsc.io/qr`, Go fonts) and `.lbx` (STORE zip of label.xml,
  prop.xml, 32-bit BMPs; 24 mm tape, PT-P700 band of 18 mm).
- `internal/server`: routes and auth (`server.go`), JSON API + labels (`api.go`), OAuth 2.1 AS (`oauth.go`),
  MCP JSON-RPC (`mcp.go`), web UI (`web/`).

## Checks before committing

`gofmt -l .` empty, `go vet ./...`, `go test -race ./...`, and click through the UI (home, entry, new/edit form with
suggestions, move dialog, labels, settings, an unknown `/c/<code>`) at phone width and desktop width, dark and light,
without console errors.

## Release

Annotated tag `vX.Y.Z` → GitHub Actions (`docker.yml`) builds `ghcr.io/yniverz/wohin:X.Y.Z` for amd64 + arm64.
