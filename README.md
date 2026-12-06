# Stockroom

Inventory software for any business: shops, warehouses, workshops, clinics, offices.
It replaces the Excel sheets people use to track stock today.

One small program runs on **Mac, Windows and Linux**. Start it on one computer and everyone
on the same network uses it from their browser, on a computer, tablet or phone. It can also run on a server
(Docker) so people can reach it from anywhere.

## What it does

- **Projects**: separate inventories (a department, a branch, a client) in one Stockroom. Each has its own
  logo, sites, items, team, invoices and history. Only the **Admin** creates projects and sees all of them.
- **Two kinds of things**:
  - **Equipment** is tracked one by one: asset ID, brand, model, serial, status (in stock, deployed, under repair…),
    condition (working, not working…), fault, who has it, purchase and warranty dates.
  - **Stock** is counted in quantities, with reorder warnings.
  Each category has its **own fields** (RAM and Processor for laptops, Ports and IP address for switches).
- **Sites and departments**: offices, warehouses, and the rooms or departments inside them.
- **Stock in / out**: receive, take out, move and count. Works with USB barcode scanners.
- **Faults & repairs**: report a fault, follow the repair, and the device's condition updates by itself.
- **Invoices & bills**: sales invoices take stock out; supplier bills bring it in and update the cost.
  Both print or save as a PDF with the project's logo.
- **Who can do and see what**, per project:
  - A **project manager** runs a project: full control, manages its team, approves changes.
  - **Members** get **Yes**, **Needs approval** (waits for a manager) or **No** for each action. They can be limited to certain
    sites, certain equipment types, have fields hidden (prices, serials, any custom field), or see **only the equipment assigned to them**.
- **Everything is logged**: who did what, when, and who approved it. The Admin sees one log across all projects.
- **Excel import**: drop in a whole workbook. Each sheet becomes a category with its own columns; title rows,
  summary sheets and empty placeholder rows are skipped. Re-importing updates instead of duplicating. Export back to Excel any time.
- **Backups**: one click downloads a complete copy.

## Download and run

Download the zip for your computer from the [Releases](../../releases) page, unzip it,
and read `START-HERE.txt`. In short: double-click the program, and your browser opens to create the Admin account.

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
docker compose logs stockroom   # shows the one-time setup link for the Admin account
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
internal/app/auth.go       sign-in, sessions, Admin setup, accounts
internal/app/projects.go   projects, logos, project teams, the activity log
internal/app/actions.go    changes to the inventory, and the approval queue
internal/app/items.go      items and assets, sites, categories, dashboard, history
internal/app/tickets.go    faults and repairs
internal/app/invoices.go   sales invoices, supplier bills, customers and suppliers
internal/app/importexport.go  Excel/CSV import and Excel export
web/static/                the browser app
```
