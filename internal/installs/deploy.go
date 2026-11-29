package installs

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// DeployData is what this package reads from a deploy file.
//
// The deploy file (<deploy dir>/deploy) is a serialised GVariant of type
// "(ssasta{sv})" — origin, commit, subpaths, installed size, metadata —
// FLATPAK_DEPLOY_DATA_GVARIANT_STRING in flatpak common/flatpak-dir-private.h,
// written by flatpak_dir_new_deploy_data and read through the
// var_deploy_data_* accessors (flatpak_deploy_data_get_origin, …_get_commit).
// Only the fixed leading fields are decoded; the metadata dictionary is not.
type DeployData struct {
	Origin        string
	Commit        string
	Subpaths      []string
	InstalledSize uint64
}

var errDeployFormat = errors.New("malformed deploy data")

// offsetSize is the GVariant framing offset width for a container of the
// given size.
func offsetSize(n int) int {
	switch {
	case n <= 0xff:
		return 1
	case n <= 0xffff:
		return 2
	case int64(n) <= 0xffffffff:
		return 4
	}
	return 8
}

func readOffset(b []byte, at, size int) int {
	switch size {
	case 1:
		return int(b[at])
	case 2:
		return int(binary.LittleEndian.Uint16(b[at:]))
	case 4:
		return int(binary.LittleEndian.Uint32(b[at:]))
	}
	return int(binary.LittleEndian.Uint64(b[at:]))
}

func gvString(b []byte) (string, error) {
	if len(b) == 0 || b[len(b)-1] != 0 {
		return "", errDeployFormat
	}
	for _, c := range b[:len(b)-1] {
		if c == 0 {
			return "", errDeployFormat
		}
	}
	return string(b[:len(b)-1]), nil
}

// gvStringArray decodes "as": strings back to back, each end recorded in
// the framing offsets at the end of the array.
func gvStringArray(b []byte) ([]string, error) {
	if len(b) == 0 {
		return nil, nil
	}
	osz := offsetSize(len(b))
	last := readOffset(b, len(b)-osz, osz)
	if last > len(b) || (len(b)-last)%osz != 0 {
		return nil, errDeployFormat
	}
	n := (len(b) - last) / osz
	var out []string
	start := 0
	for i := 0; i < n; i++ {
		end := readOffset(b, last+i*osz, osz)
		if end < start || end > last {
			return nil, errDeployFormat
		}
		s, err := gvString(b[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
		start = end
	}
	return out, nil
}

// ParseDeployData decodes the leading fields of a deploy file, in GVariant
// normal form (little endian, as flatpak writes it).
func ParseDeployData(b []byte) (DeployData, error) {
	var d DeployData
	n := len(b)
	osz := offsetSize(n)
	// Three variable-size members before the last one carry framing
	// offsets, stored at the end in reverse order.
	if n < 3*osz {
		return d, errDeployFormat
	}
	off := func(i int) int { return readOffset(b, n-(i+1)*osz, osz) }
	end0, end1, end2 := off(0), off(1), off(2)
	limit := n - 3*osz
	if !(0 < end0 && end0 <= end1 && end1 <= end2 && end2 <= limit) {
		return d, errDeployFormat
	}
	var err error
	if d.Origin, err = gvString(b[:end0]); err != nil {
		return d, fmt.Errorf("origin: %w", err)
	}
	if d.Commit, err = gvString(b[end0:end1]); err != nil {
		return d, fmt.Errorf("commit: %w", err)
	}
	if d.Subpaths, err = gvStringArray(b[end1:end2]); err != nil {
		return d, fmt.Errorf("subpaths: %w", err)
	}
	tStart := (end2 + 7) &^ 7
	if tStart+8 > limit {
		return d, errDeployFormat
	}
	// Installed size is big endian: GUINT64_TO_BE in flatpak_dir_new_deploy_data,
	// "installed_size: bigendian uint64" in data/flatpak-variants.gv.
	d.InstalledSize = binary.BigEndian.Uint64(b[tStart:])
	return d, nil
}
