# The gate payload Parkland carries (internal/gatepayload): the
# release tarball gate-<version>-<arch>.tar.gz of
# github.com/flatpark/gate, checked against the sha256 below
# (its release's SHA256SUMS). `make payload` fetches it into data/ before
# the window is built; GATE_PAYLOAD=<tarball> uses a local one instead
# (development: ../gate/.build/dist/...). Keep the version the
# same as go.mod's github.com/flatpark/gate.
GATE_VERSION := 0.1.1
GATE_SHA256_x86_64 := fa7366a9c60e9bcf520b95425ee13b9ba3bc55ce26afe36e539a7fc9cb080efc
GATE_SHA256_aarch64 := 3183f84db76560ef1238fe6826712cd23de328a8df5d88854e3d496e795712cb
