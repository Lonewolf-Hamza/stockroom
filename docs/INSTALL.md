# Installing Stockroom

## Windows: install the app

1. Download **`Stockroom-vX.Y.Z-windows-setup.exe`** from the Releases page and run it.
   If Windows says "Windows protected your PC", click **More info**, then **Run anyway** (the app
   isn't code-signed yet).
2. Click **Next** and **Install**. No administrator rights are needed. Stockroom gets a desktop icon,
   a Start-menu entry, and an entry in **Settings → Apps** for uninstalling.
3. Open **Stockroom**. It opens in its own window, like any other program, and asks how you'll use it:

   | Choice | When |
   |---|---|
   | **On this computer** | One PC, or trying it out. The inventory is kept on this PC and works without internet or a server. Tick **Let others on our network use it too** to let colleagues connect while it's open. |
   | **Connect to our company's Stockroom** | Your company runs Stockroom on a server ([SERVER.md](SERVER.md)). Type the address your Admin gives you, such as `192.168.1.20:8080`. Then sign in with your username and password. |

   To change this later, open **Stockroom settings** from the Start menu.
4. **First time on this computer:** Stockroom goes straight to creating the **Admin** account. Create it and
   name your first project. Keep the Admin password safe: it's the only account that can add people and
   projects.

You stay signed in for 30 days, so the app opens straight to your inventory.

**The usual setup for an office:** install the server version on one always-on machine ([SERVER.md](SERVER.md)).
Then install the app on each person's PC and choose **Connect to our company's Stockroom**. Phones and
tablets, and anyone without the app, can open the same address in a web browser.

The app uses Microsoft Edge WebView2, which is part of Windows 10 and 11. On the rare PC without it,
Stockroom says so and opens in the web browser instead.

## What you need

| | Needed? |
|---|---|
| Windows 10/11 or Server 2016+, macOS 12+, or 64-bit Linux | Yes. Any ordinary PC is enough; it uses very little memory. |
| Go, Node, Java, .NET, a web server or a database | **No.** Everything is built into the one program. |
| MySQL 8.0.13+ or MariaDB 10.2+ | Only if you choose to keep the data there. See [DATABASE.md](DATABASE.md). |
| An internet connection | No. Only to download Stockroom. |

## All downloads

| For | File |
|---|---|
| **Windows PCs: the app** | `Stockroom-vX.Y.Z-windows-setup.exe` (or `-windows.zip` to run it without installing) |
| **Windows server**: runs in the background as a service | `Stockroom-vX.Y.Z-windows-server.zip` |
| Mac with Apple chip (M1, M2…) | `Stockroom-vX.Y.Z-mac-apple-silicon.zip` |
| Older Intel Mac | `Stockroom-vX.Y.Z-mac-intel.zip` |
| Linux PC or server | `Stockroom-vX.Y.Z-linux-x64.zip` |
| Raspberry Pi 4/5 or ARM server | `Stockroom-vX.Y.Z-linux-arm64.zip` |
| **Android phones and tablets** | `Stockroom-vX.Y.Z-android.apk`. Easiest from the **Phone app** page: see below. |

## Mac and Linux

- **Mac:** unzip and double-click `Stockroom`. The first time, macOS may say it "cannot be opened". Open
  **System Settings → Privacy & Security**, scroll down, and click **Open Anyway**. Stockroom opens in your
  browser, and a small window stays open while it runs.
- **Linux:** run `./stockroom` in a terminal, or install it as a service ([SERVER.md](SERVER.md)).

If the browser doesn't open (on a server, say), the first-time setup link is printed in the window and
saved in `setup-link.txt` in the data folder. It works once.

## Letting others connect

Others use the address shown (for example `http://192.168.1.20:8080`): in the Stockroom app under
**Connect to our company's Stockroom**, or in any web browser.

If they can't connect:

1. **Firewall:** on Windows, allow Stockroom when Windows asks ("Private networks" is enough). The
   service installer opens the port for you.
2. **Same network:** they must be on the office network or VPN, not guest Wi-Fi.
3. **Changing address:** the server's address can change when it restarts. Ask IT for a fixed (reserved) IP address, or a name such as `stockroom.company.local`.

### Phones: the Android app

Everyone who has an account can get the app from Stockroom itself:

1. On a computer, sign in to Stockroom and open **Phone app** (in the menu, or the phone icon next to
   your name). It shows a QR code.
2. Scan it with the phone's camera (the phone must be on the office Wi-Fi or VPN). It opens a page with
   **Download the app**. Install the downloaded file; Android may ask to allow installing apps from the
   browser.
3. Tap **Open in the app** on that page. The app connects to your Stockroom by itself. Then sign in with
   the usual username and password.

The app shows the same inventory as the computers, live: there is nothing to sync by hand. It works
while the phone can reach the Stockroom server. Exports and backups are saved where you choose, and
invoices print or save as PDF through Android's print screen. To use a different server, open
**Phone app** inside the app and tap **Connect to a different Stockroom**.

If Stockroom runs only on one PC (the Windows app's "On this computer"), phones can connect only while
**Let others on our network use it too** is ticked (Start menu → **Stockroom settings**).

iPhones and iPads use the address in Safari.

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

One-off commands (they do their job and exit). On Windows, run them with `stockroom-server.exe` from the
server download in a Command Prompt. The app (`Stockroom.exe`) has no console to show their output.

| Command | What it does |
|---|---|
| `--backup FILE` | Write a complete backup to a new file. `{date}` and `{time}` in the name are filled in. |
| `--copy-to mysql://…` | Copy all data into an empty database (to move to MySQL, or back). |
| `--reset-password NAME` | Give that account a temporary password (for a forgotten Admin password). |
| `--install-service` / `--uninstall-service` | Windows: install or remove the service. |
| `--version` | Show the version. |

## Updating to a new version

- **Windows app:** run the new `…-windows-setup.exe`. It closes Stockroom, updates it, and keeps your data.
- **Server:** see [SERVER.md](SERVER.md#updating).
- **Mac / Linux by hand:** close Stockroom, replace the program file with the new one, start it again.

The database is upgraded automatically on first start.

Your data is never inside the program folder, so replacing the program is safe. Take a backup first anyway.
