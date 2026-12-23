# The gate payload Parkland carries (internal/gatepayload): the
# release tarball gate-<version>-<arch>.tar.gz of
# github.com/flatpark/gate, checked against the sha256 below
# (its release's SHA256SUMS). `make payload` fetches it into data/ before
# the window is built; GATE_PAYLOAD=<tarball> uses a local one instead
# (development: ../gate/.build/dist/...). Keep the version the
# same as go.mod's github.com/flatpark/gate.
GATE_VERSION := 0.1.0
GATE_SHA256_x86_64 := 229c2bc0a08463a7a688e0f8ea1a635dc013a19f929d79b5f024081cdb135101
GATE_SHA256_aarch64 := 884c8159f075d8155ca4da90535cdd35a62fda9b292216c8c90dd35b318a59f3
