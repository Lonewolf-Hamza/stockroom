# Stockroom

Inventory software for any business: shops, warehouses, workshops, clinics, offices.
It replaces the Excel sheets people use to track stock today.

On **Windows** it's an app you install, which opens in its own window. Use it on its own on one PC,
or connect everyone's app to the company's Stockroom server. **Android** phones get their own app, which
shows the same inventory live; Macs and iPhones use it in a browser. It also runs on **Mac and Linux**, and nothing else needs to be installed. On a server it runs as a Windows service or a Linux systemd service, keeping its data
in its built-in database or in MySQL / MariaDB.

**[⬇ Download for Windows](https://github.com/Lonewolf-Hamza/stockroom/releases/latest/download/Stockroom-windows-setup.exe)**: always the newest version. **[⬇ Android app](https://github.com/Lonewolf-Hamza/stockroom/releases/latest/download/Stockroom-android.apk)**, or scan the QR code on Stockroom's **Phone app** page. Other systems are on the [Releases](https://github.com/Lonewolf-Hamza/stockroom/releases/latest) page.

## Guides

| Guide | For |
|---|---|
| [How it works](docs/HOW-IT-WORKS.md) | What Stockroom is made of: projects, people and permissions, equipment and stock, where data is kept. |
| [Installing](docs/INSTALL.md) | What you need, first start, letting others connect, every setting, updating. |
| [Your own server](docs/SERVER.md) | Windows service, Linux service, HTTPS, scheduled backups, troubleshooting. |
| [Database](docs/DATABASE.md) | Built-in database or MySQL / MariaDB: setting up, moving data, backups. |

## What it does

- **Projects**: separate inventories (a department, a branch, a client) in one Stockroom. Each has its own
  logo, sites, items, team, invoices and history. Only the **Admin** creates projects and sees all of them.
- **Three kinds of things**, each project can rename them:
  - **Assets** are tracked one by one and assigned to people: laptops, computers, printers, datacenter devices.
    Asset ID, brand, model, serial, status (in stock, deployed, under repair…), condition, fault, who has it,
    purchase and warranty dates.
  - **Stock / spares** are counted in quantities and kept as backup, with reorder warnings.
  - **Accessories** are counted and used up: paper, connectors, clips. Taking them out is recorded as "used".
  Each category has its **own fields** (RAM and Processor for laptops, Ports and IP address for switches).
- **Employees**: people who have the company's equipment but don't sign in (name, employee ID, department,
  phone, email). When you assign a laptop you can pick them, or add a new one there and then; it shows what
  they already have. Giving an asset to someone marks it Deployed; handing it back puts it In stock.
- **Search everything**, from the box at the top of the menu (press `/`): names, codes, serials, categories,
  and who has it by name, employee ID, phone or email. Filter by location, kind, status, and whether it's given out.
- **Switch off what you don't use**: in Project settings, the project manager or the Admin can switch off
  Invoices & bills, Faults & repairs, or Sites & locations. They disappear for everyone in that project,
  the Admin included. Nothing is deleted; switch them back on any time.
- **Sites and departments**: offices, warehouses, and the rooms or departments inside them.
- **Stock in / out**: receive, take out, move and count. Works with USB barcode scanners.
- **Faults & repairs**: report a fault, follow the repair, and the device's condition updates by itself.
- **Invoices & bills**: sales invoices take stock out; supplier bills bring it in and update the cost.
  Both print or save as a PDF with the project's logo.
- **Who can do and see what**, per project:
  - A **project manager** runs a project: full control, manages its team, approves changes.
  - **Members** get **Yes**, **Needs approval** (waits for a manager) or **No** for each action. They can be limited to certain
    sites, certain equipment types, have fields hidden (prices, serials, any custom field), or see **only the equipment assigned to them**.
- **Forgot your password?** Everyone can set security questions and reset their own password from the
  sign-in page. Too many wrong answers lock the reset for an hour.
- **Everything is logged**: who did what, when, and who approved it. The Admin sees one log across all projects.
- **Excel import**: drop in a whole workbook. Each sheet becomes a category with its own columns; title rows,
  summary sheets and empty placeholder rows are skipped. Re-importing updates instead of duplicating. Export back to Excel any time.
  A **sample template** shows how to lay out a sheet (instructions, examples, notes on every heading, drop-down lists),
  and before importing you can choose which row has the headings and what each column is.
- **Backups**: one click downloads a complete copy.

## Download and run

Download the zip for your computer from the [Releases](../../releases) page, unzip it,
and read `START-HERE.txt`. On Windows, run the setup file and open Stockroom from the Start menu.

| Computer | Download |
|---|---|
| Windows PC (the app) | `Stockroom-…-windows-setup.exe` |
| Windows server (background service) | `Stockroom-…-windows-server.zip` |
| Mac (M1/M2/M3/M4) | `Stockroom-…-mac-apple-silicon.zip` |
| Mac (Intel) | `Stockroom-…-mac-intel.zip` |
| Linux | `Stockroom-…-linux-x64.zip` or `…-linux-arm64.zip` (Raspberry Pi) |
| Android phone or tablet | `Stockroom-…-android.apk` |

The builds aren't code-signed yet, so Windows and macOS warn the first time. `START-HERE.txt` explains how to get past it.

## Run on a server

- **Windows:** unzip `…-windows-server.zip` to `C:\Stockroom` and double-click `install-service.bat`.
- **Linux:** unzip and run `sudo ./install.sh`.
- **Docker:** `docker compose up -d`, then `docker compose logs stockroom` for the setup link.

Each starts Stockroom with the server and restarts it if it stops. See [docs/SERVER.md](docs/SERVER.md).

## For developers

Go 1.27, no other tools needed. The web app is plain JavaScript modules built into the program.

```sh
go test ./...                 # tests: permissions, approvals, stock rules, import
STOCKROOM_TEST_MYSQL=mysql://root:pw@127.0.0.1:3306/ go test ./internal/app/   # same tests on MySQL/MariaDB
go run . --data ./devdata     # run locally
scripts/build.sh v0.1.0       # build all platforms into dist/
gradle -p android assembleRelease   # the Android app (JDK 17 + Android SDK)
```

Pushing a tag like `v0.1.0` makes GitHub Actions build every platform and publish a Release.

```
main.go                    start-up: settings, database, HTTPS, backup/copy commands
service_windows.go         running as a Windows service
desktop.go, window_*.go    the Windows app: its own window, "this computer" or "company server"
desktop/                   the app's welcome screen, icon and installer (NSIS)
android/                   the Android app (Java, Gradle): Stockroom in its own window, file saving, printing
deploy/                    Linux systemd unit and installer, Windows service scripts
internal/app/db.go         SQLite schema and migrations
internal/app/store.go      MySQL/MariaDB: connection, schema, SQL translation
internal/app/copy.go       backups and copying between databases
internal/app/perms.go      permissions, levels and presets
internal/app/auth.go       sign-in, sessions, Admin setup, accounts
internal/app/recovery.go   security questions and "Forgot your password?"
internal/app/projects.go   projects, logos, project teams, the activity log
internal/app/actions.go    changes to the inventory, and the approval queue
internal/app/items.go      items and assets, sites, categories, dashboard, history
internal/app/tickets.go    faults and repairs
internal/app/invoices.go   sales invoices, supplier bills, customers and suppliers
internal/app/importexport.go  Excel/CSV import and Excel export
internal/app/phone.go      the Phone app page: network address and QR codes
web/static/                the browser app
```
