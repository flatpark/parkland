# The gate payload Parkland carries (internal/gatepayload): the
# release tarball gate-<version>-<arch>.tar.gz of
# github.com/flatpark/gate, checked against the sha256 below
# (its release's SHA256SUMS). `make payload` fetches it into data/ before
# the window is built; GATE_PAYLOAD=<tarball> uses a local one instead
# (development: ../gate/.build/dist/...). Keep the version the
# same as go.mod's github.com/flatpark/gate.
GATE_VERSION := 0.1.2
GATE_SHA256_x86_64 := a19a97b8dcf11589ee4b3b41e9365d108eb204a45770ab1ed4f982ad6b1b7539
GATE_SHA256_aarch64 := e51e65216be906866b3536b60ddec335277b9e87cf8307d27e2384acf932f403
