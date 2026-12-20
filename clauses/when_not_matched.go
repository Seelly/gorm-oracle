package clauses

import (
	"gorm.io/gorm/clause"
)

type WhenNotMatched struct {
	clause.Values
	Where clause.Where
}

func (w WhenNotMatched) Name() string {
	return "WHEN NOT MATCHED"
}

func (w WhenNotMatched) Build(builder clause.Builder) {
	if len(w.Columns) == 0 {
		return
	}
	if len(w.Values.Values) != 1 {
		panic("cannot insert more than one rows due to Oracle SQL language restriction")
	}

	builder.WriteString("THEN INSERT ")
	w.Values.Build(builder)

	if len(w.Where.Exprs) > 0 {
		builder.WriteByte(' ')
		builder.WriteString(w.Where.Name())
		builder.WriteByte(' ')
		w.Where.Build(builder)
	}
}

// MergeClause merges when not matched clauses.
func (w WhenNotMatched) MergeClause(c *clause.Clause) {
	c.Name = w.Name()
	c.Expression = w
}
