package app

import (
	"fmt"
	"os"
	"strings"
)

// Backup writes a complete copy of the database to path, a new SQLite file, whichever kind db is.
// Restoring: put the file in place of stockroom.db, or --copy-to it into an empty MySQL database.
func Backup(db *DB, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	if db.Kind == "sqlite" {
		_, err := db.Exec(`VACUUM INTO ?`, path)
		return err
	}
	out, err := OpenDB(path)
	if err != nil {
		return err
	}
	err = CopyData(db, out)
	out.Close()
	if err != nil {
		os.Remove(path)
		os.Remove(path + "-wal")
		os.Remove(path + "-shm")
	}
	return err
}

// Tables in an order where every row's references are copied before it.
var copyTables = []string{"settings", "users", "projects", "project_members", "categories", "locations", "employees", "items", "stock",
	"movements", "requests", "audit", "tickets", "contacts", "invoices", "invoice_lines", "security_questions"}

// CopyData copies everything (except sign-in sessions) from src into dst, which must be a new, empty
// Stockroom database. Used for backups of a MySQL database and to move between SQLite and MySQL.
func CopyData(src, dst *DB) error {
	var n int
	dst.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	if n > 0 {
		return fmt.Errorf("the destination database already has data in it; use an empty one")
	}
	// The column list comes from the SQLite side (MySQL adds a helper column we don't copy).
	lite := src
	if src.Kind != "sqlite" {
		lite = dst
	}
	if lite.Kind != "sqlite" {
		return fmt.Errorf("one side of the copy must be a SQLite file")
	}
	// Read the column lists first: each database has a single connection, used by the transaction below.
	columns := map[string][]string{}
	for _, table := range copyTables {
		cols, err := tableColumns(lite, table)
		if err != nil {
			return err
		}
		columns[table] = cols
	}
	tx, err := dst.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if dst.Kind == "mysql" {
		tx.Exec(`SET FOREIGN_KEY_CHECKS=0`)
	} else {
		tx.Exec(`PRAGMA defer_foreign_keys=ON`)
	}
	for _, table := range copyTables {
		cols := columns[table]
		list := strings.Join(cols, ",")
		rows, err := src.Query(`SELECT ` + list + ` FROM ` + table)
		if err != nil {
			return fmt.Errorf("reading %s: %w", table, err)
		}
		ins := `INSERT INTO ` + table + `(` + list + `) VALUES(` + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + `)`
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return err
			}
			args := make([]any, len(vals))
			for i, v := range vals {
				// Text arrives as bytes from MySQL; keep it text (only the logo is binary).
				if b, ok := v.([]byte); ok && cols[i] != "logo" {
					v = string(b)
				}
				args[i] = v
			}
			if _, err := tx.Exec(ins, args...); err != nil {
				rows.Close()
				return fmt.Errorf("copying %s: %w", table, err)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if dst.Kind == "mysql" {
		tx.Exec(`SET FOREIGN_KEY_CHECKS=1`)
	}
	return tx.Commit()
}

func tableColumns(lite *DB, table string) ([]string, error) {
	rows, err := lite.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		rows.Scan(&c)
		cols = append(cols, c)
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("unknown table %s", table)
	}
	return cols, nil
}
