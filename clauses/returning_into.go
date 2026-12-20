package clauses

import (
	"gorm.io/gorm/clause"
)

type ReturningInto struct {
	Variables []clause.Column
	Into      []*clause.Values
}

func (r ReturningInto) Name() string {
	return "RETURNING"
}

func (r ReturningInto) Build(builder clause.Builder) {
	if len(r.Variables) == 0 {
		return
	}
	for idx, col := range r.Variables {
		if idx > 0 {
			builder.WriteByte(',')
		}
		builder.WriteQuoted(col)
	}
	if len(r.Into) == 0 {
		return
	}
	builder.WriteString(" INTO ")
	for idx, val := range r.Into {
		if idx > 0 {
			builder.WriteByte(',')
		}
		if val == nil {
			continue
		}
		for vIdx, row := range val.Values {
			if vIdx > 0 {
				builder.WriteByte(',')
			}
			builder.AddVar(builder, row...)
		}
	}
}

func (r ReturningInto) MergeClause(c *clause.Clause) {
	c.Name = r.Name()
	c.Expression = r
}
