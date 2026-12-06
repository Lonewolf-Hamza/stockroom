# Stockroom

Inventory software for any business: shops, warehouses, workshops, clinics, offices.
It replaces the Excel sheets people use to track stock today.

One small program runs on **Mac, Windows and Linux**. Start it on one computer and everyone
on the same network uses it from their browser, on a computer, tablet or phone. It can also run on a server
(Docker) so people can reach it from anywhere.

## What it does

- **Items**: name, SKU, barcode, category, unit, cost, price, reorder level, and **custom fields** per category
  (size, colour, expiry date, serial number: whatever the business tracks).
- **Locations**: warehouses, shops, shelves, vans. Stock is tracked per location.
- **Stock in / out**: receive, take out, move between locations, and count. Works with USB barcode scanners.
- **Every change is recorded**: who did what, when, and who approved it.
- **Owner control**: the Owner account decides what each person can do. Every permission is
  **Yes**, **Needs approval** (the change waits for the Owner to approve) or **No**, and people can be
  limited to certain locations. Ready-made starting points: Viewer, Staff, Manager.
- **Excel import and export**: drop in an existing `.xlsx` or `.csv` and match the columns
  (common column names are matched automatically). Export items and history back to Excel at any time.
- **Low-stock warnings**, dashboard, stock value at cost (only for people allowed to see costs).
- **Backups**: one click downloads a complete copy.

## Download and run

Download the zip for your computer from the [Releases](../../releases) page, unzip it,
and read `START-HERE.txt`. In short: double-click the program, and your browser opens to create the Owner account.

| Computer | Download |
|---|---|
| Windows | `Stockroom-…-windows.zip` |
| Mac (M1/M2/M3/M4) | `Stockroom-…-mac-apple-silicon.zip` |
| Mac (Intel) | `Stockroom-…-mac-intel.zip` |
| Linux | `Stockroom-…-linux-x64.zip` or `…-linux-arm64.zip` (Raspberry Pi) |

The builds aren't code-signed yet, so Windows and macOS warn the first time. `START-HERE.txt` explains how to get past it.

## Run on a server

```sh
docker compose up -d
docker compose logs stockroom   # shows the one-time setup link for the Owner account
```

Data is kept in `./stockroom-data`. Put it behind HTTPS (e.g. Caddy or nginx) when it's reachable from the internet.

## For developers

Go 1.27, no other tools needed. The web app is plain JavaScript modules built into the program.

```sh
go test ./...                 # tests: permissions, approvals, stock rules, import
go run . --data ./devdata     # run locally
scripts/build.sh v0.1.0       # build all platforms into dist/
```

Pushing a tag like `v0.1.0` makes GitHub Actions build every platform and publish a Release.

```
main.go                    start-up: data folder, port, opens the browser
internal/app/db.go         SQLite schema and migrations
internal/app/perms.go      permissions, levels and presets
internal/app/auth.go       sign-in, sessions, Owner setup, team management
internal/app/actions.go    changes to the inventory, and the approval queue
internal/app/items.go      items, locations, categories, dashboard, history, settings
internal/app/importexport.go  Excel/CSV import and Excel export
web/static/                the browser app
```
