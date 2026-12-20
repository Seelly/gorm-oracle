package clauses

import (
	"gorm.io/gorm/clause"
)

type WhenMatched struct {
	clause.Set
	Where, Delete clause.Where
}

func (w WhenMatched) Name() string {
	return "WHEN MATCHED"
}

func (w WhenMatched) Build(builder clause.Builder) {
	if len(w.Set) == 0 {
		return
	}
	builder.WriteString("THEN UPDATE SET ")
	w.Set.Build(builder)

	buildWhere := func(where clause.Where) {
		builder.WriteByte(' ')
		builder.WriteString(where.Name())
		builder.WriteByte(' ')
		where.Build(builder)
	}

	if len(w.Where.Exprs) > 0 {
		buildWhere(w.Where)
	}

	if len(w.Delete.Exprs) > 0 {
		builder.WriteString(" DELETE")
		buildWhere(w.Delete)
	}
}

// MergeClause merges when matched clauses.
func (w WhenMatched) MergeClause(c *clause.Clause) {
	c.Name = w.Name()
	c.Expression = w
}
