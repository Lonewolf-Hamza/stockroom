package app

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Stockroom stores its data in SQLite (a single file, the default) or in a MySQL / MariaDB server.
// The code is written in SQLite's SQL; on MySQL the few differences are translated here.

type DB struct {
	*sql.DB
	Kind string // "sqlite" or "mysql"
}

type Tx struct {
	*sql.Tx
	db *DB
}

func (d *DB) Exec(q string, args ...any) (sql.Result, error) { return d.DB.Exec(d.sql(q), args...) }
func (d *DB) Query(q string, args ...any) (*sql.Rows, error) { return d.DB.Query(d.sql(q), args...) }
func (d *DB) QueryRow(q string, args ...any) *sql.Row        { return d.DB.QueryRow(d.sql(q), args...) }
func (d *DB) Begin() (*Tx, error) {
	tx, err := d.DB.Begin()
	if err != nil {
		return nil, err
	}
	return &Tx{tx, d}, nil
}

func (t *Tx) Exec(q string, args ...any) (sql.Result, error) { return t.Tx.Exec(t.db.sql(q), args...) }
func (t *Tx) Query(q string, args ...any) (*sql.Rows, error) { return t.Tx.Query(t.db.sql(q), args...) }
func (t *Tx) QueryRow(q string, args ...any) *sql.Row        { return t.Tx.QueryRow(t.db.sql(q), args...) }

var (
	reNoCase      = regexp.MustCompile(`(?i)\s*COLLATE\s+NOCASE`)
	reReserved    = regexp.MustCompile(`\b(condition|key)\b`)
	reUpsert      = regexp.MustCompile(`(?i)ON\s+CONFLICT\s*\([^)]*\)\s*DO\s+UPDATE\s+SET`)
	reExcluded    = regexp.MustCompile(`\bexcluded\.(\w+)`)
	reGroupConcat = regexp.MustCompile(`GROUP_CONCAT\(([^,()]+),\s*('[^']*')\)`)
	mysqlCache    sync.Map
)

func (d *DB) sql(q string) string {
	if d.Kind != "mysql" {
		return q
	}
	if v, ok := mysqlCache.Load(q); ok {
		return v.(string)
	}
	m := toMySQL(q)
	mysqlCache.Store(q, m)
	return m
}

// toMySQL translates the SQLite-isms Stockroom uses into MySQL / MariaDB.
func toMySQL(q string) string {
	q = reNoCase.ReplaceAllString(q, "")
	q = reReserved.ReplaceAllString(q, "`$1`")
	q = strings.ReplaceAll(q, "INSERT OR IGNORE", "INSERT IGNORE")
	q = reUpsert.ReplaceAllString(q, "ON DUPLICATE KEY UPDATE")
	q = reExcluded.ReplaceAllString(q, "VALUES($1)")
	q = reGroupConcat.ReplaceAllString(q, "GROUP_CONCAT($1 SEPARATOR $2)")
	return q
}

// Open connects to the database named by dsn: a file path for SQLite, or
// mysql://user:password@host:3306/database for MySQL or MariaDB.
func Open(dsn string) (*DB, error) {
	low := strings.ToLower(dsn)
	if strings.HasPrefix(low, "mysql://") || strings.HasPrefix(low, "mariadb://") {
		return OpenMySQL(dsn)
	}
	return OpenDB(strings.TrimPrefix(dsn, "sqlite://"))
}

// OpenMySQL connects to MySQL 8.0.13+ or MariaDB 10.2+ and creates or upgrades the tables.
func OpenMySQL(rawURL string) (*DB, error) {
	cfg, err := mysqlConfig(rawURL)
	if err != nil {
		return nil, err
	}
	sdb, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	// One connection at a time, like SQLite: stock changes are read-then-write, so this keeps them safe.
	sdb.SetMaxOpenConns(1)
	sdb.SetConnMaxLifetime(3 * time.Minute)
	if err := sdb.Ping(); err != nil {
		sdb.Close()
		return nil, fmt.Errorf("can't connect to the MySQL database at %s: %w", cfg.Addr, err)
	}
	db := &DB{sdb, "mysql"}
	if err := migrateMySQL(db); err != nil {
		sdb.Close()
		return nil, err
	}
	return db, nil
}

func mysqlConfig(raw string) (*mysql.Config, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") == "" {
		return nil, errors.New("the MySQL address should look like mysql://user:password@host:3306/database")
	}
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = u.Host
	if u.Port() == "" {
		cfg.Addr = u.Host + ":3306"
	}
	cfg.User = u.User.Username()
	cfg.Passwd, _ = u.User.Password()
	cfg.DBName = strings.Trim(u.Path, "/")
	cfg.Collation = "utf8mb4_unicode_ci"
	cfg.ClientFoundRows = true // "rows affected" counts matched rows, like SQLite
	cfg.Loc = time.UTC
	cfg.Params = map[string]string{}
	for k, v := range u.Query() {
		switch strings.ToLower(k) {
		case "tls":
			cfg.TLSConfig = v[0] // "true", "skip-verify" or "preferred"
		default:
			cfg.Params[k] = v[0]
		}
	}
	return cfg, nil
}

// The MySQL schema, at the same version as the SQLite migrations (len(migrations)).
// Columns that are searched or unique are VARCHAR; the rest TEXT.
var mysqlSchema = []string{
	"CREATE TABLE settings(`key` VARCHAR(191) PRIMARY KEY, value TEXT NOT NULL)",
	`CREATE TABLE users(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  username VARCHAR(191) NOT NULL UNIQUE,
  name VARCHAR(255) NOT NULL,
  password_hash VARCHAR(255) NOT NULL,
  is_owner TINYINT NOT NULL DEFAULT 0,
  active TINYINT NOT NULL DEFAULT 1,
  perms TEXT NOT NULL DEFAULT ('{}'),
  locations TEXT NOT NULL DEFAULT ('[]'),
  must_change_pw TINYINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  last_login VARCHAR(40))`,
	`CREATE TABLE sessions(
  token_hash VARCHAR(128) PRIMARY KEY,
  user_id BIGINT NOT NULL,
  expires_at BIGINT NOT NULL,
  FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE)`,
	`CREATE TABLE projects(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) NOT NULL,
  currency VARCHAR(16) NOT NULL DEFAULT 'USD',
  allow_negative TINYINT NOT NULL DEFAULT 0,
  address TEXT NOT NULL DEFAULT (''),
  phone TEXT NOT NULL DEFAULT (''),
  email TEXT NOT NULL DEFAULT (''),
  tax_id TEXT NOT NULL DEFAULT (''),
  tax_rate DOUBLE NOT NULL DEFAULT 0,
  invoice_footer TEXT NOT NULL DEFAULT (''),
  logo MEDIUMBLOB,
  logo_type VARCHAR(100) NOT NULL DEFAULT '',
  archived TINYINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  features_off TEXT NOT NULL DEFAULT ('[]'),
  kind_labels TEXT NOT NULL DEFAULT ('{}'))`,
	`CREATE TABLE project_members(
  project_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  role VARCHAR(20) NOT NULL DEFAULT 'member',
  perms TEXT NOT NULL DEFAULT ('{}'),
  locations TEXT NOT NULL DEFAULT ('[]'),
  categories TEXT NOT NULL DEFAULT ('[]'),
  hidden TEXT NOT NULL DEFAULT ('[]'),
  own_only TINYINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  PRIMARY KEY(project_id, user_id),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE)`,
	`CREATE TABLE categories(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  name VARCHAR(191) NOT NULL,
  kind VARCHAR(20) NOT NULL DEFAULT 'stock',
  fields TEXT NOT NULL DEFAULT ('[]'),
  UNIQUE(project_id, name),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE)`,
	`CREATE TABLE locations(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  parent_id BIGINT,
  parent_key BIGINT AS (COALESCE(parent_id, 0)) STORED,
  name VARCHAR(191) NOT NULL,
  description TEXT NOT NULL DEFAULT (''),
  archived TINYINT NOT NULL DEFAULT 0,
  UNIQUE(project_id, parent_key, name),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(parent_id) REFERENCES locations(id))`,
	mysqlEmployees,
	`CREATE TABLE items(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  sku VARCHAR(191),
  name VARCHAR(500) NOT NULL,
  description TEXT NOT NULL DEFAULT (''),
  category_id BIGINT,
  unit VARCHAR(50) NOT NULL DEFAULT 'pcs',
  barcode VARCHAR(191) NOT NULL DEFAULT '',
  cost DOUBLE NOT NULL DEFAULT 0,
  price DOUBLE NOT NULL DEFAULT 0,
  reorder_level DOUBLE NOT NULL DEFAULT 0,
  custom TEXT NOT NULL DEFAULT ('{}'),
  serial VARCHAR(191) NOT NULL DEFAULT '',
  brand TEXT NOT NULL DEFAULT (''),
  model TEXT NOT NULL DEFAULT (''),
  status VARCHAR(20) NOT NULL DEFAULT '',
  ` + "`condition`" + ` VARCHAR(20) NOT NULL DEFAULT '',
  fault TEXT NOT NULL DEFAULT (''),
  fault_date VARCHAR(40) NOT NULL DEFAULT '',
  assigned_to TEXT NOT NULL DEFAULT (''),
  assigned_user_id BIGINT,
  employee_id BIGINT,
  purchase_date VARCHAR(40) NOT NULL DEFAULT '',
  warranty_expiry VARCHAR(40) NOT NULL DEFAULT '',
  archived TINYINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  UNIQUE(project_id, sku),
  INDEX items_name(project_id, name),
  INDEX items_barcode(barcode),
  INDEX items_serial(serial),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(category_id) REFERENCES categories(id) ON DELETE SET NULL,
  FOREIGN KEY(assigned_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY(employee_id) REFERENCES employees(id) ON DELETE SET NULL)`,
	`CREATE TABLE stock(
  item_id BIGINT NOT NULL,
  location_id BIGINT NOT NULL,
  qty DOUBLE NOT NULL DEFAULT 0,
  PRIMARY KEY(item_id, location_id),
  FOREIGN KEY(item_id) REFERENCES items(id) ON DELETE CASCADE,
  FOREIGN KEY(location_id) REFERENCES locations(id))`,
	`CREATE TABLE movements(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT,
  item_id BIGINT NOT NULL,
  type VARCHAR(20) NOT NULL,
  from_location BIGINT,
  to_location BIGINT,
  qty DOUBLE NOT NULL,
  note TEXT NOT NULL DEFAULT (''),
  reference VARCHAR(191) NOT NULL DEFAULT '',
  user_id BIGINT,
  approved_by BIGINT,
  created_at VARCHAR(40) NOT NULL,
  INDEX movements_item(item_id, id),
  INDEX movements_project(project_id, id),
  INDEX movements_created(created_at),
  INDEX movements_reference(project_id, reference),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(item_id) REFERENCES items(id) ON DELETE CASCADE,
  FOREIGN KEY(from_location) REFERENCES locations(id),
  FOREIGN KEY(to_location) REFERENCES locations(id),
  FOREIGN KEY(user_id) REFERENCES users(id),
  FOREIGN KEY(approved_by) REFERENCES users(id))`,
	`CREATE TABLE requests(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT,
  user_id BIGINT NOT NULL,
  action VARCHAR(40) NOT NULL,
  summary TEXT NOT NULL,
  payload LONGTEXT NOT NULL,
  status VARCHAR(20) NOT NULL DEFAULT 'pending',
  reviewer_id BIGINT,
  review_note TEXT NOT NULL DEFAULT (''),
  created_at VARCHAR(40) NOT NULL,
  reviewed_at VARCHAR(40),
  INDEX requests_status(project_id, status, id),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(user_id) REFERENCES users(id),
  FOREIGN KEY(reviewer_id) REFERENCES users(id))`,
	`CREATE TABLE audit(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT,
  user_id BIGINT,
  action VARCHAR(40) NOT NULL,
  entity VARCHAR(40) NOT NULL DEFAULT '',
  entity_id BIGINT,
  details TEXT NOT NULL DEFAULT (''),
  created_at VARCHAR(40) NOT NULL,
  INDEX audit_project(project_id, id),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(user_id) REFERENCES users(id))`,
	`CREATE TABLE tickets(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  number BIGINT NOT NULL,
  item_id BIGINT,
  description TEXT NOT NULL,
  reported_by TEXT NOT NULL DEFAULT (''),
  reported_at VARCHAR(40) NOT NULL,
  action_taken TEXT NOT NULL DEFAULT (''),
  vendor TEXT NOT NULL DEFAULT (''),
  status VARCHAR(20) NOT NULL DEFAULT 'open',
  resolved_at VARCHAR(40),
  cost DOUBLE NOT NULL DEFAULT 0,
  created_by BIGINT,
  updated_at VARCHAR(40) NOT NULL,
  UNIQUE(project_id, number),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(item_id) REFERENCES items(id) ON DELETE SET NULL,
  FOREIGN KEY(created_by) REFERENCES users(id))`,
	`CREATE TABLE contacts(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  kind VARCHAR(20) NOT NULL DEFAULT 'customer',
  name VARCHAR(255) NOT NULL,
  phone TEXT NOT NULL DEFAULT (''),
  email TEXT NOT NULL DEFAULT (''),
  address TEXT NOT NULL DEFAULT (''),
  tax_id TEXT NOT NULL DEFAULT (''),
  notes TEXT NOT NULL DEFAULT (''),
  archived TINYINT NOT NULL DEFAULT 0,
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE)`,
	`CREATE TABLE invoices(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  kind VARCHAR(20) NOT NULL,
  number VARCHAR(40) NOT NULL DEFAULT '',
  contact_id BIGINT,
  date VARCHAR(20) NOT NULL,
  due_date VARCHAR(20) NOT NULL DEFAULT '',
  status VARCHAR(20) NOT NULL DEFAULT 'draft',
  location_id BIGINT,
  reference TEXT NOT NULL DEFAULT (''),
  notes TEXT NOT NULL DEFAULT (''),
  discount DOUBLE NOT NULL DEFAULT 0,
  tax_rate DOUBLE NOT NULL DEFAULT 0,
  created_by BIGINT,
  created_at VARCHAR(40) NOT NULL,
  issued_at VARCHAR(40),
  paid_at VARCHAR(40),
  INDEX invoices_project(project_id, kind, id),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE,
  FOREIGN KEY(contact_id) REFERENCES contacts(id),
  FOREIGN KEY(location_id) REFERENCES locations(id),
  FOREIGN KEY(created_by) REFERENCES users(id))`,
	`CREATE TABLE invoice_lines(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  invoice_id BIGINT NOT NULL,
  item_id BIGINT,
  description TEXT NOT NULL,
  qty DOUBLE NOT NULL,
  unit_price DOUBLE NOT NULL,
  position INT NOT NULL DEFAULT 0,
  FOREIGN KEY(invoice_id) REFERENCES invoices(id) ON DELETE CASCADE,
  FOREIGN KEY(item_id) REFERENCES items(id))`,
	mysqlSecurityQuestions,
}

const mysqlSecurityQuestions = `CREATE TABLE security_questions(
  user_id BIGINT NOT NULL,
  position INT NOT NULL,
  question TEXT NOT NULL,
  answer_hash VARCHAR(255) NOT NULL,
  PRIMARY KEY(user_id, position),
  FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE)`

// Employees: people who hold the company's equipment but don't sign in to Stockroom.
const mysqlEmployees = `CREATE TABLE employees(
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  project_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL,
  code VARCHAR(100) NOT NULL DEFAULT '',
  phone VARCHAR(100) NOT NULL DEFAULT '',
  email VARCHAR(255) NOT NULL DEFAULT '',
  department VARCHAR(255) NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT (''),
  archived TINYINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  INDEX employees_name(project_id, name),
  FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE)`

const mysqlTableOpts = ` ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`

// mysqlUpgrades[v] upgrades a MySQL database from version v to v+1. Every SQLite migration added
// after the first MySQL release needs a matching entry here.
var mysqlUpgrades = map[int][]string{
	2: {mysqlSecurityQuestions + mysqlTableOpts},
	3: {"ALTER TABLE projects ADD COLUMN features_off TEXT NOT NULL DEFAULT ('[]')",
		"ALTER TABLE projects ADD COLUMN kind_labels TEXT NOT NULL DEFAULT ('{}')"},
	4: {mysqlEmployees + mysqlTableOpts,
		"ALTER TABLE items ADD COLUMN employee_id BIGINT",
		"ALTER TABLE items ADD CONSTRAINT items_employee FOREIGN KEY(employee_id) REFERENCES employees(id) ON DELETE SET NULL"},
}

func migrateMySQL(db *DB) error {
	if _, err := db.DB.Exec(`CREATE TABLE IF NOT EXISTS stockroom_schema(version INT NOT NULL) ENGINE=InnoDB`); err != nil {
		return fmt.Errorf("can't create tables (does the database user have CREATE permission?): %w", err)
	}
	var version int
	if err := db.DB.QueryRow(`SELECT version FROM stockroom_schema`).Scan(&version); err == sql.ErrNoRows {
		var tables int
		db.DB.QueryRow(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='items'`).Scan(&tables)
		if tables > 0 {
			return errors.New("this MySQL database already has tables that Stockroom didn't create; use an empty database")
		}
		for _, stmt := range mysqlSchema {
			if _, err := db.DB.Exec(stmt + ` ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`); err != nil {
				return fmt.Errorf("creating tables: %w (Stockroom needs MySQL 8.0.13+ or MariaDB 10.2+)", err)
			}
		}
		_, err := db.DB.Exec(`INSERT INTO stockroom_schema(version) VALUES(?)`, len(migrations))
		return err
	} else if err != nil {
		return err
	}
	for ; version < len(migrations); version++ {
		steps, ok := mysqlUpgrades[version]
		if !ok {
			return fmt.Errorf("this MySQL database is at version %d and there's no upgrade to %d", version, version+1)
		}
		for _, stmt := range steps {
			if _, err := db.DB.Exec(stmt); err != nil {
				return fmt.Errorf("upgrading the database to version %d: %w", version+1, err)
			}
		}
		if _, err := db.DB.Exec(`UPDATE stockroom_schema SET version=?`, version+1); err != nil {
			return err
		}
	}
	if version > len(migrations) {
		return fmt.Errorf("this database was made by a newer Stockroom (version %d); update Stockroom", version)
	}
	return nil
}
