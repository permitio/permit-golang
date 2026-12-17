// This file names no Go module to build or import: .github holds no Go code. It is here so that
// the SDK's module zip, which every application that requires the SDK downloads, leaves out
// .github. The zip leaves out each directory that has a go.mod of its own, and nothing else
// keeps a directory out. Keep the module line alone: cicheck fails on any other line, and on a
// Go file under .github.
module example.com/permit-golang-ci
