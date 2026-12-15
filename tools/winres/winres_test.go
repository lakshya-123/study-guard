package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"os"
	"testing"
	"unicode/utf16"
)

// walk reads one VERSIONINFO node back the way Windows does and returns key, value and children.
func walk(t *testing.T, b []byte) (key string, value []byte, typ uint16, kids [][]byte) {
	t.Helper()
	le := binary.LittleEndian
	n := int(le.Uint16(b))
	if n > len(b) || n < 6 {
		t.Fatalf("bad length %d of %d", n, len(b))
	}
	b = b[:n]
	vl := int(le.Uint16(b[2:]))
	typ = le.Uint16(b[4:])
	i := 6
	var u []uint16
	for ; ; i += 2 {
		c := le.Uint16(b[i:])
		if c == 0 {
			i += 2
			break
		}
		u = append(u, c)
	}
	key = string(utf16.Decode(u))
	i = (i + 3) &^ 3
	if typ == 1 {
		vl *= 2
	}
	value = b[i : i+vl]
	i = (i + vl + 3) &^ 3
	for i < n {
		cl := int(le.Uint16(b[i:]))
		kids = append(kids, b[i:i+cl])
		i = (i + cl + 3) &^ 3
	}
	return
}

func wstr(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func TestVersionInfoReadsBack(t *testing.T) {
	v, err := parseVersion("1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	b := versionInfo(v, [][2]string{{"FileVersion", "1.1.0"}, {"OriginalFilename", "StudyGuard.exe"}})
	key, fixed, _, kids := walk(t, b)
	if key != "VS_VERSION_INFO" || len(fixed) != 52 || len(kids) != 2 {
		t.Fatalf("root %q %d %d", key, len(fixed), len(kids))
	}
	le := binary.LittleEndian
	if le.Uint32(fixed) != 0xFEEF04BD || le.Uint32(fixed[8:]) != 1<<16|1 || le.Uint32(fixed[12:]) != 0 {
		t.Fatalf("fixed info %x", fixed)
	}
	key, _, _, tables := walk(t, kids[0])
	if key != "StringFileInfo" || len(tables) != 1 {
		t.Fatalf("string file info %q", key)
	}
	key, _, _, strs := walk(t, tables[0])
	if key != "040904B0" {
		t.Fatalf("table %q", key)
	}
	got := map[string]string{}
	for _, s := range strs {
		k, val, typ, _ := walk(t, s)
		if typ != 1 {
			t.Fatalf("%s: type %d", k, typ)
		}
		got[k] = wstr(val)
	}
	if got["FileVersion"] != "1.1.0" || got["OriginalFilename"] != "StudyGuard.exe" {
		t.Fatalf("strings %v", got)
	}
	key, _, _, vars := walk(t, kids[1])
	if key != "VarFileInfo" || len(vars) != 1 {
		t.Fatalf("var file info %q", key)
	}
	if key, val, _, _ := walk(t, vars[0]); key != "Translation" || le.Uint16(val) != 0x0409 || le.Uint16(val[2:]) != 1200 {
		t.Fatalf("translation %q %x", key, val)
	}
}

func TestBadVersion(t *testing.T) {
	for _, s := range []string{"", "1.x", "1.2.3.4.5", "70000"} {
		if _, err := parseVersion(s); err == nil {
			t.Fatalf("%q accepted", s)
		}
	}
}

func TestCoffObjectAndIcon(t *testing.T) {
	ico, err := os.ReadFile("../../win/icons/app.ico")
	if err != nil {
		t.Fatal(err)
	}
	icons, err := iconResources(ico)
	if err != nil {
		t.Fatal(err)
	}
	res := append(icons, resource{typ: rtManifest, id: 1, data: []byte(manifest)}, resource{typ: rtVersion, id: 1, data: []byte{1, 2, 3}})
	obj := coff(res)
	f, err := pe.NewFile(bytes.NewReader(obj))
	if err != nil {
		t.Fatal(err)
	}
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
		t.Fatalf("object %+v", f.FileHeader)
	}
	s := f.Sections[0]
	if len(s.Relocs) != len(res) {
		t.Fatalf("%d relocations for %d resources", len(s.Relocs), len(res))
	}
	data, err := s.Data()
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	// Root: 4 types in rising order (3, 14, 16, 24).
	if le.Uint16(data[14:]) != 4 {
		t.Fatalf("root has %d id entries", le.Uint16(data[14:]))
	}
	prev := uint32(0)
	found := map[uint32]bool{}
	for i := 0; i < 4; i++ {
		id := le.Uint32(data[16+8*i:])
		if id <= prev {
			t.Fatalf("types out of order")
		}
		prev = id
		found[id] = true
	}
	for _, want := range []uint32{rtIcon, rtGroupIcon, rtVersion, rtManifest} {
		if !found[want] {
			t.Fatalf("type %d missing", want)
		}
	}
	// Every relocation points at a data entry whose offset and size stay inside the section.
	for _, r := range s.Relocs {
		if r.Type != relAMD64Addr32NB || r.SymbolTableIndex != 0 {
			t.Fatalf("relocation %+v", r)
		}
		off, size := le.Uint32(data[r.VirtualAddress:]), le.Uint32(data[r.VirtualAddress+4:])
		if int(off+size) > len(data) || off%8 != 0 {
			t.Fatalf("data entry at %d: %d+%d of %d", r.VirtualAddress, off, size, len(data))
		}
	}
	// The group icon lists 6 images, ids 1..6.
	if n := le.Uint16(icons[len(icons)-1].data[4:]); n != 6 || len(icons) != 7 {
		t.Fatalf("group icon has %d images, %d resources", n, len(icons))
	}
	if !bytes.Contains(data, []byte(`level="asInvoker"`)) || bytes.Contains(data, []byte("dpiAware")) {
		t.Fatal("manifest content")
	}
}
