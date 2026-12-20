module github.com/seelly/gorm-oracle

go 1.23

require (
	github.com/emirpasic/gods v1.18.1
	github.com/sijms/go-ora/v2 v2.9.0
	github.com/thoas/go-funk v0.9.2
	gorm.io/gorm v1.25.11
)

require (
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	golang.org/x/text v0.14.0 // indirect
)

exclude (
	github.com/sijms/go-ora/v2 v2.8.8 // ORA-03137: protocol violation
	github.com/sijms/go-ora/v2 v2.8.9 // known timeout bug
)
