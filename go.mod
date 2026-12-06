module github.com/iwamot/pkgwhen

// The oldest Go release upstream still supports, which is also the oldest
// entry in the compatibility matrix (.github/workflows/compatibility.yml).
// This directive is what promises `go install` works there, so the two move
// together when a release leaves support. Raising it on its own would drop
// that promise, and — since GOTOOLCHAIN defaults to auto — leave the older
// matrix entry downloading the newer toolchain and testing it twice.
go 1.26

require github.com/aquasecurity/go-pep440-version v0.0.1

require (
	github.com/aquasecurity/go-version v0.0.1 // indirect
	golang.org/x/xerrors v0.0.0-20231012003039-104605ab7028 // indirect
)
