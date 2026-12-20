package clauses

import "gorm.io/gorm/clause"

// MaxINClauseValues is the Oracle ORA-01795 limit per IN expression (Oracle < 23ai).
const MaxINClauseValues = 1000

// IN Whether a value is within a set of values.
type IN struct {
	Column interface{}
	Values []interface{}
}

func (in IN) Build(builder clause.Builder) {
	if len(in.Values) == 0 {
		builder.WriteQuoted(in.Column)
		builder.WriteString(" IN (NULL)")
		return
	}
	if len(in.Values) == 1 {
		builder.WriteQuoted(in.Column)
		if _, ok := in.Column.([]clause.Column); ok {
			builder.WriteString(" = (")
			builder.AddVar(builder, in.Values...)
			builder.WriteByte(')')
		} else {
			builder.WriteString(" = ")
			builder.AddVar(builder, in.Values...)
		}
		return
	}
	if len(in.Values) <= MaxINClauseValues {
		builder.WriteQuoted(in.Column)
		builder.WriteString(" IN (")
		builder.AddVar(builder, in.Values...)
		builder.WriteByte(')')
		return
	}

	builder.WriteByte('(')
	for start := 0; start < len(in.Values); start += MaxINClauseValues {
		if start > 0 {
			builder.WriteString(" OR ")
		}
		end := start + MaxINClauseValues
		if end > len(in.Values) {
			end = len(in.Values)
		}
		builder.WriteQuoted(in.Column)
		builder.WriteString(" IN (")
		builder.AddVar(builder, in.Values[start:end]...)
		builder.WriteByte(')')
	}
	builder.WriteByte(')')
}
