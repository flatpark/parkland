`make payload` puts the flatpark-spawn release tarball here as
`flatpark-spawn.tar.gz` (not in git); `go:embed` carries it into the binary.
Without it the build works, and Parkland says it carries no payload.
