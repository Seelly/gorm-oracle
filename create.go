package oracle

import (
	"bytes"
	"context"
	"database/sql"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/seelly/gorm-oracle/clauses"
)

type execContexter interface {
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

func hasAllPrimaryKeys(cols []clause.Column, primaryFields []*schema.Field) bool {
	if len(primaryFields) == 0 {
		return false
	}
	present := make(map[string]struct{}, len(cols))
	for _, c := range cols {
		present[c.Name] = struct{}{}
	}
	for _, pf := range primaryFields {
		if _, ok := present[pf.DBName]; !ok {
			return false
		}
	}
	return true
}

func normalizeValue(val interface{}) interface{} {
	if b, ok := val.(bool); ok {
		if b {
			return 1
		}
		return 0
	}
	return val
}

func dummyTableName(d gorm.Dialector) string {
	switch v := d.(type) {
	case Dialector:
		return v.DummyTableName()
	case *Dialector:
		if v != nil {
			return v.DummyTableName()
		}
	}
	return "DUAL"
}

func Create(db *gorm.DB) {
	stmt := db.Statement
	if stmt == nil || stmt.Schema == nil {
		return
	}
	sch := stmt.Schema
	boundVars := make(map[string]int)

	hasDefaultValues := len(sch.FieldsWithDefaultDBValue) > 0

	if !stmt.Unscoped {
		for _, c := range sch.CreateClauses {
			stmt.AddClause(c)
		}
	}

	if stmt.SQL.String() != "" {
		return
	}

	values := callbacks.ConvertToCreateValues(stmt)
	if len(values.Values) == 0 {
		return
	}

	onConflict, hasConflict := stmt.Clauses["ON CONFLICT"].Expression.(clause.OnConflict)
	useMerge := hasConflict && hasAllPrimaryKeys(values.Columns, sch.PrimaryFields)
	if useMerge {
		selectCols := make([]clause.Column, len(values.Columns))
		for i, column := range values.Columns {
			buf := bytes.NewBufferString("")
			stmt.Vars = append(stmt.Vars, normalizeValue(values.Values[0][i]))
			stmt.BindVarTo(buf, stmt, nil)

			column.Alias = column.Name
			column.Name = buf.String()
			selectCols[i] = column
		}

		onExprs := make([]clause.Expression, len(sch.PrimaryFields))
		for i, field := range sch.PrimaryFields {
			onExprs[i] = clause.Eq{
				Column: clause.Column{Table: stmt.Table, Name: field.DBName},
				Value:  clause.Column{Table: clauses.MergeDefaultExcludeName(), Name: field.DBName},
			}
		}

		stmt.AddClauseIfNotExists(clauses.Merge{
			Table: clause.Table{Name: stmt.Table},
			Using: []clause.Interface{
				clause.Select{Columns: selectCols},
				clause.From{Tables: []clause.Table{{Name: dummyTableName(db.Dialector)}}},
			},
			On: onExprs,
		})

		clauseNames := []string{"MERGE"}
		if !onConflict.DoNothing && len(onConflict.DoUpdates) > 0 {
			stmt.AddClauseIfNotExists(clauses.WhenMatched{Set: onConflict.DoUpdates})
			clauseNames = append(clauseNames, "WHEN MATCHED")
		}
		stmt.AddClauseIfNotExists(clauses.WhenNotMatched{
			Values: clause.Values{
				Columns: values.Columns,
				Values:  [][]interface{}{values.Values[0]},
			},
		})
		clauseNames = append(clauseNames, "WHEN NOT MATCHED")

		stmt.Build(clauseNames...)
	} else {
		stmt.AddClauseIfNotExists(clause.Insert{Table: clause.Table{Name: stmt.Table}})
		stmt.AddClause(clause.Values{Columns: values.Columns, Values: [][]interface{}{values.Values[0]}})
		if hasDefaultValues {
			retCols := make([]clause.Column, len(sch.FieldsWithDefaultDBValue))
			for i, field := range sch.FieldsWithDefaultDBValue {
				retCols[i] = clause.Column{Name: field.DBName}
			}
			stmt.AddClauseIfNotExists(clause.Returning{Columns: retCols})
		}
		stmt.Build("INSERT", "VALUES", "RETURNING")
		if hasDefaultValues {
			stmt.WriteString(" INTO ")
			for idx, field := range sch.FieldsWithDefaultDBValue {
				if idx > 0 {
					stmt.WriteByte(',')
				}
				boundVars[field.Name] = len(stmt.Vars)
				stmt.AddVar(stmt, sql.Out{Dest: reflect.New(field.FieldType).Interface()})
			}
		}
	}

	if db.DryRun {
		return
	}

	var (
		execer  execContexter = stmt.ConnPool
		localTx *sql.Tx
		err     error
	)
	if len(values.Values) > 1 {
		if sqlDB, ok := stmt.ConnPool.(*sql.DB); ok {
			localTx, err = sqlDB.BeginTx(stmt.Context, nil)
			if err != nil {
				db.AddError(err)
				return
			}
			execer = localTx
		}
	}

	db.RowsAffected = 0
	sqlStr := stmt.SQL.String()
	// Save the base var slice so MERGE duplicate value placeholders stay aligned per row.
	rowVars := make([]interface{}, len(stmt.Vars))
	copy(rowVars, stmt.Vars)

	for idx, vals := range values.Values {
		for colIdx, val := range vals {
			val = normalizeValue(val)
			if colIdx < len(rowVars) {
				rowVars[colIdx] = val
			}
			if useMerge {
				// MERGE binds row values in USING SELECT (0..n-1) and again at the end in WHEN NOT MATCHED INSERT.
				mergeInsertOffset := len(rowVars) - len(vals)
				if mergeInsertOffset >= len(vals) {
					if target := mergeInsertOffset + colIdx; target < len(rowVars) {
						rowVars[target] = val
					}
				}
			}
		}

		if !useMerge && hasDefaultValues {
			for _, field := range sch.FieldsWithDefaultDBValue {
				if pos, ok := boundVars[field.Name]; ok && pos < len(rowVars) {
					rowVars[pos] = sql.Out{Dest: reflect.New(field.FieldType).Interface()}
				}
			}
		}

		result, execErr := execer.ExecContext(stmt.Context, sqlStr, rowVars...)
		if execErr != nil {
			if localTx != nil {
				_ = localTx.Rollback()
			}
			db.AddError(execErr)
			return
		}

		if n, raErr := result.RowsAffected(); raErr == nil {
			db.RowsAffected += n
		}

		insertTo := stmt.ReflectValue
		switch insertTo.Kind() {
		case reflect.Slice, reflect.Array:
			if idx < insertTo.Len() {
				insertTo = insertTo.Index(idx)
			}
		}

		if !useMerge && hasDefaultValues {
			for _, field := range sch.FieldsWithDefaultDBValue {
				pos, ok := boundVars[field.Name]
				if !ok || pos >= len(rowVars) {
					continue
				}
				out, ok := rowVars[pos].(sql.Out)
				if !ok {
					continue
				}
				if setErr := field.Set(stmt.Context, insertTo, out.Dest); setErr != nil {
					if localTx != nil {
						_ = localTx.Rollback()
					}
					db.AddError(setErr)
					return
				}
			}
		}
	}

	if localTx != nil {
		if commitErr := localTx.Commit(); commitErr != nil {
			db.AddError(commitErr)
		}
	}
}
