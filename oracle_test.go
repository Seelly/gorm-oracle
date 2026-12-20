package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	go_ora "github.com/sijms/go-ora/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

type recordedExec struct {
	query string
	args  []driver.NamedValue
}

type fakeState struct {
	execs      []recordedExec
	queries    []recordedExec
	nextCount  int64
	failOnExec int // 1-based exec index to fail, 0 for none
	committed  int
	rolledBack int
	begun      int
}

type fakeConnector struct{ state *fakeState }

func (c fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeConn{state: c.state}, nil
}
func (c fakeConnector) Driver() driver.Driver { return nil }

type fakeConn struct{ state *fakeState }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not implemented") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error) {
	c.state.begun++
	return &fakeTx{state: c.state}, nil
}
func (c *fakeConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.execs = append(c.state.execs, recordedExec{query: query, args: args})
	if c.state.failOnExec > 0 && len(c.state.execs) == c.state.failOnExec {
		return nil, errors.New("simulated exec error")
	}
	return driver.RowsAffected(1), nil
}
func (c *fakeConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.queries = append(c.state.queries, recordedExec{query: query, args: args})
	return &fakeCountRows{val: c.state.nextCount}, nil
}

type fakeTx struct{ state *fakeState }

func (t *fakeTx) Commit() error   { t.state.committed++; return nil }
func (t *fakeTx) Rollback() error { t.state.rolledBack++; return nil }

type fakeCountRows struct {
	val  int64
	done bool
}

func (r *fakeCountRows) Columns() []string { return []string{"CNT"} }
func (r *fakeCountRows) Close() error      { return nil }
func (r *fakeCountRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.val
	return nil
}

type testBean struct {
	ID       string    `gorm:"column:ID;not null;primaryKey;size:36"`
	Field1   string    `gorm:"column:FIELD1;size:255"`
	Field2   string    `gorm:"column:FIELD2;size:255"`
	State    string    `gorm:"column:STATE;size:2"`
	CreateAt time.Time `gorm:"column:CREATE_AT"`
}

func (testBean) TableName() string {
	return "TEST_BEAN"
}

func newFakeDB(t *testing.T, dryRun bool, state *fakeState) *gorm.DB {
	t.Helper()
	if state == nil {
		state = &fakeState{}
	}
	db, err := gorm.Open(New(Config{Conn: sql.OpenDB(fakeConnector{state: state})}), &gorm.Config{
		DryRun:                 dryRun,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("failed to open fake gorm db: %v", err)
	}
	return db
}

func newDryRunDB(t *testing.T) *gorm.DB {
	return newFakeDB(t, true, nil)
}

func TestBuildUrlDefaultsAndEscaping(t *testing.T) {
	callerOpts := map[string]string{"SSL": "false"}
	dsn := BuildUrl("127.0.0.1", 1521, "ORCL", "u@ser", "p#a@ss:1/2", callerOpts)

	if _, exists := callerOpts["CONNECT TIMEOUT"]; exists {
		t.Fatal("BuildUrl must not mutate caller options map")
	}
	cfg, err := go_ora.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("go_ora.ParseConfig failed on %q: %v", dsn, err)
	}
	if cfg.ConnectTimeout != 60*time.Second {
		t.Fatalf("expected default ConnectTimeout 60s, got %v", cfg.ConnectTimeout)
	}
	if cfg.Timeout != 0 {
		t.Fatalf("expected default Timeout 0, got %v", cfg.Timeout)
	}
	if cfg.UserID != "u@ser" {
		t.Fatalf("expected decoded user %q, got %q", "u@ser", cfg.UserID)
	}
	if cfg.DatabaseInfo.Password != "p#a@ss:1/2" {
		t.Fatalf("expected decoded password %q, got %q", "p#a@ss:1/2", cfg.DatabaseInfo.Password)
	}

	dsnCustom := BuildUrl("127.0.0.1", 1521, "ORCL", "user", "pass", map[string]string{
		"CONNECTION TIMEOUT": "15",
		"TIMEOUT":            "45",
	})
	cfgCustom, err := go_ora.ParseConfig(dsnCustom)
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}
	if cfgCustom.ConnectTimeout != 15*time.Second || cfgCustom.Timeout != 45*time.Second {
		t.Fatalf("expected custom timeouts 15s/45s, got %v/%v", cfgCustom.ConnectTimeout, cfgCustom.Timeout)
	}
}

func TestInitializePreservesDefaultStringSize(t *testing.T) {
	cfg := &Config{Conn: sql.OpenDB(fakeConnector{state: &fakeState{}}), DefaultStringSize: 256}
	_, err := gorm.Open(Dialector{Config: cfg}, &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	if cfg.DefaultStringSize != 256 {
		t.Fatalf("expected custom DefaultStringSize 256 preserved, got %d", cfg.DefaultStringSize)
	}

	cfgZero := &Config{Conn: sql.OpenDB(fakeConnector{state: &fakeState{}})}
	_, err = gorm.Open(Dialector{Config: cfgZero}, &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	if cfgZero.DefaultStringSize != 1024 {
		t.Fatalf("expected zero DefaultStringSize defaulted to 1024, got %d", cfgZero.DefaultStringSize)
	}
}

func TestBindVarAndExplain(t *testing.T) {
	db := newDryRunDB(t)
	stmt := db.Where("ID = ? AND STATE = ?", "abc", "01").Find(&[]testBean{}).Statement
	sqlStr := stmt.SQL.String()
	if !strings.Contains(sqlStr, ":1") || !strings.Contains(sqlStr, ":2") {
		t.Fatalf("expected :1 and :2 placeholders, got: %s", sqlStr)
	}
	explained := db.Dialector.Explain("SELECT * FROM TEST_BEAN WHERE ID = :1 AND FLAG = :2", "abc", true)
	if !strings.Contains(explained, "'abc'") || !strings.Contains(explained, "1") {
		t.Fatalf("unexpected explained sql: %s", explained)
	}
}

func TestQuoteToAndDefaultValueOf(t *testing.T) {
	d := Dialector{Config: &Config{}}
	cases := map[string]string{
		"ID":             "ID",
		"TEST_BEAN":      "TEST_BEAN",
		"ORDER":          `"ORDER"`,
		"order":          `"order"`,
		`"ORDER"`:        `"ORDER"`,
		"TEST_BEAN.USER": `TEST_BEAN."USER"`,
		"TEST_BEAN.*":    "TEST_BEAN.*",
	}
	for in, want := range cases {
		var b strings.Builder
		d.QuoteTo(&b, in)
		if got := b.String(); got != want {
			t.Fatalf("QuoteTo(%q) = %q, want %q", in, got, want)
		}
	}

	if expr, ok := d.DefaultValueOf(nil).(clause.Expr); !ok || expr.SQL != "DEFAULT" {
		t.Fatalf("unexpected DefaultValueOf: %#v", d.DefaultValueOf(nil))
	}
}

func TestRewriteLimit(t *testing.T) {
	db := newDryRunDB(t)

	t.Run("limit only", func(t *testing.T) {
		sqlStr := db.Limit(10).Find(&[]testBean{}).Statement.SQL.String()
		if !strings.Contains(sqlStr, "ORDER BY ID") {
			t.Fatalf("expected default ORDER BY ID, got: %s", sqlStr)
		}
		if !strings.Contains(sqlStr, "FETCH NEXT 10 ROWS ONLY") {
			t.Fatalf("expected FETCH NEXT 10 ROWS ONLY, got: %s", sqlStr)
		}
	})

	t.Run("offset and limit", func(t *testing.T) {
		sqlStr := db.Offset(20).Limit(10).Find(&[]testBean{}).Statement.SQL.String()
		if !strings.Contains(sqlStr, "OFFSET 20 ROWS") || !strings.Contains(sqlStr, "FETCH NEXT 10 ROWS ONLY") {
			t.Fatalf("unexpected pagination sql: %s", sqlStr)
		}
	})

	t.Run("offset only no panic", func(t *testing.T) {
		sqlStr := db.Offset(10).Find(&[]testBean{}).Statement.SQL.String()
		if !strings.Contains(sqlStr, "OFFSET 10 ROWS") || strings.Contains(sqlStr, "FETCH NEXT") {
			t.Fatalf("unexpected offset-only sql: %s", sqlStr)
		}
	})

	t.Run("explicit order by preserved", func(t *testing.T) {
		sqlStr := db.Order("CREATE_AT DESC").Limit(5).Find(&[]testBean{}).Statement.SQL.String()
		if strings.Count(sqlStr, "ORDER BY") != 1 || !strings.Contains(sqlStr, "ORDER BY CREATE_AT DESC") {
			t.Fatalf("expected explicit ORDER BY preserved, got: %s", sqlStr)
		}
	})

	t.Run("distinct skips auto order by", func(t *testing.T) {
		sqlStr := db.Distinct("STATE").Limit(5).Find(&[]testBean{}).Statement.SQL.String()
		if strings.Contains(sqlStr, "ORDER BY") {
			t.Fatalf("did not expect auto ORDER BY with DISTINCT, got: %s", sqlStr)
		}
	})

	t.Run("group by skips auto order by", func(t *testing.T) {
		sqlStr := db.Select("STATE").Group("STATE").Limit(5).Find(&[]testBean{}).Statement.SQL.String()
		if strings.Contains(sqlStr, "ORDER BY") {
			t.Fatalf("did not expect auto ORDER BY with GROUP BY, got: %s", sqlStr)
		}
	})
}

func TestRewriteWhere(t *testing.T) {
	db := newDryRunDB(t)

	t.Run("in multiple values", func(t *testing.T) {
		sqlStr := db.Where("ID IN ?", []string{"a", "b", "c"}).Find(&[]testBean{}).Statement.SQL.String()
		if !strings.Contains(sqlStr, "ID IN (:1,:2,:3)") {
			t.Fatalf("unexpected IN sql: %s", sqlStr)
		}
	})

	t.Run("in over 1000 values chunked", func(t *testing.T) {
		ids := make([]string, 1005)
		for i := range ids {
			ids[i] = "id"
		}
		stmt := db.Where("ID IN ?", ids).Find(&[]testBean{}).Statement
		sqlStr := stmt.SQL.String()
		if strings.Count(sqlStr, "ID IN (") != 2 || !strings.Contains(sqlStr, ") OR ID IN (") {
			t.Fatalf("expected 2 chunked IN clauses joined by OR, got: %s", sqlStr)
		}
		if len(stmt.Vars) != 1005 {
			t.Fatalf("expected 1005 bind vars, got %d", len(stmt.Vars))
		}
	})

	t.Run("word boundary avoids false parentheses", func(t *testing.T) {
		sqlStr := db.Where("ORDER_ID = ?", "1").Where("BRAND = ?", "x").Find(&[]testBean{}).Statement.SQL.String()
		if strings.Contains(sqlStr, "(ORDER_ID = :1)") || strings.Contains(sqlStr, "(BRAND = :2)") {
			t.Fatalf("did not expect false parentheses around ORDER_ID/BRAND, got: %s", sqlStr)
		}
	})

	t.Run("real and/or wrapped in parentheses", func(t *testing.T) {
		sqlStr := db.Where("STATE = ? AND FIELD1 = ?", "01", "a").Where("FIELD2 = ?", "b").Find(&[]testBean{}).Statement.SQL.String()
		if !strings.Contains(sqlStr, "(STATE = :1 AND FIELD1 = :2)") {
			t.Fatalf("expected compound expr wrapped in parentheses, got: %s", sqlStr)
		}
	})

	t.Run("empty IN no panic", func(t *testing.T) {
		d := Dialector{Config: &Config{}}
		stmt := &gorm.Statement{
			DB:      newDryRunDB(t),
			Clauses: map[string]clause.Clause{},
		}
		c := clause.Clause{
			Name: "WHERE",
			Expression: clause.Where{
				Exprs: []clause.Expression{
					clause.IN{Column: "ID", Values: nil},
				},
			},
		}
		d.RewriteWhere(c, stmt)
		if got := stmt.SQL.String(); !strings.Contains(got, "IN (NULL)") {
			t.Fatalf("expected IN (NULL), got: %s", got)
		}
	})
}

func TestCreateAndMerge(t *testing.T) {
	db := newDryRunDB(t)

	t.Run("insert dry run", func(t *testing.T) {
		row := testBean{ID: "1", Field1: "f1", Field2: "f2", State: "01", CreateAt: time.Now()}
		sqlStr := db.Create(&row).Statement.SQL.String()
		if !strings.HasPrefix(sqlStr, "INSERT INTO TEST_BEAN") || !strings.Contains(sqlStr, "VALUES (:1,:2,:3,:4,:5)") {
			t.Fatalf("unexpected insert sql: %s", sqlStr)
		}
	})

	t.Run("on conflict do updates emits valid merge", func(t *testing.T) {
		row := testBean{ID: "1", Field1: "f1", Field2: "f2", State: "01", CreateAt: time.Now()}
		stmt := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "ID"}},
			DoUpdates: clause.AssignmentColumns([]string{"FIELD1", "STATE"}),
		}).Create(&row).Statement
		sqlStr := stmt.SQL.String()
		if !strings.HasPrefix(sqlStr, "MERGE INTO TEST_BEAN USING (SELECT ") {
			t.Fatalf("expected MERGE INTO prefix, got: %s", sqlStr)
		}
		if !strings.Contains(sqlStr, "WHEN MATCHED THEN UPDATE SET ") {
			t.Fatalf("expected WHEN MATCHED THEN UPDATE SET, got: %s", sqlStr)
		}
		if !strings.Contains(sqlStr, "WHEN NOT MATCHED THEN INSERT ") {
			t.Fatalf("expected WHEN NOT MATCHED THEN INSERT, got: %s", sqlStr)
		}
	})

	t.Run("on conflict do nothing omits when matched", func(t *testing.T) {
		row := testBean{ID: "1", Field1: "f1", Field2: "f2", State: "01", CreateAt: time.Now()}
		sqlStr := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "ID"}},
			DoNothing: true,
		}).Create(&row).Statement.SQL.String()
		if strings.Contains(sqlStr, "WHEN MATCHED") {
			t.Fatalf("did not expect WHEN MATCHED for DoNothing, got: %s", sqlStr)
		}
		if !strings.Contains(sqlStr, "WHEN NOT MATCHED THEN INSERT ") {
			t.Fatalf("expected WHEN NOT MATCHED THEN INSERT, got: %s", sqlStr)
		}
	})

	t.Run("batch create accumulates rows affected and commits tx", func(t *testing.T) {
		state := &fakeState{}
		execDB := newFakeDB(t, false, state)
		rows := []testBean{
			{ID: "1", Field1: "a"},
			{ID: "2", Field1: "b"},
			{ID: "3", Field1: "c"},
		}
		tx := execDB.Create(&rows)
		if tx.Error != nil {
			t.Fatalf("unexpected error: %v", tx.Error)
		}
		if tx.RowsAffected != 3 {
			t.Fatalf("expected RowsAffected 3, got %d", tx.RowsAffected)
		}
		if state.begun != 1 || state.committed != 1 || state.rolledBack != 0 {
			t.Fatalf("expected 1 local tx commit, got begun=%d commit=%d rollback=%d", state.begun, state.committed, state.rolledBack)
		}
	})

	t.Run("batch create rolls back on failure", func(t *testing.T) {
		state := &fakeState{failOnExec: 2}
		execDB := newFakeDB(t, false, state)
		rows := []testBean{
			{ID: "1", Field1: "a"},
			{ID: "2", Field1: "b"},
		}
		tx := execDB.Create(&rows)
		if tx.Error == nil {
			t.Fatal("expected error on second row")
		}
		if state.begun != 1 || state.committed != 0 || state.rolledBack != 1 {
			t.Fatalf("expected rollback on failure, got begun=%d commit=%d rollback=%d", state.begun, state.committed, state.rolledBack)
		}
	})

	t.Run("nil statement and empty slice no panic", func(t *testing.T) {
		dbNil := &gorm.DB{Config: db.Config, Statement: nil}
		Create(dbNil)

		var rows []testBean
		if err := db.Create(&rows).Error; !errors.Is(err, gorm.ErrEmptySlice) {
			t.Fatalf("expected ErrEmptySlice, got: %v", err)
		}
		tx := db.Session(&gorm.Session{DryRun: true})
		if err := tx.Statement.Parse(&testBean{}); err != nil {
			t.Fatalf("failed to parse schema: %v", err)
		}
		tx.Statement.ReflectValue = reflect.ValueOf(rows)
		Create(tx)
	})
}

func TestDataTypeOf(t *testing.T) {
	d := Dialector{Config: &Config{DefaultStringSize: 1024}}
	cases := []struct {
		name string
		f    *schema.Field
		want string
	}{
		{"varchar", &schema.Field{DataType: schema.String, Size: 50}, "VARCHAR2(50)"},
		{"default string", &schema.Field{DataType: schema.String, Size: 0}, "VARCHAR2(1024)"},
		{"varchar 2000", &schema.Field{DataType: schema.String, Size: 2000}, "VARCHAR2(2000)"},
		{"varchar 4000", &schema.Field{DataType: schema.String, Size: 4000}, "VARCHAR2(4000)"},
		{"clob over 4000", &schema.Field{DataType: schema.String, Size: 4001}, "CLOB"},
		{"float", &schema.Field{DataType: schema.Float, Size: 64}, "FLOAT"},
		{"int zero size", &schema.Field{DataType: schema.Int, Size: 0}, "INTEGER"},
		{"int size 8", &schema.Field{DataType: schema.Int, Size: 8}, "SMALLINT"},
		{"int size 64", &schema.Field{DataType: schema.Int, Size: 64}, "INTEGER"},
		{"time not null", &schema.Field{DataType: schema.Time, NotNull: true}, "TIMESTAMP NOT NULL"},
		{"bytes", &schema.Field{DataType: schema.Bytes}, "BLOB"},
		{"custom omits inline comment", &schema.Field{
			DataType:    "NUMBER(10,2)",
			TagSettings: map[string]string{"DEFAULT": "0", "NOT NULL": "NOT NULL", "COMMENT": "'ignored'"},
		}, "NUMBER(10,2) DEFAULT 0 NOT NULL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := d.DataTypeOf(tc.f); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsReservedWord(t *testing.T) {
	for _, w := range []string{"order", "ORDER", "select", "table", "column", "index", "user", "comment", "default", "level"} {
		if !IsReservedWord(w) {
			t.Fatalf("expected %q to be reserved word", w)
		}
	}
	if IsReservedWord("TEST_BEAN") {
		t.Fatal("did not expect TEST_BEAN to be reserved word")
	}
}

func TestMigratorSQLAndDictNames(t *testing.T) {
	if got := oracleDictName("test_bean"); got != "TEST_BEAN" {
		t.Fatalf("expected TEST_BEAN, got %s", got)
	}
	if got := oracleDictName(`"MixedCase"`); got != "MixedCase" {
		t.Fatalf("expected MixedCase, got %s", got)
	}

	state := &fakeState{nextCount: 0}
	db := newFakeDB(t, false, state)
	m := db.Migrator()

	// AddColumn should run when column does NOT exist (nextCount = 0)
	if err := m.AddColumn(&testBean{}, "Field1"); err != nil {
		t.Fatalf("AddColumn failed: %v", err)
	}
	if len(state.execs) != 1 || !strings.HasPrefix(state.execs[0].query, "ALTER TABLE TEST_BEAN ADD FIELD1 ") {
		t.Fatalf("unexpected AddColumn execs: %+v", state.execs)
	}

	// AddColumn should skip when column already exists (nextCount = 1)
	state.nextCount = 1
	if err := m.AddColumn(&testBean{}, "Field1"); err != nil {
		t.Fatalf("AddColumn existing failed: %v", err)
	}
	if len(state.execs) != 1 {
		t.Fatalf("expected AddColumn to skip existing column, execs: %+v", state.execs)
	}

	// AddColumn unknown field prints real field name (not <nil>)
	state.nextCount = 0
	if err := m.AddColumn(&testBean{}, "NoSuchField"); err == nil || !strings.Contains(err.Error(), "NoSuchField") {
		t.Fatalf("expected error mentioning NoSuchField, got: %v", err)
	}

	// RenameTable uses ALTER TABLE ... RENAME TO ...
	state.execs = nil
	state.nextCount = 1
	if err := m.RenameTable("old_tbl", "new_tbl"); err != nil {
		t.Fatalf("RenameTable failed: %v", err)
	}
	if len(state.execs) != 1 || state.execs[0].query != "ALTER TABLE old_tbl RENAME TO new_tbl" {
		t.Fatalf("unexpected RenameTable sql: %+v", state.execs)
	}

	// DropColumn uses DROP COLUMN
	state.execs = nil
	if err := m.DropColumn(&testBean{}, "Field1"); err != nil {
		t.Fatalf("DropColumn failed: %v", err)
	}
	if len(state.execs) != 1 || state.execs[0].query != "ALTER TABLE TEST_BEAN DROP COLUMN FIELD1" {
		t.Fatalf("unexpected DropColumn sql: %+v", state.execs)
	}

	// DropConstraint uses DROP CONSTRAINT
	state.execs = nil
	if err := m.DropConstraint(&testBean{}, "CHK_STATE"); err != nil {
		t.Fatalf("DropConstraint failed: %v", err)
	}
	if len(state.execs) != 1 || state.execs[0].query != "ALTER TABLE TEST_BEAN DROP CONSTRAINT CHK_STATE" {
		t.Fatalf("unexpected DropConstraint sql: %+v", state.execs)
	}

	// DropIndex passes single arg
	state.execs = nil
	if err := m.DropIndex(&testBean{}, "IDX_STATE"); err != nil {
		t.Fatalf("DropIndex failed: %v", err)
	}
	if len(state.execs) != 1 || state.execs[0].query != "DROP INDEX IDX_STATE" {
		t.Fatalf("unexpected DropIndex sql: %+v", state.execs)
	}

	// RenameIndex uses ALTER INDEX ... RENAME TO ... (no panic)
	state.execs = nil
	if err := m.RenameIndex(&testBean{}, "IDX_OLD", "IDX_NEW"); err != nil {
		t.Fatalf("RenameIndex failed: %v", err)
	}
	if len(state.execs) != 1 || state.execs[0].query != "ALTER INDEX IDX_OLD RENAME TO IDX_NEW" {
		t.Fatalf("unexpected RenameIndex sql: %+v", state.execs)
	}
}
