package driverfix

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Xiaomi fastboot fix (optional, Settings only).
//
// Some Xiaomi/Redmi phones never enumerate in fastboot mode on
// Windows PCs with USB 3 controllers: the bootloader interface
// (USB\VID_18D1&PID_D00D) stalls during descriptor queries and
// fastboot.exe sees nothing, even with a correct driver. The
// long-standing community fix is three values under the
// per-device usbflags key that tell Windows to skip the
// container-ID and BOS descriptor queries for that device:
//
//	HKLM\SYSTEM\CurrentControlSet\Control\usbflags\18D1D00D0100
//	  osvc                     = 00 00
//	  SkipContainerIdQuery     = 01 00 00 00
//	  SkipBOSDescriptorQuery   = 01 00 00 00
//
// FlashKit applies exactly those values itself — no terminal,
// no manual registry editing — after backing up whatever the
// key held before to a timestamped .reg file, and offers a
// one-click restore of that backup. It also stages the signed
// Xiaomi USB driver package bundled with FlashKit (its INF
// lists the Xiaomi fastboot/adb hardware IDs directly, so
// Windows binds it without a manual assignment step).
//
// Nothing runs automatically: the fix is an explicit Settings
// action with a confirm dialog and one administrator prompt.

// xiaomiUsbflagsKey is the registry key (under HKLM) the fix
// writes to: usbflags entries are named VID+PID+revision.
const xiaomiUsbflagsKey = `SYSTEM\CurrentControlSet\Control\usbflags\18D1D00D0100`

// xiaomiUsbflagsDisplay is the full key path shown to users.
const xiaomiUsbflagsDisplay = `HKEY_LOCAL_MACHINE\` + xiaomiUsbflagsKey

// regBinaryType is REG_BINARY.
const regBinaryType = 3

// regValue is one registry value: name, type, raw bytes.
type regValue struct {
	Name string
	Type uint32
	Data []byte
}

// xiaomiFixValues are the three values the fix writes, byte
// for byte the known Xiaomi fastboot USB compatibility fix.
func xiaomiFixValues() []regValue {
	return []regValue{
		{Name: "osvc", Type: regBinaryType, Data: []byte{0x00, 0x00}},
		{Name: "SkipContainerIdQuery", Type: regBinaryType, Data: []byte{0x01, 0x00, 0x00, 0x00}},
		{Name: "SkipBOSDescriptorQuery", Type: regBinaryType, Data: []byte{0x01, 0x00, 0x00, 0x00}},
	}
}

// registryBackupName is the timestamped backup file name.
func registryBackupName(t time.Time) string {
	return "usbflags-18D1D00D0100-" + t.Format("20060102-150405") + ".reg"
}

// formatRegBackup renders the pre-fix state of the usbflags
// key as a standard .reg file the user could also import by
// hand. keyExists=false records that the key was absent, so a
// restore deletes the values the fix added instead of writing
// anything back. Only the three fix value names are recorded:
// the fix touches nothing else in the key, so the backup (and
// restore) must not either.
func formatRegBackup(keyExists bool, existing []regValue) string {
	var b strings.Builder
	b.WriteString("Windows Registry Editor Version 5.00\r\n\r\n")
	b.WriteString("; FlashKit backup of the Xiaomi fastboot USB compatibility key,\r\n")
	b.WriteString("; taken before applying the optional Xiaomi fastboot fix.\r\n")
	if !keyExists {
		b.WriteString("; The key did not exist before the fix.\r\n")
	}
	b.WriteString("[" + xiaomiUsbflagsDisplay + "]\r\n")
	if keyExists {
		byName := map[string]regValue{}
		for _, v := range existing {
			byName[strings.ToLower(v.Name)] = v
		}
		for _, fix := range xiaomiFixValues() {
			if v, ok := byName[strings.ToLower(fix.Name)]; ok {
				b.WriteString(formatRegValue(v) + "\r\n")
			} else {
				// Absent before the fix: the .reg deletion
				// form, so importing this file by hand also
				// restores the exact pre-fix state.
				b.WriteString(quoteRegName(fix.Name) + "=-\r\n")
			}
		}
	}
	return b.String()
}

// formatRegValue renders one value in .reg syntax.
func formatRegValue(v regValue) string {
	name := quoteRegName(v.Name)
	switch v.Type {
	case 1: // REG_SZ
		return name + "=" + quoteRegString(utf16ZToString(v.Data))
	case 4: // REG_DWORD
		var n uint32
		for i := 0; i < 4 && i < len(v.Data); i++ {
			n |= uint32(v.Data[i]) << (8 * i)
		}
		return fmt.Sprintf("%s=dword:%08x", name, n)
	case regBinaryType:
		return name + "=hex:" + hexBytes(v.Data)
	default:
		return fmt.Sprintf("%s=hex(%x):%s", name, v.Type, hexBytes(v.Data))
	}
}

func hexBytes(data []byte) string {
	parts := make([]string, len(data))
	for i, c := range data {
		parts[i] = fmt.Sprintf("%02x", c)
	}
	return strings.Join(parts, ",")
}

func quoteRegName(name string) string {
	if name == "" {
		return "@"
	}
	return quoteRegString(name)
}

func quoteRegString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}

// utf16ZToString decodes a NUL-terminated UTF-16LE registry
// string payload (REG_SZ raw bytes).
func utf16ZToString(data []byte) string {
	var runes []rune
	for i := 0; i+1 < len(data); i += 2 {
		u := uint16(data[i]) | uint16(data[i+1])<<8
		if u == 0 {
			break
		}
		runes = append(runes, rune(u))
	}
	return string(runes)
}

func stringToUTF16Z(s string) []byte {
	var out []byte
	for _, r := range s {
		out = append(out, byte(r), byte(r>>8))
	}
	return append(out, 0, 0)
}

// regBackup is the parsed pre-fix state from a backup file.
type regBackup struct {
	KeyExisted bool
	// Values holds the recorded values by lowercase name. A nil
	// entry (present in Deletes) means the value was absent
	// before the fix and must be deleted on restore.
	Values  map[string]regValue
	Deletes map[string]bool
}

// parseRegBackup parses a backup written by formatRegBackup.
// It also accepts the same file after a round trip through a
// text editor (LF endings, BOM).
func parseRegBackup(data string) (regBackup, error) {
	backup := regBackup{
		Values:  map[string]regValue{},
		Deletes: map[string]bool{},
	}
	data = strings.TrimPrefix(data, "\ufeff")
	if strings.Contains(data, "The key did not exist before the fix") {
		return backup, nil
	}
	inKey := false
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			inKey = strings.Contains(strings.ToLower(trimmed),
				strings.ToLower(xiaomiUsbflagsKey))
			if inKey {
				backup.KeyExisted = true
			}
			continue
		}
		if !inKey {
			continue
		}
		name, rest, err := splitRegLine(trimmed)
		if err != nil {
			return backup, err
		}
		lower := strings.ToLower(name)
		if rest == "-" {
			backup.Deletes[lower] = true
			continue
		}
		v, err := parseRegValueData(name, rest)
		if err != nil {
			return backup, err
		}
		backup.Values[lower] = v
	}
	if !backup.KeyExisted {
		return backup, fmt.Errorf("backup does not contain the %s key", xiaomiUsbflagsDisplay)
	}
	return backup, nil
}

// splitRegLine splits `"name"=data` (or `@=data`).
func splitRegLine(line string) (string, string, error) {
	if strings.HasPrefix(line, "@=") {
		return "", line[2:], nil
	}
	if !strings.HasPrefix(line, `"`) {
		return "", "", fmt.Errorf("unrecognised registry backup line: %q", line)
	}
	var name strings.Builder
	i := 1
	for i < len(line) {
		switch line[i] {
		case '\\':
			if i+1 < len(line) {
				name.WriteByte(line[i+1])
				i += 2
				continue
			}
			i++
		case '"':
			if i+1 < len(line) && line[i+1] == '=' {
				return name.String(), line[i+2:], nil
			}
			return "", "", fmt.Errorf("unrecognised registry backup line: %q", line)
		default:
			name.WriteByte(line[i])
			i++
		}
	}
	return "", "", fmt.Errorf("unrecognised registry backup line: %q", line)
}

// parseRegValueData parses the data half of a .reg value line.
func parseRegValueData(name, rest string) (regValue, error) {
	rest = strings.TrimSpace(rest)
	switch {
	case strings.HasPrefix(rest, `"`):
		// Quoted REG_SZ.
		var s strings.Builder
		for i := 1; i < len(rest); i++ {
			if rest[i] == '\\' && i+1 < len(rest) {
				s.WriteByte(rest[i+1])
				i++
				continue
			}
			if rest[i] == '"' {
				break
			}
			s.WriteByte(rest[i])
		}
		return regValue{Name: name, Type: 1, Data: stringToUTF16Z(s.String())}, nil
	case strings.HasPrefix(strings.ToLower(rest), "dword:"):
		n, err := strconv.ParseUint(rest[6:], 16, 32)
		if err != nil {
			return regValue{}, fmt.Errorf("bad dword in registry backup: %q", rest)
		}
		return regValue{Name: name, Type: 4, Data: []byte{
			byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}}, nil
	case strings.HasPrefix(strings.ToLower(rest), "hex"):
		typ := uint32(regBinaryType)
		dataPart := rest[3:]
		if strings.HasPrefix(dataPart, "(") {
			end := strings.Index(dataPart, ")")
			if end < 0 {
				return regValue{}, fmt.Errorf("bad hex value in registry backup: %q", rest)
			}
			n, err := strconv.ParseUint(dataPart[1:end], 16, 32)
			if err != nil {
				return regValue{}, fmt.Errorf("bad hex type in registry backup: %q", rest)
			}
			typ = uint32(n)
			dataPart = dataPart[end+1:]
		}
		dataPart = strings.TrimPrefix(dataPart, ":")
		dataPart = strings.ReplaceAll(dataPart, ",", "")
		dataPart = strings.TrimSpace(dataPart)
		if dataPart == "" {
			return regValue{Name: name, Type: typ}, nil
		}
		raw, err := hex.DecodeString(dataPart)
		if err != nil {
			return regValue{}, fmt.Errorf("bad hex data in registry backup: %q", rest)
		}
		return regValue{Name: name, Type: typ, Data: raw}, nil
	}
	return regValue{}, fmt.Errorf("unrecognised registry backup value: %q", rest)
}

// restorePlan is what a restore must do to return the key to
// its pre-fix state: values to write back and value names to
// delete. Only the three fix names are ever touched.
type restorePlan struct {
	Write  []regValue
	Delete []string
}

func planRestore(backup regBackup) restorePlan {
	var plan restorePlan
	for _, fix := range xiaomiFixValues() {
		lower := strings.ToLower(fix.Name)
		if v, ok := backup.Values[lower]; ok {
			plan.Write = append(plan.Write, v)
		} else {
			// Absent before the fix (or the whole key was):
			// delete what the fix added.
			plan.Delete = append(plan.Delete, fix.Name)
		}
	}
	sort.Slice(plan.Write, func(i, j int) bool {
		return plan.Write[i].Name < plan.Write[j].Name
	})
	return plan
}

// xiaomiFixApplied reports whether existing values already
// match the fix exactly (so a second run can say so instead of
// backing up the fixed state over the original).
func xiaomiFixApplied(existing []regValue) bool {
	byName := map[string]regValue{}
	for _, v := range existing {
		byName[strings.ToLower(v.Name)] = v
	}
	for _, fix := range xiaomiFixValues() {
		v, ok := byName[strings.ToLower(fix.Name)]
		if !ok || v.Type != fix.Type || string(v.Data) != string(fix.Data) {
			return false
		}
	}
	return true
}

// latestRegistryBackup picks the newest backup file name from
// a directory listing (names embed a sortable timestamp).
func latestRegistryBackup(names []string) string {
	latest := ""
	for _, name := range names {
		if strings.HasPrefix(name, "usbflags-18D1D00D0100-") &&
			strings.HasSuffix(name, ".reg") && name > latest {
			latest = name
		}
	}
	return latest
}
