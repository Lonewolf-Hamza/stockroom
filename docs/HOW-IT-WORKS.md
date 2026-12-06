# How Stockroom works

Stockroom is inventory software that you run yourself, and nothing is sent to the internet. On Windows
it's an app you install that opens in its own window. Use it on one PC by itself, or keep the inventory
on an office server and have everyone's app connect to it. Phones, tablets and Macs can use the same
inventory from a web browser.

```
   People's computers and phones                 The Stockroom computer / server
  ┌───────────────────────────────┐            ┌─────────────────────────────────────┐
  │  Stockroom app (Windows)       │ ── network ─▶│  Stockroom program                  │
  │  or any browser: 192.168.1.20  │◀────────────│    serves the screens, checks         │
  └───────────────────────────────┘            │    passwords and permissions          │
                                               │         │                            │
                                               │         ▼                            │
                                               │  Database: stockroom.db (built in)    │
                                               │        or a MySQL / MariaDB server    │
                                               └─────────────────────────────────────┘
```

- **One program.** It's the same software in two forms. The **Windows app** (`Stockroom.exe`, installed
  with `…-windows-setup.exe`) has its own window. The **server** (`stockroom-server.exe`, or `stockroom` on
  Linux) runs in the background with no window. No other software is needed: the screens and the database
  engine are built in.
- **On its own, or connected.** When the app first opens, it asks whether to keep the inventory on this
  PC or connect to your company's Stockroom server.
- **Data lives in one place.** By default everything is in a single file, `stockroom.db`, in the data
  folder. A business that already runs a MySQL or MariaDB server can keep the data there instead (see
  [DATABASE.md](DATABASE.md)).
- **Other people connect over the network**: in their Stockroom app, or by opening the address, such as
  `http://192.168.1.20:8080`, in a browser. They sign in with the username and password the Admin gave them.
- **It runs as long as the program runs.** On a laptop it runs while its window is open. On a server
  it's installed as a service, so it starts by itself with the server (see [SERVER.md](SERVER.md)).

## The pieces

### Admin, projects and people

- The **Admin** is the account created the first time Stockroom starts. The Admin sees everything,
  creates projects, adds people, and can download backups.
- A **project** is a separate inventory: one department, branch, warehouse or client. Items, sites,
  invoices and the history of one project are never mixed with another's.
- **People** are added once and then given access to the projects they work on. In each project a person
  is either a **manager** (runs that project, approves requests, manages its team) or a **member**.

### What each member may do

Each permission (add items, move stock, edit prices, create invoices, import…) is set to one of:

| Setting | Meaning |
|---|---|
| **Yes** | They can do it. |
| **Needs approval** | They can ask. The change waits in **Approvals** until a manager approves it, and then it's carried out exactly as asked, in their name. |
| **No** | They can't, and the button isn't shown. |

A member can also be limited in **what they see**: only certain sites, only certain categories (for
example just Laptops), hidden fields (such as cost or serial numbers), or only the equipment assigned to
them.

### Items: equipment and stock

Every item belongs to a **category**, and each category is one of two kinds:

- **Equipment** is tracked one by one: each laptop, switch or printer is its own record, with its
  serial number, brand and model, status (in use, in store, retired…), condition (working, not working,
  not tested), who it's assigned to, and warranty dates.
- **Stock** is counted in quantities: cables, toner, gloves. You receive, issue, transfer and count it,
  and Stockroom warns when it falls below the reorder level.

Each category can have its own extra fields (IP address, RAM, license key…), which show as columns in
its list and in Excel exports.

### Sites and departments

Items are kept at a **site** (a building or branch), optionally narrowed down to a **department** within
it (IT Office, Accounts, Store Room). Moving an item between them is a **transfer**, recorded in the
history.

### Faults

When equipment stops working, anyone allowed to can **report a fault**. It gets a ticket number, the
item is marked "not working", and the ticket records what was done, by which vendor and at what cost,
until it's closed.

### Invoices and bills

- **Sales invoices**: things you sell or hand out. Issuing one takes the items out of stock.
- **Supplier bills**: things you buy. Recording one adds the items to stock.

Invoices have a number, tax and discount, and a printable page with your logo that can be saved as PDF.

### Import from Excel

Drop in the workbook you use today. Each sheet becomes a category, its columns become fields, and title
rows and blank placeholder rows are skipped. Importing the same file again updates the items already
there instead of adding them twice.

### The activity log

Everything anyone does is recorded: who, what, and when. Managers see their project's log. The Admin
sees the log across all projects, including sign-ins and changes to people and access.

## Where things are kept

| | Windows | Mac | Linux |
|---|---|---|---|
| The app, or started by hand | `%AppData%\Stockroom` | `~/Library/Application Support/Stockroom` | `~/.config/Stockroom` |
| Installed as a service | `C:\ProgramData\Stockroom` | – | `/var/lib/stockroom` |

The data folder holds:

| File | What it is |
|---|---|
| `stockroom.db` (and `-wal`, `-shm`) | The database, unless MySQL is used. |
| `stockroom.conf` | Settings: port, database, HTTPS. Created with explanations on first start. |
| `setup-link.txt` | The one-time link to create the Admin account. Removed once the Admin exists. |
| `stockroom.log` | What the Windows service printed (service only). |
| `desktop.json`, `window\` | The app's choice (this computer or which server) and its saved sign-in. |

## Security in short

- Passwords are stored with bcrypt, never as plain text. After 10 wrong passwords in 15 minutes, sign-in from that computer is
  blocked for a while.
- The first-time setup link only works once and only with its secret code.
- Everyone sees only the projects, sites, categories and fields they were given.
- On an office network, plain `http://` is normal. If Stockroom can be reached from outside the
  office, use HTTPS (see [SERVER.md](SERVER.md#https)).
