# Where Stockroom keeps its data

## Built-in (the default): nothing to install

By default Stockroom keeps everything in a single file, `stockroom.db`, in its data folder. The database
engine (SQLite) is built into the program. This is the right choice for almost every business:

- nothing to install, configure or patch,
- fast for hundreds of thousands of items and dozens of people at once,
- a backup is one file.

Stay with it unless you have a reason not to.

## MySQL or MariaDB: when to use it

Choose MySQL or MariaDB if:

- your IT team already runs a MySQL/MariaDB server and wants all databases there, with their own
  backups, monitoring and replication, or
- you want Stockroom's data on a different machine from the program, or
- you want to run reports on the data with your own SQL tools.

**Versions:** MySQL **8.0.13 or newer** (8.4 LTS recommended), or MariaDB **10.2 or newer** (10.11 or
11.4 LTS recommended). Each release is tested automatically against MySQL 8.0 and 8.4 and MariaDB 10.6
and 11.4.

## Setting up MySQL / MariaDB

### 1. Install the database server (skip if you have one)

- **Windows:** download the **MySQL Installer** from dev.mysql.com, or **MariaDB** from
  mariadb.org/download. Choose "Server only", keep port 3306, and set a root password. Tick "Start at
  system startup".
- **Ubuntu / Debian:** `sudo apt install mariadb-server` (or `mysql-server`)
- **RHEL / Rocky / Alma:** `sudo dnf install mariadb-server && sudo systemctl enable --now mariadb`

### 2. Create an empty database and a user for Stockroom

Open the MySQL command line as root (`mysql -u root -p`, or **MySQL Command Line Client** on
Windows) and run, with your own strong password:

```sql
CREATE DATABASE stockroom CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER 'stockroom'@'localhost' IDENTIFIED BY 'choose-a-strong-password';
GRANT ALL PRIVILEGES ON stockroom.* TO 'stockroom'@'localhost';
FLUSH PRIVILEGES;
```

If the database is on **another machine**, replace `'localhost'` with the Stockroom server's IP address
(e.g. `'stockroom'@'192.168.1.20'`). Also make sure MySQL listens on the network (`bind-address`) and
that its firewall allows port 3306 from that server only.

Stockroom creates its own tables in that database the first time it connects. The database must be
empty. Don't share it with other software.

### 3. Point Stockroom at it

In `stockroom.conf` in the data folder (`C:\ProgramData\Stockroom` or `/var/lib/stockroom` for a
service):

```
DB=mysql://stockroom:choose-a-strong-password@127.0.0.1:3306/stockroom
```

The format is `mysql://USER:PASSWORD@HOST:PORT/DATABASE`. Use it for MariaDB too.

- **Special characters in the password:** characters such as `@ : / ? # %` must be written encoded:
  `@` → `%40`, `:` → `%3A`, `/` → `%2F`, `?` → `%3F`, `#` → `%23`, `%` → `%25`. A long password of
  letters and numbers avoids this.
- **Encrypted connection:** add `?tls=true` at the end when the database is on another machine and its
  server has a certificate (`?tls=skip-verify` accepts a self-signed one).
- Keep `stockroom.conf` readable only by administrators: it now holds a password.

Restart Stockroom. Its window or log shows `Data: mysql://stockroom:•••••@127.0.0.1:3306/stockroom`.
If it can't connect, the message says why: wrong password, unknown host, or a server version that's
too old.

### 4. Moving your existing data to MySQL

If you've been using the built-in file and want to move:

1. Create the empty database and user (step 2).
2. Stop Stockroom (close its window, or stop the service).
3. From the Stockroom folder, run:
   ```
   stockroom-server.exe --data C:\ProgramData\Stockroom --copy-to "mysql://stockroom:PASSWORD@127.0.0.1:3306/stockroom"
   ```
   (Linux: `sudo -u stockroom /opt/stockroom/stockroom --data /var/lib/stockroom --copy-to "mysql://…"`.
   For the Windows app, leave out `--data`. `stockroom-server.exe` is in the Windows server download.)
4. Add the `DB=` line to `stockroom.conf` (step 3) and start Stockroom.

Everything is copied: projects, items, history, invoices, people and the activity log. Everyone has to
sign in again. The old `stockroom.db` is left untouched, so you can switch back by removing the `DB=`
line.

**Moving back** from MySQL to the built-in file works the same way: create a new, empty data folder and run
`--db "mysql://…" --copy-to "D:\NewData\stockroom.db"`.

## Backups

The Admin's **Download full backup** and the `--backup` command (see [SERVER.md](SERVER.md#backups))
work with MySQL too. They produce one `.db` file containing everything, which you can restore into the
built-in database or into an empty MySQL database with `--copy-to`.

You can also use your normal MySQL backups:

```bash
mysqldump --single-transaction -u stockroom -p stockroom > stockroom-$(date +%F).sql
```

To restore one, load it into an **empty** database (`mysql -u stockroom -p stockroom < file.sql`) and
point `DB=` at it.

## Good to know

- Stockroom handles one request at a time against the database. That keeps stock levels exactly right
  and is plenty fast for an office. Running two Stockroom programs against the same database is not
  supported.
- Upgrading Stockroom upgrades its tables automatically on first start. Take a backup before upgrading.
- Text is stored as `utf8mb4`, so any language and emoji work.
