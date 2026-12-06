# Running Stockroom on your own server

This guide sets Stockroom up on a server in your office (Windows or Linux) so that it starts by itself
with the server and everyone on the network can use it.

**Before you start**

- **A server or always-on PC.** 1 CPU core, 512 MB of free memory and 1 GB of disk is plenty.
- **A fixed address for it.** Ask whoever runs the network for a reserved IP (e.g. `192.168.1.20`),
  ideally with a name such as `stockroom.company.local`.
- **A port.** The default is 8080. Use `ADDR=:80` in `stockroom.conf` to let people type the address
  without `:8080`, as long as nothing else on the server (such as IIS) uses port 80.
- **A database choice.** The built-in file needs nothing extra and suits almost everyone. To use
  MySQL or MariaDB, set that up first: see [DATABASE.md](DATABASE.md).

---

## Windows Server / Windows 10–11

1. **Put the program somewhere permanent.** Unzip `Stockroom-…-windows-server.zip` to `C:\Stockroom`, not to
   Downloads or the Desktop. The service runs the program from wherever it is.
2. **Install the service.** Double-click `install-service.bat` and click **Yes** when Windows asks for
   administrator rights. It:
   - registers a service named **Stockroom**, which starts automatically and restarts itself if it ever stops,
   - opens the port in Windows Firewall,
   - starts it.

   Instead of the .bat, you can run `stockroom-server.exe --install-service` in a Command Prompt opened with
   **Run as administrator**.
3. **Create the Admin account.** Open the link in `C:\ProgramData\Stockroom\setup-link.txt` in a
   browser on the server. From another computer, use the same link with `localhost` replaced by the
   server's address.
4. **Done.** On each person's PC, install the Stockroom app (`…-windows-setup.exe`), choose
   **Connect to our company's Stockroom** and type `<server-address>:8080`. Phones, tablets and Macs
   can open `http://<server-address>:8080/` in a browser.

**Day to day**

| To… | Do this |
|---|---|
| Change settings | Edit `C:\ProgramData\Stockroom\stockroom.conf` in Notepad (run as administrator), then restart the service. |
| Restart / stop / start | Open **Services** (`services.msc`) and find **Stockroom inventory**. Or run `sc stop Stockroom` / `sc start Stockroom`. |
| See what it printed | `C:\ProgramData\Stockroom\stockroom.log` |
| Remove it | Double-click `uninstall-service.bat`. Your data stays in `C:\ProgramData\Stockroom`. |

If you change the port after installing, also allow the new port in Windows Firewall, or run
`uninstall-service.bat` and then `install-service.bat` again.

---

## Linux (Ubuntu, Debian, RHEL, Rocky, Alma, …)

Any Linux with systemd works.

```bash
unzip Stockroom-*-linux-x64.zip        # linux-arm64 on ARM servers
cd Stockroom-*-linux-x64
sudo ./install.sh
```

The installer:

- creates a system user `stockroom` that can only write to its data folder,
- puts the program in `/opt/stockroom` and the data in `/var/lib/stockroom`,
- installs and starts the `stockroom` systemd service, which starts at boot and restarts if it stops,
- opens the port in `ufw` or `firewalld`, if either is running,
- prints the addresses and the first-time setup link.

**Day to day**

| To… | Do this |
|---|---|
| Change settings | `sudo nano /var/lib/stockroom/stockroom.conf`, then `sudo systemctl restart stockroom` |
| Status / restart | `systemctl status stockroom` · `sudo systemctl restart stockroom` |
| See what it printed | `journalctl -u stockroom -n 100` |
| Setup link again | `sudo cat /var/lib/stockroom/setup-link.txt` (until the Admin is created) |
| Remove it | `sudo ./install.sh uninstall`. The data stays in `/var/lib/stockroom`. |

**Docker instead?** If the server runs Docker, `docker compose up -d` in the source folder runs
Stockroom with its data in `./stockroom-data`. Pass settings as environment variables, for example
`STOCKROOM_DB`.

---

## HTTPS

On a closed office network, plain `http://` is common and fine. If Stockroom can be reached from
outside, over the internet or a shared building network, use HTTPS so that passwords and data are
encrypted on the way. There are two ways.

### A: Stockroom serves HTTPS itself

Get a certificate for the server's name from your IT team or your company's certificate authority, as
two PEM files: the certificate (with its chain) and the private key. Then in `stockroom.conf`:

```
ADDR=:443
TLS_CERT=C:\Stockroom\certs\stockroom.crt
TLS_KEY=C:\Stockroom\certs\stockroom.key
```

Restart Stockroom and open `https://stockroom.company.local/`. Linux paths work the same way; keep the key
readable only by the `stockroom` user.

### B: Behind a web server you already run (IIS, nginx, Apache, Caddy)

Keep Stockroom on `127.0.0.1:8080`, let the web server handle HTTPS and pass requests on, and tell
Stockroom about it:

```
ADDR=127.0.0.1:8080
BEHIND_PROXY=1
```

`BEHIND_PROXY=1` makes Stockroom take the visitor's IP address (for the password-guessing protection
and the log) and the fact that it was HTTPS from the web server's headers. Only set it when every
request goes through that web server.

**Caddy** (gets certificates by itself; `tls internal` for names that only exist inside the office):

```
stockroom.company.local {
    tls internal
    reverse_proxy 127.0.0.1:8080
}
```

**nginx:**

```nginx
server {
    listen 443 ssl;
    server_name stockroom.company.local;
    ssl_certificate     /etc/ssl/stockroom.crt;
    ssl_certificate_key /etc/ssl/stockroom.key;
    client_max_body_size 64m;              # Excel imports
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

**IIS:** install **URL Rewrite** and **Application Request Routing**, and in ARR turn on
**Enable proxy**. On the HTTPS site, add a reverse-proxy rule to `127.0.0.1:8080`. ARR adds
`X-Forwarded-For` by itself. Under the rule's **Server Variables**, set `HTTP_X_FORWARDED_PROTO` to
`https`.

---

## Backups

**Back up regularly and keep copies off the server.** Three ways:

1. **By hand:** as Admin, open **Activity log → Download full backup**.
2. **On a schedule** with `--backup`. It writes the whole database to one new file and works for the
   built-in database and MySQL alike.

   *Windows:* in **Task Scheduler**, create a daily task that runs as SYSTEM:
   ```
   Program:   C:\Stockroom\stockroom-server.exe
   Arguments: --data C:\ProgramData\Stockroom --backup "D:\Backups\stockroom-{date}.db"
   ```
   *Linux:* `sudo crontab -u stockroom -e` and add:
   ```
   30 1 * * * /opt/stockroom/stockroom --data /var/lib/stockroom --backup /var/backups/stockroom/stockroom-{date}.db
   ```
   (Create `/var/backups/stockroom` first and give it to the `stockroom` user. Delete old files now and
   then.)
3. **With MySQL:** your usual `mysqldump` backups also work. See [DATABASE.md](DATABASE.md#backups).

**Restoring a backup:**

- *Built-in database:* stop Stockroom. In the data folder, delete `stockroom.db-wal` and
  `stockroom.db-shm` if they're there. Replace `stockroom.db` with the backup file (renamed to
  `stockroom.db`), then start Stockroom.
- *MySQL:* create a new empty database, run
  `stockroom --db "D:\Backups\stockroom-2026-12-01.db" --copy-to "mysql://…/new_database"`,
  then point `DB=` at the new database.

---

## Updating

1. Take a backup.
2. Stop the service: `sc stop Stockroom` (Windows) or `sudo systemctl stop stockroom` (Linux).
3. Replace the program:
   - *Windows:* copy the new `stockroom-server.exe` over `C:\Stockroom\stockroom-server.exe`.
   - *Linux:* unzip the new version and run `sudo ./install.sh` from it. It replaces the program and keeps the data.
4. Start the service again: `sc start Stockroom`. On Linux, the installer starts it.

---

## Troubleshooting

| Problem | What to check |
|---|---|
| Others can't open it, but it works on the server | Firewall (port allowed?), right address, same network/VPN. Is `ADDR` set to `127.0.0.1:…`? That means "this computer only". |
| The service starts and stops at once | Windows: read `C:\ProgramData\Stockroom\stockroom.log`. Linux: `journalctl -u stockroom -n 50`. It's usually a wrong `DB=` password or host, or the port already being in use. |
| "Address already in use" | Another program uses the port. Pick another one with `ADDR=:8090`. |
| Forgot a password | Anyone who set up security questions (under **My password**) can reset it themselves with **Forgot your password?** on the sign-in page. Otherwise the Admin resets it under **People**. For the Admin's own password without security questions, on the server run `stockroom-server.exe --data C:\ProgramData\Stockroom --reset-password admin-username` (Linux: `sudo -u stockroom /opt/stockroom/stockroom --data /var/lib/stockroom --reset-password admin-username`). It prints a temporary password, and they choose their own at next sign-in. |
| Slow on a big network | Use a wired connection for the server, and keep it on the same site as most users. |
