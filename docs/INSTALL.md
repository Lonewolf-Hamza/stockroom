# Installing Stockroom

## What you need

| | Needed? |
|---|---|
| A computer to run it on (Windows 10/11 or Server 2016+, macOS 12+, or 64-bit Linux) | Yes. Any ordinary PC is enough; it uses very little memory. |
| A web browser for each person (Chrome, Edge, Firefox or Safari) | Yes, and they already have one. |
| Go, Node, Java, .NET, a web server or a database | **No.** Everything is built into the one program. |
| MySQL 8.0.13+ or MariaDB 10.2+ | Only if you choose to keep the data there. See [DATABASE.md](DATABASE.md). |
| An internet connection | No. Only to download Stockroom. |

## 1. Download

From the Releases page, download the zip for the computer that will run Stockroom:

| Computer | File |
|---|---|
| Windows | `Stockroom-vX.Y.Z-windows.zip` |
| Mac with Apple chip (M1, M2…) | `Stockroom-vX.Y.Z-mac-apple-silicon.zip` |
| Older Intel Mac | `Stockroom-vX.Y.Z-mac-intel.zip` |
| Linux PC or server | `Stockroom-vX.Y.Z-linux-x64.zip` |
| Raspberry Pi 4/5 or ARM server | `Stockroom-vX.Y.Z-linux-arm64.zip` |

Unzip it. Each zip contains the program, `START-HERE.txt`, these guides, and (Windows and Linux) the
files to install it as a service.

## 2. Start it

There are two ways to run Stockroom:

- **On a normal computer, by hand.** Fine for trying it out or a small office. It runs while its window is open.
- **On a server, as a service.** It starts by itself with the server and keeps running when nobody's signed in. See [SERVER.md](SERVER.md).

To start it by hand:

- **Windows:** double-click `Stockroom.exe`. If you see "Windows protected your PC", click **More info**, then **Run anyway**.
- **Mac:** double-click `Stockroom`. The first time, macOS may say it "cannot be opened". Open
  **System Settings → Privacy & Security**, scroll down, and click **Open Anyway**.
- **Linux:** in a terminal, run `./stockroom`.

A window opens showing the addresses, and your browser opens Stockroom.

## 3. First-time setup

The browser shows **Welcome to Stockroom**. Create the **Admin** account and name your first project.
Keep the Admin password safe: it's the only account that can add people and projects.

If the browser didn't open (on a server, say), the setup link is printed in the window and saved in
`setup-link.txt` in the data folder. It works once.

## 4. Let others connect

The window lists the address for other computers, for example `http://192.168.1.20:8080`. People on
the same network open it in their browser.

If they can't connect:

1. **Firewall:** on Windows, allow Stockroom when Windows asks ("Private networks" is enough). The
   service installer opens the port for you.
2. **Same network:** they must be on the office network or VPN, not guest Wi-Fi.
3. **Changing address:** the server's address can change when it restarts. Ask IT for a fixed (reserved) IP address, or a name such as `stockroom.company.local`.

Next, add your team (**Team & access** in a project) and import your Excel workbook (**Import from Excel**).

## Settings

Settings go in `stockroom.conf` in the data folder, one per line, like `ADDR=:9000`. The file is
created on first start with every setting explained. Restart Stockroom after changing it. The same
settings can also be given as command-line options or environment variables, which win over the file.

| stockroom.conf | Command line | Environment | What it does |
|---|---|---|---|
| `ADDR=:8080` | `--addr :8080` | `STOCKROOM_ADDR` | Port and address to listen on. `127.0.0.1:8080` = only this computer. |
| `DB=mysql://…` | `--db mysql://…` | `STOCKROOM_DB` | Use MySQL/MariaDB instead of the built-in file. |
| `TLS_CERT=…` / `TLS_KEY=…` | `--tls-cert` / `--tls-key` | `STOCKROOM_TLS_CERT` / `_KEY` | Serve HTTPS with this certificate. |
| `BEHIND_PROXY=1` | `--behind-proxy` | `STOCKROOM_BEHIND_PROXY` | Set when IIS, nginx, Apache or Caddy sits in front. |
| – | `--data D:\Stockroom` | `STOCKROOM_DATA` | Use another data folder. |
| – | `--no-browser` | `STOCKROOM_NO_BROWSER=1` | Don't open a browser on start. |

One-off commands (they do their job and exit):

| Command | What it does |
|---|---|
| `--backup FILE` | Write a complete backup to a new file. `{date}` and `{time}` in the name are filled in. |
| `--copy-to mysql://…` | Copy all data into an empty database (to move to MySQL, or back). |
| `--reset-password NAME` | Give that account a temporary password (for a forgotten Admin password). |
| `--install-service` / `--uninstall-service` | Windows: install or remove the service. |
| `--version` | Show the version. |

## Updating to a new version

1. Download the new zip.
2. Stop Stockroom: close its window, or stop the service (see [SERVER.md](SERVER.md#updating)).
3. Replace the program file with the new one. Leave the data folder alone.
4. Start it again. The database is upgraded automatically on first start.

Your data is never inside the program folder, so replacing the program is safe. Take a backup first anyway.
