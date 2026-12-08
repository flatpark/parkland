# The flatpark-spawn payload Parkland carries (internal/spawnpayload): the
# release tarball flatpark-spawn-<version>-<arch>.tar.gz of
# github.com/flatpark/flatpark-spawn, checked against the sha256 below
# (its release's SHA256SUMS). `make payload` fetches it into data/ before
# the window is built; SPAWN_PAYLOAD=<tarball> uses a local one instead
# (development: ../flatpark-spawn/.build/dist/...). Keep the version the
# same as go.mod's github.com/flatpark/flatpark-spawn.
SPAWN_VERSION := 0.4.0
SPAWN_SHA256_x86_64 := e64c18d56919433919446843add50cfab29648c18e4a049cbda6e5e047b3e77f
SPAWN_SHA256_aarch64 := fd2907941749bbaab188ad2b9e3069998ccdea06e3c54b6b5a7b9714266b4d51
