`make payload` puts the gate release tarball here as
`gate.tar.gz` (not in git); `go:embed` carries it into the binary.
Without it the build works, and Parkland says it carries no payload.
