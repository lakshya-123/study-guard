// Command winres writes a Windows resource object (.syso) that the Go linker puts into an .exe:
// version information (VERSIONINFO), an application manifest and, optionally, an icon.
// It needs nothing but Go, so the build works where windres isn't installed.
//
//	go run ./tools/winres -o cmd/sgsvc/rsrc_windows_amd64.syso -version 1.1.0 \
//	    -desc "Study Guard watchdog service" -file sgsvc.exe -icon win/icons/app.ico
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

func main() {
	out := flag.String("o", "", "output .syso file")
	ver := flag.String("version", "", "version, like 1.1.0")
	desc := flag.String("desc", "", "file description")
	file := flag.String("file", "", "original file name, like StudyGuard.exe")
	product := flag.String("product", "Study Guard", "product name")
	icon := flag.String("icon", "", "optional .ico file")
	flag.Parse()
	if *out == "" || *ver == "" || *file == "" {
		flag.Usage()
		os.Exit(2)
	}
	v, err := parseVersion(*ver)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var res []resource
	if *icon != "" {
		b, err := os.ReadFile(*icon)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		ir, err := iconResources(b)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", *icon, err)
			os.Exit(1)
		}
		res = append(res, ir...)
	}
	strs := [][2]string{
		{"CompanyName", *product},
		{"FileDescription", *desc},
		{"FileVersion", *ver},
		{"InternalName", strings.TrimSuffix(*file, ".exe")},
		{"LegalCopyright", "Made for personal use"},
		{"OriginalFilename", *file},
		{"ProductName", *product},
		{"ProductVersion", *ver},
	}
	res = append(res,
		resource{typ: rtVersion, id: 1, data: versionInfo(v, strs)},
		resource{typ: rtManifest, id: 1, data: []byte(manifest)},
	)
	if err := os.WriteFile(*out, coff(res), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24
	langEnUS    = 0x0409
)

// manifest: run as the person who starts it (never ask to elevate), Windows 10/11.
// No DPI awareness here yet: the program sets it itself.
const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
</assembly>
`

type resource struct {
	typ, id uint16
	data    []byte
}

func parseVersion(s string) ([4]uint16, error) {
	var v [4]uint16
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return v, fmt.Errorf("bad version %q", s)
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return v, fmt.Errorf("bad version %q", s)
		}
		v[i] = uint16(n)
	}
	return v, nil
}

// ---- VERSIONINFO ----

func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u)+2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// node encodes one VERSIONINFO block: wLength, wValueLength, wType, szKey, padding, Value, padding, Children.
func node(key string, value []byte, valueLen, typ uint16, children ...[]byte) []byte {
	b := make([]byte, 6)
	b = append(b, utf16z(key)...)
	b = pad4(b)
	b = append(b, value...)
	for _, c := range children {
		b = pad4(b)
		b = append(b, c...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], valueLen)
	binary.LittleEndian.PutUint16(b[4:], typ)
	return b
}

func versionInfo(v [4]uint16, strs [][2]string) []byte {
	ms := uint32(v[0])<<16 | uint32(v[1])
	ls := uint32(v[2])<<16 | uint32(v[3])
	fixed := make([]byte, 52)
	for i, x := range []uint32{
		0xFEEF04BD, 0x00010000, // signature, struct version
		ms, ls, ms, ls, // file and product version
		0x3F, 0, // flags mask, flags
		0x00040004, 1, 0, // VOS_NT_WINDOWS32, VFT_APP, subtype
		0, 0, // date
	} {
		binary.LittleEndian.PutUint32(fixed[4*i:], x)
	}
	var kids [][]byte
	for _, kv := range strs {
		val := utf16z(kv[1])
		kids = append(kids, node(kv[0], val, uint16(len(val)/2), 1))
	}
	table := node("040904B0", nil, 0, 1, kids...)
	sfi := node("StringFileInfo", nil, 0, 1, table)
	trans := make([]byte, 4)
	binary.LittleEndian.PutUint16(trans[0:], langEnUS)
	binary.LittleEndian.PutUint16(trans[2:], 1200) // Unicode
	vfi := node("VarFileInfo", nil, 0, 1, node("Translation", trans, 4, 0))
	return node("VS_VERSION_INFO", fixed, 52, 0, sfi, vfi)
}

// ---- icons ----

// iconResources splits an .ico file into RT_ICON images (ids 1..n) and one RT_GROUP_ICON (id 1).
func iconResources(b []byte) ([]resource, error) {
	if len(b) < 6 || binary.LittleEndian.Uint16(b[0:]) != 0 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return nil, errors.New("not an .ico file")
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	if n == 0 || len(b) < 6+16*n {
		return nil, errors.New("damaged .ico file")
	}
	group := make([]byte, 6, 6+14*n)
	binary.LittleEndian.PutUint16(group[2:], 1)
	binary.LittleEndian.PutUint16(group[4:], uint16(n))
	var out []resource
	for i := 0; i < n; i++ {
		e := b[6+16*i : 22+16*i]
		size := binary.LittleEndian.Uint32(e[8:])
		off := binary.LittleEndian.Uint32(e[12:])
		if uint64(off)+uint64(size) > uint64(len(b)) {
			return nil, errors.New("damaged .ico file")
		}
		id := uint16(i + 1)
		out = append(out, resource{typ: rtIcon, id: id, data: b[off : off+size]})
		g := make([]byte, 14)
		copy(g, e[:8])
		if binary.LittleEndian.Uint16(g[4:]) == 0 {
			binary.LittleEndian.PutUint16(g[4:], 1) // planes
		}
		binary.LittleEndian.PutUint32(g[8:], size)
		binary.LittleEndian.PutUint16(g[12:], id)
		group = append(group, g...)
	}
	return append(out, resource{typ: rtGroupIcon, id: 1, data: group}), nil
}

// ---- COFF object with one .rsrc section ----

const (
	imageFileMachineAMD64 = 0x8664
	relAMD64Addr32NB      = 3 // the data entries hold RVAs; the linker adds the section's address
)

// coff builds an object file whose .rsrc section is the resource tree type -> id -> language -> data.
func coff(res []resource) []byte {
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].typ != res[j].typ {
			return res[i].typ < res[j].typ
		}
		return res[i].id < res[j].id
	})
	type group struct {
		typ   uint16
		items []int
	}
	var groups []group
	for i, r := range res {
		if len(groups) == 0 || groups[len(groups)-1].typ != r.typ {
			groups = append(groups, group{typ: r.typ})
		}
		groups[len(groups)-1].items = append(groups[len(groups)-1].items, i)
	}
	dirSize := func(entries int) int { return 16 + 8*entries }
	// Layout: root dir, then per type a name dir, then per resource a language dir, then data entries, then data.
	off := dirSize(len(groups))
	typeDir := make([]int, len(groups))
	for gi, g := range groups {
		typeDir[gi] = off
		off += dirSize(len(g.items))
	}
	langDir := make([]int, len(res))
	for i := range res {
		langDir[i] = off
		off += dirSize(1)
	}
	dataEntry := make([]int, len(res))
	for i := range res {
		dataEntry[i] = off
		off += 16
	}
	dataOff := make([]int, len(res))
	for i, r := range res {
		off = (off + 7) &^ 7
		dataOff[i] = off
		off += len(r.data)
	}
	sec := make([]byte, (off+7)&^7)
	le := binary.LittleEndian
	putDir := func(at, ids int) { le.PutUint16(sec[at+14:], uint16(ids)) }
	putEntry := func(at, idx int, id uint32, target int, sub bool) {
		p := at + 16 + 8*idx
		le.PutUint32(sec[p:], id)
		t := uint32(target)
		if sub {
			t |= 0x80000000
		}
		le.PutUint32(sec[p+4:], t)
	}
	putDir(0, len(groups))
	var relocs []uint32
	for gi, g := range groups {
		putEntry(0, gi, uint32(g.typ), typeDir[gi], true)
		putDir(typeDir[gi], len(g.items))
		for k, i := range g.items {
			putEntry(typeDir[gi], k, uint32(res[i].id), langDir[i], true)
			putDir(langDir[i], 1)
			putEntry(langDir[i], 0, langEnUS, dataEntry[i], false)
			le.PutUint32(sec[dataEntry[i]:], uint32(dataOff[i]))
			le.PutUint32(sec[dataEntry[i]+4:], uint32(len(res[i].data)))
			copy(sec[dataOff[i]:], res[i].data)
			relocs = append(relocs, uint32(dataEntry[i]))
		}
	}

	const fileHdr, secHdr = 20, 40
	rawAt := fileHdr + secHdr
	relAt := rawAt + len(sec)
	symAt := relAt + 10*len(relocs)
	var w bytes.Buffer
	put := func(v any) { binary.Write(&w, le, v) }
	// IMAGE_FILE_HEADER
	put(uint16(imageFileMachineAMD64))
	put(uint16(1))     // sections
	put(uint32(0))     // time stamp: none, so builds are reproducible
	put(uint32(symAt)) // symbol table
	put(uint32(1))     // symbols
	put(uint16(0))     // optional header size
	put(uint16(0))     // characteristics
	// IMAGE_SECTION_HEADER
	w.WriteString(".rsrc\x00\x00\x00")
	put(uint32(0)) // virtual size
	put(uint32(0)) // virtual address
	put(uint32(len(sec)))
	put(uint32(rawAt))
	put(uint32(relAt))
	put(uint32(0)) // line numbers
	put(uint16(len(relocs)))
	put(uint16(0))
	put(uint32(0x40000040)) // initialized data, readable
	w.Write(sec)
	for _, r := range relocs {
		put(r)         // where in the section
		put(uint32(0)) // symbol 0: the section itself
		put(uint16(relAMD64Addr32NB))
	}
	// One symbol: .rsrc, static, section 1.
	w.WriteString(".rsrc\x00\x00\x00")
	put(uint32(0))
	put(int16(1))
	put(uint16(0))
	put(uint8(3)) // IMAGE_SYM_CLASS_STATIC
	put(uint8(0))
	put(uint32(4)) // empty string table
	return w.Bytes()
}
