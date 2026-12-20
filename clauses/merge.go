package clauses

import (
	"gorm.io/gorm/clause"
)

type Merge struct {
	Table clause.Table
	Using []clause.Interface
	On    []clause.Expression
}

func (merge Merge) Name() string {
	return "MERGE"
}

func MergeDefaultExcludeName() string {
	return "exclude"
}

// Build builds the MERGE INTO ... USING (...) exclude ON (...) clause.
func (merge Merge) Build(builder clause.Builder) {
	builder.WriteString("INTO ")
	if merge.Table.Name != "" {
		builder.WriteQuoted(merge.Table)
	} else {
		builder.WriteQuoted(clause.Table{Name: clause.CurrentTable})
	}
	builder.WriteString(" USING (")
	for idx, iface := range merge.Using {
		if idx > 0 {
			builder.WriteByte(' ')
		}
		builder.WriteString(iface.Name())
		builder.WriteByte(' ')
		iface.Build(builder)
	}
	builder.WriteString(") ")
	builder.WriteString(MergeDefaultExcludeName())
	builder.WriteString(" ON (")
	for idx, on := range merge.On {
		if idx > 0 {
			builder.WriteString(" AND ")
		}
		on.Build(builder)
	}
	builder.WriteByte(')')
}

// MergeClause merges merge clauses.
func (merge Merge) MergeClause(c *clause.Clause) {
	c.Name = merge.Name()
	c.Expression = merge
}
