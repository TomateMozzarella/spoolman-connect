module github.com/tomatemozzarella/spoolman-connect

go 1.26.11

toolchain go1.26.12

require github.com/prusa3d/prusa-connect/sdk v0.1.0-beta.2

replace github.com/prusa3d/prusa-connect/sdk => ./.core/sdk

