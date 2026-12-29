# The gate payload Parkland carries (internal/gatepayload): the
# release tarball gate-<version>-<arch>.tar.gz of
# github.com/flatpark/gate, checked against the sha256 below
# (its release's SHA256SUMS). `make payload` fetches it into data/ before
# the window is built; GATE_PAYLOAD=<tarball> uses a local one instead
# (development: ../gate/.build/dist/...). Keep the version the
# same as go.mod's github.com/flatpark/gate.
GATE_VERSION := 0.1.3
GATE_SHA256_x86_64 := 13571213fa4a402dc9d9c8463227114b253b3b542c2ba91519f8bcb545ba7648
GATE_SHA256_aarch64 := c76a22033b0075f2bc6e9b6320fe9fad39850266990eaf91a4974ccb7946f2d1
