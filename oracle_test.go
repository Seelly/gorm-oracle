package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

type nopConnector struct{}

func (nopConnector) Connect(context.Context) (driver.Conn, error) { return nopConn{}, nil }
func (nopConnector) Driver() driver.Driver                        { return nil }

type nopConn struct{}

func (nopConn) Prepare(string) (driver.Stmt, error) { return nil, nil }
func (nopConn) Close() error                        { return nil }
func (nopConn) Begin() (driver.Tx, error)           { return nopTx{}, nil }

type nopTx struct{}

func (nopTx) Commit() error   { return nil }
func (nopTx) Rollback() error { return nil }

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

func newDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(New(Config{Conn: sql.OpenDB(nopConnector{})}), &gorm.Config{
		DryRun:                 true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("failed to open dry-run gorm db: %v", err)
	}
	return db
}

func TestBuildUrl(t *testing.T) {
	url := BuildUrl("127.0.0.1", 1521, "ORCL", "user", "p#ass", map[string]string{"SSL": "false"})
	if !strings.HasPrefix(url, "oracle://") {
		t.Fatalf("unexpected url scheme: %s", url)
	}
	if !strings.Contains(url, "p%23ass") {
		t.Fatalf("expected # in password to be escaped, got: %s", url)
	}
	if !strings.Contains(url, "SSL=false") {
		t.Fatalf("expected option SSL=false in url, got: %s", url)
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
		if !strings.Contains(sqlStr, "OFFSET 20 ROWS") {
			t.Fatalf("expected OFFSET 20 ROWS, got: %s", sqlStr)
		}
		if !strings.Contains(sqlStr, "FETCH NEXT 10 ROWS ONLY") {
			t.Fatalf("expected FETCH NEXT 10 ROWS ONLY, got: %s", sqlStr)
		}
	})

	t.Run("explicit order by preserved", func(t *testing.T) {
		sqlStr := db.Order("CREATE_AT DESC").Limit(5).Find(&[]testBean{}).Statement.SQL.String()
		if strings.Count(sqlStr, "ORDER BY") != 1 || !strings.Contains(sqlStr, "ORDER BY CREATE_AT DESC") {
			t.Fatalf("expected explicit ORDER BY preserved, got: %s", sqlStr)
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

	t.Run("or condition", func(t *testing.T) {
		sqlStr := db.Where("STATE = ?", "01").Or("STATE = ?", "02").Find(&[]testBean{}).Statement.SQL.String()
		if !strings.Contains(sqlStr, "OR") {
			t.Fatalf("expected OR in sql: %s", sqlStr)
		}
	})
}

func TestCreateDryRun(t *testing.T) {
	db := newDryRunDB(t)
	row := testBean{ID: "1", Field1: "f1", Field2: "f2", State: "01", CreateAt: time.Now()}
	sqlStr := db.Create(&row).Statement.SQL.String()
	if !strings.HasPrefix(sqlStr, "INSERT INTO TEST_BEAN") {
		t.Fatalf("unexpected insert sql: %s", sqlStr)
	}
	if !strings.Contains(sqlStr, "VALUES (:1,:2,:3,:4,:5)") {
		t.Fatalf("unexpected insert values sql: %s", sqlStr)
	}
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
		{"clob", &schema.Field{DataType: schema.String, Size: 2000}, "CLOB"},
		{"float", &schema.Field{DataType: schema.Float, Size: 64}, "FLOAT"},
		{"int", &schema.Field{DataType: schema.Int, Size: 64}, "INTEGER"},
		{"time not null", &schema.Field{DataType: schema.Time, NotNull: true}, "TIMESTAMP NOT NULL"},
		{"bytes", &schema.Field{DataType: schema.Bytes}, "BLOB"},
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
	if !IsReservedWord("order") || !IsReservedWord("ORDER") {
		t.Fatal("expected ORDER to be recognized as reserved word")
	}
	if IsReservedWord("TEST_BEAN") {
		t.Fatal("did not expect TEST_BEAN to be reserved word")
	}
}

func TestRewriteLimitOffsetOnlyNoPanic(t *testing.T) {
	db := newDryRunDB(t)
	stmt := db.Offset(10).Find(&[]testBean{}).Statement
	sqlStr := stmt.SQL.String()
	if !strings.Contains(sqlStr, "OFFSET 10 ROWS") {
		t.Fatalf("expected OFFSET 10 ROWS, got: %s", sqlStr)
	}
	if strings.Contains(sqlStr, "FETCH NEXT") {
		t.Fatalf("did not expect FETCH NEXT when limit is nil, got: %s", sqlStr)
	}
}

func TestRewriteWhereEmptyINNoPanic(t *testing.T) {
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
}

func TestCreateNilStatementAndEmptySliceNoPanic(t *testing.T) {
	db := newDryRunDB(t)

	// nil statement
	dbNil := &gorm.DB{Config: db.Config, Statement: nil}
	Create(dbNil)

	// empty slice via GORM returns ErrEmptySlice
	var rows []testBean
	if err := db.Create(&rows).Error; !errors.Is(err, gorm.ErrEmptySlice) {
		t.Fatalf("expected ErrEmptySlice, got: %v", err)
	}

	// direct Create callback with empty slice should return without panic
	tx := db.Session(&gorm.Session{DryRun: true})
	if err := tx.Statement.Parse(&testBean{}); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}
	tx.Statement.ReflectValue = reflect.ValueOf(rows)
	Create(tx)

	// ensure sql.Out import usage check stays minimal via interface test
	var _ sql.Out
}
