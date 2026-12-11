module github.com/bagusbpg/tenpo/temochi_impl

go 1.21.0

replace github.com/bagusbpg/tenpo/kikai/http => ../kikai/http
replace github.com/bagusbpg/tenpo/kikai/daemon => ../kikai/daemon
replace github.com/bagusbpg/tenpo/kikai/sql => ../kikai/sql

require (
	github.com/DATA-DOG/go-sqlmock v1.5.0
	github.com/bagusbpg/tenpo/kikai/daemon v0.1.5
	github.com/bagusbpg/tenpo/kikai/http v0.1.9
	github.com/bagusbpg/tenpo/kikai/log v0.1.4
	github.com/bagusbpg/tenpo/kikai/sql v0.1.1
	github.com/bagusbpg/tenpo/temochi v0.1.3
	github.com/go-playground/validator/v10 v10.16.0
	github.com/golang/mock v1.6.0
)

require (
	github.com/gabriel-vasile/mimetype v1.4.3 // indirect
	github.com/go-playground/locales v0.14.1 // indirect
	github.com/go-playground/universal-translator v0.18.1 // indirect
	github.com/google/uuid v1.5.0 // indirect
	github.com/julienschmidt/httprouter v1.3.0 // indirect
	github.com/leodido/go-urn v1.2.4 // indirect
	github.com/lib/pq v1.10.9 // indirect
	golang.org/x/crypto v0.16.0 // indirect
	golang.org/x/net v0.19.0 // indirect
	golang.org/x/sys v0.15.0 // indirect
	golang.org/x/text v0.14.0 // indirect
)
