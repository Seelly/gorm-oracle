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
    // BuildUrl 默认将 CONNECT TIMEOUT 设为 0（不超时），go-ora v2.9.0 默认 read timeout 也为 0。
    // 如需限制超时，可按需通过 options 显式传入：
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
- **Timeouts**: Both connect timeout (`BuildUrl` defaults `CONNECT TIMEOUT=0`) and read timeout (`go-ora` v2.9.0 default `0`) default to no timeout so callers decide explicitly.
- **Prepared statements**: Keep `PrepareStmt: false` in `gorm.Config` to avoid cursor sequence errors (`ORA-01002`).
- **Fixed in `v1.1.0`**:
  - Removed `.idea/` from git history, repaired `go.sum`, and added unit tests for both root and `clauses` packages.
  - Fixed panics (`RewriteLimit` nil limit, `RewriteWhere` empty `IN`, `Create` nil statement/empty slice, `*Dialector` type assertion).
  - Fixed `BuildUrl` special-character escaping (including `@`), `IN (...)` > 1000 chunking (`ORA-01795`), `MERGE` / `OnConflict`, `ReturningInto`, transactional batch `Create` with accumulated `RowsAffected`, `Migrator` Oracle SQL syntax & dictionary upper-casing, `QuoteTo` reserved-word quoting, and `DataTypeOf` / `DefaultValueOf` issues.
  - Removed unused `emirpasic/gods` and `thoas/go-funk` dependencies.
- **Remaining limitation**:
  - Pagination uses `OFFSET ... FETCH NEXT ... ROWS ONLY`, which requires Oracle 12c+.
- **New projects**: Consider evaluating [`github.com/godoes/gorm-oracle`](https://github.com/godoes/gorm-oracle), which is actively maintained.
