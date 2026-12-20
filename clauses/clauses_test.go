package clauses

import (
	"strconv"
	"strings"
	"testing"

	"gorm.io/gorm/clause"
)

type testBuilder struct {
	strings.Builder
	vars []interface{}
}

func (b *testBuilder) WriteQuoted(field interface{}) {
	switch v := field.(type) {
	case clause.Column:
		if v.Table != "" {
			b.WriteString(v.Table)
			b.WriteByte('.')
		}
		b.WriteString(v.Name)
		if v.Alias != "" {
			b.WriteString(" AS ")
			b.WriteString(v.Alias)
		}
	case clause.Table:
		b.WriteString(v.Name)
	case string:
		b.WriteString(v)
	}
}

func (b *testBuilder) AddVar(w clause.Writer, vars ...interface{}) {
	for i, v := range vars {
		if i > 0 {
			w.WriteByte(',')
		}
		if col, ok := v.(clause.Column); ok {
			b.WriteQuoted(col)
			continue
		}
		b.vars = append(b.vars, v)
		w.WriteByte(':')
		w.WriteString(strconv.Itoa(len(b.vars)))
	}
}

func (b *testBuilder) AddError(err error) error { return err }

func TestMergeMultiOn(t *testing.T) {
	b := &testBuilder{}
	m := Merge{
		Table: clause.Table{Name: "T"},
		Using: []clause.Interface{
			clause.Select{Columns: []clause.Column{{Name: ":1", Alias: "ID"}}},
			clause.From{Tables: []clause.Table{{Name: "DUAL"}}},
		},
		On: []clause.Expression{
			clause.Eq{Column: clause.Column{Table: "T", Name: "A"}, Value: clause.Column{Table: "exclude", Name: "A"}},
			clause.Eq{Column: clause.Column{Table: "T", Name: "B"}, Value: clause.Column{Table: "exclude", Name: "B"}},
		},
	}
	b.WriteString(m.Name() + " ")
	m.Build(b)
	got := b.String()
	want := "MERGE INTO T USING (SELECT :1 AS ID FROM DUAL) exclude ON (T.A = exclude.A AND T.B = exclude.B)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWhenMatchedAndNotMatchedNoRecursion(t *testing.T) {
	b := &testBuilder{}
	wm := WhenMatched{
		Set: clause.Set{{Column: clause.Column{Name: "STATE"}, Value: "02"}},
	}
	b.WriteString(wm.Name() + " ")
	wm.Build(b)
	if got := b.String(); got != "WHEN MATCHED THEN UPDATE SET STATE=:1" {
		t.Fatalf("unexpected WhenMatched SQL: %q", got)
	}

	b2 := &testBuilder{}
	wnm := WhenNotMatched{
		Values: clause.Values{
			Columns: []clause.Column{{Name: "ID"}, {Name: "STATE"}},
			Values:  [][]interface{}{{"1", "01"}},
		},
	}
	b2.WriteString(wnm.Name() + " ")
	wnm.Build(b2)
	if got := b2.String(); got != "WHEN NOT MATCHED THEN INSERT (ID,STATE) VALUES (:1,:2)" {
		t.Fatalf("unexpected WhenNotMatched SQL: %q", got)
	}
}

func TestReturningInto(t *testing.T) {
	b := &testBuilder{}
	r := ReturningInto{
		Variables: []clause.Column{{Name: "ID"}},
		Into:      []*clause.Values{{Values: [][]interface{}{{"dest"}}}},
	}
	b.WriteString(r.Name() + " ")
	r.Build(b)
	if got := b.String(); got != "RETURNING ID INTO :1" {
		t.Fatalf("unexpected ReturningInto SQL: %q", got)
	}
}
