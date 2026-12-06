package app

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// OpenDB opens (or creates) the SQLite database at path and brings its schema up to date.
func OpenDB(path string) (*DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection keeps SQLite writes simple and safe. Plenty for a team-sized inventory.
	db.SetMaxOpenConns(1)
	d := &DB{db, "sqlite"}
	if err := migrate(d); err != nil {
		db.Close()
		return nil, err
	}
	return d, nil
}

var migrations = []string{
	// v1: initial schema
	`
CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);

CREATE TABLE users(
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  name TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  is_owner INTEGER NOT NULL DEFAULT 0,
  active INTEGER NOT NULL DEFAULT 1,
  perms TEXT NOT NULL DEFAULT '{}',
  locations TEXT NOT NULL DEFAULT '[]',
  must_change_pw INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  last_login TEXT
);

CREATE TABLE sessions(
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL
);

CREATE TABLE categories(
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  fields TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE locations(
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  description TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE items(
  id INTEGER PRIMARY KEY,
  sku TEXT UNIQUE COLLATE NOCASE,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
  unit TEXT NOT NULL DEFAULT 'pcs',
  barcode TEXT NOT NULL DEFAULT '',
  cost REAL NOT NULL DEFAULT 0,
  price REAL NOT NULL DEFAULT 0,
  reorder_level REAL NOT NULL DEFAULT 0,
  custom TEXT NOT NULL DEFAULT '{}',
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX items_name ON items(name);
CREATE INDEX items_barcode ON items(barcode);

CREATE TABLE stock(
  item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  location_id INTEGER NOT NULL REFERENCES locations(id),
  qty REAL NOT NULL DEFAULT 0,
  PRIMARY KEY(item_id, location_id)
);

CREATE TABLE movements(
  id INTEGER PRIMARY KEY,
  item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  type TEXT NOT NULL,
  from_location INTEGER REFERENCES locations(id),
  to_location INTEGER REFERENCES locations(id),
  qty REAL NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  reference TEXT NOT NULL DEFAULT '',
  user_id INTEGER REFERENCES users(id),
  approved_by INTEGER REFERENCES users(id),
  created_at TEXT NOT NULL
);
CREATE INDEX movements_item ON movements(item_id, id);
CREATE INDEX movements_created ON movements(created_at);

CREATE TABLE requests(
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  action TEXT NOT NULL,
  summary TEXT NOT NULL,
  payload TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  reviewer_id INTEGER REFERENCES users(id),
  review_note TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  reviewed_at TEXT
);
CREATE INDEX requests_status ON requests(status, id);

CREATE TABLE audit(
  id INTEGER PRIMARY KEY,
  user_id INTEGER REFERENCES users(id),
  action TEXT NOT NULL,
  entity TEXT NOT NULL DEFAULT '',
  entity_id INTEGER,
  details TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX audit_created ON audit(id);
`,
	// v2: projects (separate inventories), asset tracking, sites with departments,
	// fault tickets, contacts and invoices, per-project access.
	`
CREATE TABLE projects(
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  currency TEXT NOT NULL DEFAULT 'USD',
  allow_negative INTEGER NOT NULL DEFAULT 0,
  address TEXT NOT NULL DEFAULT '',
  phone TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  tax_id TEXT NOT NULL DEFAULT '',
  tax_rate REAL NOT NULL DEFAULT 0,
  invoice_footer TEXT NOT NULL DEFAULT '',
  logo BLOB,
  logo_type TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
INSERT INTO projects(id,name,currency,allow_negative,created_at)
  SELECT 1,
    COALESCE((SELECT value FROM settings WHERE key='company'),'My Business'),
    COALESCE((SELECT value FROM settings WHERE key='currency'),'USD'),
    COALESCE((SELECT value FROM settings WHERE key='allow_negative'),'0')+0,
    strftime('%Y-%m-%dT%H:%M:%SZ','now')
  WHERE EXISTS(SELECT 1 FROM users) OR EXISTS(SELECT 1 FROM items) OR EXISTS(SELECT 1 FROM locations);

CREATE TABLE project_members(
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role TEXT NOT NULL DEFAULT 'member',
  perms TEXT NOT NULL DEFAULT '{}',
  locations TEXT NOT NULL DEFAULT '[]',
  categories TEXT NOT NULL DEFAULT '[]',
  hidden TEXT NOT NULL DEFAULT '[]',
  own_only INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  PRIMARY KEY(project_id, user_id)
);
INSERT INTO project_members(project_id,user_id,perms,locations,created_at)
  SELECT 1, id, perms, locations, created_at FROM users WHERE is_owner=0 AND EXISTS(SELECT 1 FROM projects WHERE id=1);

CREATE TABLE categories_new(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE,
  kind TEXT NOT NULL DEFAULT 'stock',
  fields TEXT NOT NULL DEFAULT '[]',
  UNIQUE(project_id, name)
);
INSERT INTO categories_new(id,project_id,name,fields) SELECT id,1,name,fields FROM categories;
DROP TABLE categories;
ALTER TABLE categories_new RENAME TO categories;

CREATE TABLE locations_new(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  parent_id INTEGER REFERENCES locations(id),
  name TEXT NOT NULL COLLATE NOCASE,
  description TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0
);
INSERT INTO locations_new(id,project_id,name,description,archived) SELECT id,1,name,description,archived FROM locations;
DROP TABLE locations;
ALTER TABLE locations_new RENAME TO locations;
CREATE UNIQUE INDEX locations_unique ON locations(project_id, COALESCE(parent_id,0), name);

CREATE TABLE items_new(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  sku TEXT COLLATE NOCASE,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
  unit TEXT NOT NULL DEFAULT 'pcs',
  barcode TEXT NOT NULL DEFAULT '',
  cost REAL NOT NULL DEFAULT 0,
  price REAL NOT NULL DEFAULT 0,
  reorder_level REAL NOT NULL DEFAULT 0,
  custom TEXT NOT NULL DEFAULT '{}',
  -- asset tracking (one row = one physical thing)
  serial TEXT NOT NULL DEFAULT '',
  brand TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT '',
  condition TEXT NOT NULL DEFAULT '',
  fault TEXT NOT NULL DEFAULT '',
  fault_date TEXT NOT NULL DEFAULT '',
  assigned_to TEXT NOT NULL DEFAULT '',
  assigned_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
  purchase_date TEXT NOT NULL DEFAULT '',
  warranty_expiry TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(project_id, sku)
);
INSERT INTO items_new(id,project_id,sku,name,description,category_id,unit,barcode,cost,price,reorder_level,custom,archived,created_at,updated_at)
  SELECT id,1,sku,name,description,category_id,unit,barcode,cost,price,reorder_level,custom,archived,created_at,updated_at FROM items;
DROP TABLE items;
ALTER TABLE items_new RENAME TO items;
CREATE INDEX items_name ON items(project_id, name);
CREATE INDEX items_barcode ON items(barcode);
CREATE INDEX items_assigned ON items(assigned_user_id);

ALTER TABLE movements ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE;
UPDATE movements SET project_id=1;
CREATE INDEX movements_project ON movements(project_id, id);
ALTER TABLE requests ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE;
UPDATE requests SET project_id=1;
ALTER TABLE audit ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE;
UPDATE audit SET project_id=1 WHERE EXISTS(SELECT 1 FROM projects WHERE id=1);
CREATE INDEX audit_project ON audit(project_id, id);

CREATE TABLE tickets(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  number INTEGER NOT NULL,
  item_id INTEGER REFERENCES items(id) ON DELETE SET NULL,
  description TEXT NOT NULL,
  reported_by TEXT NOT NULL DEFAULT '',
  reported_at TEXT NOT NULL,
  action_taken TEXT NOT NULL DEFAULT '',
  vendor TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'open',
  resolved_at TEXT,
  cost REAL NOT NULL DEFAULT 0,
  created_by INTEGER REFERENCES users(id),
  updated_at TEXT NOT NULL,
  UNIQUE(project_id, number)
);

CREATE TABLE contacts(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT 'customer',
  name TEXT NOT NULL,
  phone TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  tax_id TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE invoices(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  number TEXT NOT NULL DEFAULT '',
  contact_id INTEGER REFERENCES contacts(id),
  date TEXT NOT NULL,
  due_date TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'draft',
  location_id INTEGER REFERENCES locations(id),
  reference TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  discount REAL NOT NULL DEFAULT 0,
  tax_rate REAL NOT NULL DEFAULT 0,
  created_by INTEGER REFERENCES users(id),
  created_at TEXT NOT NULL,
  issued_at TEXT,
  paid_at TEXT
);
CREATE INDEX invoices_project ON invoices(project_id, kind, id);

CREATE TABLE invoice_lines(
  id INTEGER PRIMARY KEY,
  invoice_id INTEGER NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
  item_id INTEGER REFERENCES items(id),
  description TEXT NOT NULL,
  qty REAL NOT NULL,
  unit_price REAL NOT NULL,
  position INTEGER NOT NULL DEFAULT 0
);
`,
	// v3: security questions, so people can set a new password themselves
	`
CREATE TABLE security_questions(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  question TEXT NOT NULL,
  answer_hash TEXT NOT NULL,
  PRIMARY KEY(user_id, position)
);
`,
	// v4: features a project can switch off, and its own names for the kinds of item
	`
ALTER TABLE projects ADD COLUMN features_off TEXT NOT NULL DEFAULT '[]';
ALTER TABLE projects ADD COLUMN kind_labels TEXT NOT NULL DEFAULT '{}';
`,
	// v5: employees, who hold equipment without signing in, and who has each asset
	`
CREATE TABLE employees(
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  code TEXT NOT NULL DEFAULT '',
  phone TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  department TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX employees_name ON employees(project_id, name);
ALTER TABLE items ADD COLUMN employee_id INTEGER REFERENCES employees(id) ON DELETE SET NULL;
CREATE INDEX items_employee ON items(employee_id);
`,
}

func migrate(db *DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version >= len(migrations) {
		return nil
	}
	// Table rebuilds need foreign keys off, or dropping a table would cascade into others.
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer db.Exec(`PRAGMA foreign_keys=ON`)
	for i := version; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		var bad int
		if rows, err := tx.Query(`PRAGMA foreign_key_check`); err == nil {
			for rows.Next() {
				bad++
			}
			rows.Close()
		}
		if bad > 0 {
			tx.Rollback()
			return fmt.Errorf("migration %d: %d broken references", i+1, bad)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// queryer is satisfied by both *sql.DB and *sql.Tx.
type queryer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func getSetting(q queryer, key, def string) string {
	var v string
	if err := q.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func setSetting(q queryer, key, value string) error {
	_, err := q.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// audit records who did what. projectID 0 means an install-wide action (people, projects).
func audit(q queryer, projectID, userID int64, action, entity string, entityID int64, details string) error {
	var pid any
	if projectID != 0 {
		pid = projectID
	}
	var eid any
	if entityID != 0 {
		eid = entityID
	}
	var uid any
	if userID != 0 {
		uid = userID
	}
	_, err := q.Exec(`INSERT INTO audit(project_id,user_id,action,entity,entity_id,details,created_at) VALUES(?,?,?,?,?,?,?)`,
		pid, uid, action, entity, eid, details, now())
	return err
}
