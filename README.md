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
    // 建议显式配置超时参数（go-ora v2.9.0 默认 read timeout 为 0，connect timeout 默认 1 分钟）
    options := map[string]string{
        "CONNECTION TIMEOUT": "30",
        "TIMEOUT":            "30",
    }
    databaseURL := oracle.BuildUrl(server, port, service, user, password, options)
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
- **Timeouts (`go-ora` v2.9.0)**: Default `read timeout` changed to `0` (no timeout) and `connect timeout` defaults to 1 minute. Always set explicit timeout options in production.
- **Prepared statements**: Keep `PrepareStmt: false` in `gorm.Config` to avoid cursor sequence errors (`ORA-01002`).
- **Known limitations**:
  - `IN (...)` lists with more than 1000 items are not automatically split (`ORA-01795` on Oracle < 23ai).
  - `Migrator.RenameIndex` is not implemented (`panic("TODO")`), and `AutoMigrate` / `OnConflict` (`MERGE`) are not thoroughly validated for production use.
- **New projects**: Consider evaluating [`github.com/godoes/gorm-oracle`](https://github.com/godoes/gorm-oracle), which is actively maintained.
