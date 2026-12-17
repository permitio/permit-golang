module github.com/permitio/permit-golang/v2/tools

go 1.26.0

toolchain go1.27.5

replace github.com/permitio/permit-golang/v2 => ../

tool (
	github.com/editorconfig-checker/editorconfig-checker/v4/cmd/editorconfig-checker
	golang.org/x/exp/cmd/apidiff
	golang.org/x/exp/cmd/gorelease
	golang.org/x/vuln/cmd/govulncheck
)

require (
	github.com/permitio/permit-golang/v2 v2.0.0-00010101000000-000000000000
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/mod v0.44.0
	golang.org/x/perf v0.0.0-20260929162123-406019bb8b68
)

require (
	github.com/aclements/go-moremath v0.0.0-20241023150245-c8bbc672ef66 // indirect
	github.com/editorconfig-checker/editorconfig-checker/v4 v4.0.2 // indirect
	github.com/editorconfig/editorconfig-core-go/v2 v2.6.5 // indirect
	github.com/gabriel-vasile/mimetype v1.4.16 // indirect
	github.com/gkampitakis/ciinfo v0.3.5 // indirect
	github.com/wlynxg/chardet v1.0.5 // indirect
	golang.org/x/exp v0.0.0-20261117202309-7a49493bfd90 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/telemetry v0.0.0-20261209163622-71384a4e5764 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/tools v0.54.0 // indirect
	golang.org/x/vuln v1.10.0 // indirect
	gopkg.in/ini.v1 v1.68.0 // indirect
)
