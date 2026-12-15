# wohin

A personal inventory: everything you own and where it is. Search it from your phone, put new things away with
suggestions where they fit, print QR labels for boxes on a Brother P-touch – and ask Claude about it through MCP
("I need an adapter from A to C – what do I have?", "where does this go?").

- **One tree of places**: sites (homes, an office, a storage unit) → places (room, shelf, compartment, drawer) →
  boxes (containers that move together with their content) → items. Places go directly into sites, boxes into places
  or other boxes (a shelf compartment is a box in a box), items into places or boxes – nothing sits loose in a site, nothing goes into an item (a toolbox with
  content is a box). A site can be marked as itself one place (a car): boxes and items then go straight into it.
  Places and boxes carry a short description of what belongs there.
- **Items and types**: every item is an instance of a *type* ("Raspberry Pi 5") that holds what all of them share –
  name, category, tags, description, unit, free properties, ports. Each item has its own place, optional label
  ("home server"), quantity for counted things, code, notes, photos (downscaled and turned upright on the server),
  status and loans. "What is it?" searches existing types by name, description, properties and typos, or creates a
  new one. Every change is in the history.
- **Ports – how things fit together**: an item can have ports, each a standard (USB-C, HDMI, AA, E27, M4, PH2,
  GEKA, Canon RF …) plus a side – *plug* (goes into something: male connector, battery, bit, external thread),
  *socket* (takes something: female connector, battery compartment, screw head, internal thread) or *neutral*
  (genderless). Cables and adapters are items with two or more ports, so **Connect** finds chains from what you have
  to what you need ("USB-C socket → HDMI socket": adapter + HDMI cable), shortest first, preferring things at your
  site, never using an item more often than you own it. **What fits?** lists e.g. the batteries for a remote.
  Standards come with a small starting catalogue plus aliases ("USB Typ C" = "USB-C") and are learned as you type
  new ones; voltages, wattage etc. stay free properties.
- **In use, projects, lent out**: things *in use* (installed, running, used for something) stay at their place but
  show that they are taken – each use is a record with an optional **project**, quantity for counted things (4 of 8
  batteries), since, note. A project page answers "what did I use for this", now and before; finishing a project can
  free its things. One project is built in: **with me / on the go** – "Take along" puts something there without
  inventing a project name. Items and boxes can be **lent** to other people (holder, quantity, due date; overdue
  first); lending to "me" is the same as taking it along. Connect and What fits still show busy things, with a hint.
- **Built-in standards**: ~120 connectors, batteries, tool batteries, bulbs, threads, bits, lens mounts with aliases and a
  short (German) description shown while picking – incl. which end is which side where names confuse (IEC C13 = cable
  end = plug, C14 = device inlet = socket). New built-ins reach existing databases on start (`standardsSeedVersion`).
- **Moving some pieces**: part of a counted item (1 of 6 smart plugs) can go elsewhere – it joins a matching entry
  there (same type and label, counted, no accessories) or becomes a new one; only free pieces move, optionally marked in
  use right away; an emptied source is offered for deletion.
- **Accessories**: an item can belong to another item (a label printer's USB cable). Both stay separate items with
  their own codes and history. Attached, the accessory sits where its main item sits, is listed under it and moves
  with it; taken out (or moved on its own) it lives elsewhere but still shows on the main item with its location; put
  it back, detach it for good, or attach a different one. Taking out always names a new place (otherwise detach
  it). Attaching to an item that is in use or lent asks whether the accessory joins that use / loan (default yes). Taking along, using or lending the main item includes its
  attached accessories (switchable); ending that use or returning that loan ends theirs too. Accessories can have accessories (printer ←
  power supply ← IEC cable, up to 5 levels, no loops); the attached tree moves and comes along as a whole. A new item can be
  added as an accessory right away ("Belongs to" in the form, `goes_with` in MCP `add_entry`) – it lands where its
  main item is.
- **Search**: SQLite FTS5 with trigrams – `kabel` finds `Ladekabel`, `kabl` still finds it (typo tolerant), codes and
  extra codes match exactly.
- **Codes and labels**: boxes get an automatic code (`W-0042`) or the one you wrote on them (`12`, `K3`). Existing
  barcodes can be linked as extra codes. Labels are 1-bit PNGs (360 dpi, QR code + code + name) or P-touch Editor
  `.lbx` files with many labels on one strip of 24 mm tape. The QR code opens the box's page; an unknown code offers to
  create or assign it.
- **Phone first**: plain web app, camera upload, installable as a home-screen app (web app manifest, standalone
  window, icons; no zooming into fields, safe areas respected). No build step, no JavaScript framework.
  UI follows the [Stipple design system](https://github.com/yniverz/stipple-design-system) (vendored v1.1.1).
- **MCP** (Streamable HTTP) with an OAuth 2.1 authorization server (dynamic client registration, PKCE), so it can be
  added as a custom connector in claude.ai or to Claude Code. Tools: search, get, list contents, list locations,
  suggest a location, find a connection, what fits, list standards, add, update, move, adjust quantity, link codes,
  mark in use (with project), accessories (attach / take out), move some pieces, projects (list/get/create/update/finish), lend, return, list loans, search/get/update types, delete (empty entries only), photos, recent changes.

## Run

```sh
docker run -d -p 8080:8080 -v wohin-data:/data -e WOHIN_PUBLIC_URL=http://localhost:8080 ghcr.io/yniverz/wohin:0.1
```

or see [`compose.example.yml`](compose.example.yml). From source: `go run ./cmd/wohin` (Go 1.27), data in `./data`.

Without `WOHIN_USER_HEADER` wohin runs in **single-user mode without any sign-in** – only for local use. On a network,
put it behind an authenticating reverse proxy:

| Variable | Meaning |
|---|---|
| `WOHIN_PROXY_KEY` | every request (except `/healthz`) must carry header `X-Wohin-Key` with this value; set it in the proxy |
| `WOHIN_USER_HEADER` | header with the signed-in user's email (e.g. `X-Remote-User`); only trusted together with the key |
| `WOHIN_USERS` | optional comma-separated list of emails allowed to use wohin |
| `WOHIN_PUBLIC_URL` | external address (QR codes, OAuth issuer); default: taken from the request |
| `WOHIN_TITLE` | name shown in the UI (default `wohin`) |
| `WOHIN_CODE_PREFIX`, `WOHIN_CODE_DIGITS` | automatic codes (default `W-` and 4 → `W-0001`) |
| `WOHIN_DATA`, `WOHIN_LISTEN` | data directory (default `./data`, image `/data`) and listen address (default `:8080`) |

The proxy must let these paths through **without** its sign-in, because MCP clients call them from their own servers
(wohin authenticates them itself with OAuth): `/mcp`, `/token`, `/register`, `/.well-known/`. Also `/u/` for upload
links: the MCP tool `photo_upload_link` gives Claude a link (random secret, 24 h, up to 10 photos, one entry only) that
the user opens on the phone to add photos – a chat can see images but cannot pass them on. Optionally also
`/static/` (public files only: styles, scripts, icons, the web app manifest) – browsers fetch the manifest and
home-screen icons without cookies, so behind a sign-in "add to home screen" may get no icon. Everything else – the
UI, the API and the OAuth consent page `/authorize` – belongs behind the sign-in.

## Name from a photo (optional)

While adding an item, its first photo can suggest a name, its ports (known standards only) – and one of your existing types if it is the same kind of
thing. Nothing is filled in until you tap the suggestion. The model runs in a second container, `wohin worker`
(image `ghcr.io/yniverz/wohin-worker`: Claude Code in headless mode without tools), so wohin itself never holds the
model's credentials. The photo (downscaled to 1024 px) and the names of your types go to the model.

| Variable | Where | Meaning |
|---|---|---|
| `WOHIN_NAMER_URL`, `WOHIN_NAMER_TOKEN` | wohin | the worker's address (e.g. `http://wohin-worker:8090`) and a shared secret |
| `WOHIN_WORKER_TOKEN` | worker | the same shared secret |
| `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` | worker | credentials for Claude Code (`claude setup-token`) |
| `WOHIN_WORKER_MODEL` | worker | model (default `opus`) |

See `compose.example.yml`. Without `WOHIN_NAMER_URL` the feature is off.

## Claude / MCP

Connector URL: `https://<your wohin>/mcp`.

- **claude.ai**: Settings → Connectors → add custom connector → the URL. You sign in through your proxy and allow
  access on wohin's consent page. The connector then works in the Claude apps too.
- **Claude Code**: `claude mcp add --transport http wohin https://<your wohin>/mcp`, then `/mcp` to sign in.

**API tokens** for programs without a sign-in (e.g. a headless agent): Settings → API tokens, or
`POST /api/tokens` with `{"name": "…", "scope": "read" | "write", "expires_days": 0}` (same auth as the UI: proxy key,
signed-in user, header `X-Wohin: 1`). The response carries the token once (`wht_…`); send it as
`Authorization: Bearer <token>` to `/mcp`. Read-only tokens only see and may only call the read tools (search, get,
list, locations, suggestions, connections, what fits, standards, loans, projects, types, photos, recent changes). Tokens work only at `/mcp`, never for the UI or the API; they
can be revoked under Settings (`DELETE /api/tokens/<id>`).

Connected clients are listed (and can be disconnected) under Settings. Only hashes of tokens are stored; access tokens
live 1 hour, refresh tokens 30 days and rotate.

## Labels

Made for 24 mm TZe tape on a PT-P700-class printer (which prints 18 mm of it). PNG: insert it in P-touch Editor
(Insert → Picture) and scale it to the tape. `.lbx`: open it directly – the format is reverse-engineered
(see [bil-lbx](https://github.com/orochi235/bil-lbx)), so check the preview before printing. Collect several boxes on
the label list to print them on one strip.

## Backup

Everything is in the data directory: `wohin.db` (SQLite, WAL mode) and `photos/`. Settings → Backup exports the
inventory as JSON.

## License

[NCPUL](LICENSE.md) – free for non-commercial use.
