package diskuse

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// MountsUnder lists the mount points strictly below dir, read from a
// mountinfo file (/proc/self/mountinfo). In a sandbox flatpak mounts the
// directories an app may reach through xdg-data/…, xdg-config/… inside
// its own ~/.var/app/<id>; measured there, they would count as its data.
func MountsUnder(mountinfo, dir string) []string {
	f, err := os.Open(mountinfo)
	if err != nil {
		return nil
	}
	defer f.Close()
	dir = filepath.Clean(dir)
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		mp := filepath.Clean(unescapeMount(fields[4]))
		rel, err := filepath.Rel(dir, mp)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || seen[mp] {
			continue
		}
		seen[mp] = true
		out = append(out, mp)
	}
	return out
}

// unescapeMount undoes mountinfo's octal escapes (\040 a space, …).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
