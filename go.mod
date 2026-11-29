module github.com/flatpark/manager

go 1.27

require (
	github.com/flatpark/flatpark-spawn v0.0.0
	github.com/godbus/dbus/v5 v5.2.2
)

require (
	golang.org/x/sys v0.41.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/flatpark/flatpark-spawn => ../flatpark-spawn
