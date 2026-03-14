package codegen

import "encoding/binary"

// Mach-O constants
const (
	MH_MAGIC_64      = 0xFEEDFACF
	CPU_TYPE_ARM64   = 0x0100000C
	CPU_SUBTYPE_ALL  = 0x00000000
	MH_EXECUTE       = 0x2
	MH_PIE           = 0x00200000
	MH_DYLDLINK      = 0x4
	LC_SEGMENT_64    = 0x19
	LC_MAIN          = 0x80000028
	LC_LOAD_DYLINKER = 0xE
	LC_SYMTAB        = 0x2
	LC_DYSYMTAB      = 0xB

	VM_PROT_READ    = 0x1
	VM_PROT_WRITE   = 0x2
	VM_PROT_EXECUTE = 0x4

	S_REGULAR  = 0x0
	S_ZEROFILL = 0x1

	S_ATTR_PURE_INSTRUCTIONS = 0x80000000
	S_ATTR_SOME_INSTRUCTIONS = 0x00000400

	machoPageSize = 0x4000
)

type machoWriter struct {
	buf []byte
}

func (w *machoWriter) u32(v uint32) {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	w.buf = append(w.buf, b...)
}

func (w *machoWriter) u64(v uint64) {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, v)
	w.buf = append(w.buf, b...)
}

func (w *machoWriter) strpad(s string, n int) {
	b := make([]byte, n)
	copy(b, s)
	w.buf = append(w.buf, b...)
}

func (w *machoWriter) pad(n int) {
	w.buf = append(w.buf, make([]byte, n)...)
}

func (w *machoWriter) pos() int {
	return len(w.buf)
}

func (w *machoWriter) bytes(data []byte) {
	w.buf = append(w.buf, data...)
}

func alignUp(v, align uint64) uint64 {
	return (v + align - 1) &^ (align - 1)
}
