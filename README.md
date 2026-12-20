# GORM Oracle driver
## Description

📍 A pure gorm driver for Oracle base on [sijms/go-ora](https://github.com/sijms/go-ora/), no Oracle client needed.

## Quick Start
### how to install 
```bash
go get github.com/seelly/gorm-oracle
```
### usage
```go
import (
    "gorm.io/gorm"
    oracle "github.com/seelly/gorm-oracle"
    "log"
)

//ORM bean
type TestBean struct {
	Id string `gorm:"column:ID;not null;primaryKey;size:36"`
	Field1 string `gorm:"column:FIELD1;size:255"`
	Field2 string `gorm:"column:FIELD2;size:255"`
	State string `gorm:"column:STATE;size:2"`
	CreateAt time.Time `gorm:"column:CREATE_AT"`
}

func main(){
    // 默认沿用 go-ora v2.9.0：连接超时（CONNECT TIMEOUT）60s，SQL 读取超时（TIMEOUT）0（不超时）。
    // 如需自定义超时，可通过 options 显式传入：
    // options := map[string]string{
    //     "CONNECT TIMEOUT": "30",
    //     "TIMEOUT":         "30",
    // }
    databaseURL := oracle.BuildUrl(server, port, service, user, password, nil)
    db, err := gorm.Open(oracle.Open(databaseURL), &gorm.Config{
        PrepareStmt: false,
    })
    if err != nil {
        log.Fatal(err)
    }
    // do something
}
```

## Notes & Known Limitations
- **Underlying driver**: `github.com/sijms/go-ora/v2 v2.9.0` (excludes known buggy versions `v2.8.8` / `v2.8.9`).
- **Timeouts**: Follows `go-ora` v2.9.0 defaults — TCP connect timeout (`CONNECT TIMEOUT`) is `60s`, read/SQL execution timeout (`TIMEOUT`) is `0` (no timeout). Override explicitly via `options` when needed.
- **Prepared statements**: Keep `PrepareStmt: false` in `gorm.Config` to avoid cursor sequence errors (`ORA-01002`).
- **Changes in `v1.1.1`**:
  - Restored `go-ora` default `60s` connect timeout in `BuildUrl` (instead of overriding `CONNECT TIMEOUT` to `0`).
- **Fixed in `v1.1.0`**:
  - Removed `.idea/` from git history, repaired `go.sum`, and added unit tests for both root and `clauses` packages.
  - Fixed panics (`RewriteLimit` nil limit, `RewriteWhere` empty `IN`, `Create` nil statement/empty slice, `*Dialector` type assertion).
  - Fixed `BuildUrl` special-character escaping (including `@`), `IN (...)` > 1000 chunking (`ORA-01795`), `MERGE` / `OnConflict`, `ReturningInto`, transactional batch `Create` with accumulated `RowsAffected`, `Migrator` Oracle SQL syntax & dictionary upper-casing, `QuoteTo` reserved-word quoting, and `DataTypeOf` / `DefaultValueOf` issues.
  - Removed unused `emirpasic/gods` and `thoas/go-funk` dependencies.
- **Remaining limitation**:
  - Pagination uses `OFFSET ... FETCH NEXT ... ROWS ONLY`, which requires Oracle 12c+.
- **New projects**: Consider evaluating [`github.com/godoes/gorm-oracle`](https://github.com/godoes/gorm-oracle), which is actively maintained.
