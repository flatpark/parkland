package installs

import (
	"os"

	"github.com/flatpark/parkland/internal/keyfile"
)

// SandboxInfoPath is the file flatpak puts at the root of every sandbox.
const SandboxInfoPath = "/.flatpak-info"

// FlatpakVersion returns the host flatpak's version as recorded in a
// sandbox's info file ([Instance] flatpak-version, written by
// flatpak_run_add_app_info_args), which is how an app inside the sandbox
// learns which permissions the host understands.
func FlatpakVersion(infoPath string) (string, error) {
	data, err := os.ReadFile(infoPath)
	if err != nil {
		return "", err
	}
	kf, err := keyfile.Parse(data)
	if err != nil {
		return "", err
	}
	return kf.String("Instance", "flatpak-version")
}
