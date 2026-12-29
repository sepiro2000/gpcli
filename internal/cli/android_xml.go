package cli

import (
	"encoding/binary"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
)

// AAB uses aapt2 Resources.proto. Inspect the manifest and its immediate
// children only, skipping unrelated protobuf fields without recursion.
func wireFields(b []byte, wanted protowire.Number, visit func([]byte) error) error {
	for len(b) > 0 {
		num, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return badXML
		}
		b = b[n:]
		if num == wanted && kind == protowire.BytesType {
			val, consumed := protowire.ConsumeBytes(b)
			if consumed < 0 {
				return badXML
			}
			if err := visit(val); err != nil {
				return err
			}
			b = b[consumed:]
		} else {
			if kind == protowire.StartGroupType {
				return badXML
			}
			n = protowire.ConsumeFieldValue(num, kind, b)
			if n < 0 {
				return badXML
			}
			b = b[n:]
		}
	}
	return nil
}

func wireBytes(b []byte, field protowire.Number) []byte {
	var data []byte
	if err := wireFields(b, field, func(v []byte) error { data = v; return nil }); err != nil {
		return nil
	}
	return data
}

func bundleValue(b []byte) string {
	item := wireBytes(b, 6)
	primitive := wireBytes(item, 7)
	for len(primitive) > 0 {
		field, t, n := protowire.ConsumeTag(primitive)
		if n < 0 || t == protowire.StartGroupType {
			return ""
		}
		primitive = primitive[n:]
		if t == protowire.VarintType && field >= 6 && field <= 8 {
			val, m := protowire.ConsumeVarint(primitive)
			if m < 0 {
				return ""
			}
			return strconv.FormatUint(val, 10)
		}
		n = protowire.ConsumeFieldValue(field, t, primitive)
		if n < 0 {
			return ""
		}
		primitive = primitive[n:]
	}
	return valueOr(string(wireBytes(b, 3)), string(wireBytes(wireBytes(item, 2), 1)))
}

func bundleElement(b []byte) (element, error) {
	e := element{string(wireBytes(b, 3)), map[string]string{}}
	err := wireFields(b, 4, func(attr []byte) error {
		ns, name := string(wireBytes(attr, 1)), string(wireBytes(attr, 2))
		if ns != "" && ns != androidNamespace {
			return nil
		}
		if name == "" || !utf8.ValidString(name) {
			return badXML
		}
		value := bundleValue(attr)
		if !utf8.ValidString(value) {
			return badXML
		}
		e.attrs[name] = value
		return nil
	})
	return e, err
}

func bundleElements(b []byte) ([]element, error) {
	root := wireBytes(b, 1)
	top, err := bundleElement(root)
	if err != nil {
		return nil, err
	}
	result := []element{top}
	err = wireFields(root, 5, func(child []byte) error {
		b := wireBytes(child, 1)
		if len(b) == 0 {
			return nil
		}
		if len(result) >= 65536 {
			return badXML
		}
		e, err := bundleElement(b)
		if err != nil {
			return err
		}
		result = append(result, e)
		return nil
	})
	return result, err
}

var little = binary.LittleEndian

type stringPool struct {
	chunk               []byte
	header, base, count int
	utf8                bool
	cache               map[uint32]string
}

func readPool(b []byte, header int) (*stringPool, error) {
	if header < 28 || len(b) < header {
		return nil, badXML
	}
	p := &stringPool{chunk: b, header: header, count: int(little.Uint32(b[8:])), base: int(little.Uint32(b[20:])), utf8: little.Uint32(b[16:])&0x100 != 0, cache: map[uint32]string{}}
	if p.base > len(b) || p.base < header || p.count < 0 || p.count > (p.base-header)/4 {
		return nil, badXML
	}
	return p, nil
}

func (p *stringPool) lookup(i uint32) (string, error) {
	if i == 0xffffffff {
		return "", nil
	}
	if p == nil || uint64(i) >= uint64(p.count) {
		return "", badXML
	}
	if value, ok := p.cache[i]; ok {
		return value, nil
	}
	delta := little.Uint32(p.chunk[p.header+int(i)*4:])
	if uint64(delta) >= uint64(len(p.chunk)-p.base) {
		return "", badXML
	}
	b := p.chunk[p.base+int(delta):]
	var s string
	if p.utf8 {
		n := 0
		// UTF-16 units, then UTF-8 byte count. Both are variable-length.
		for j := 0; j < 2; j++ {
			if len(b) < 1 {
				return "", badXML
			}
			n = int(b[0])
			b = b[1:]
			if n&128 != 0 {
				if len(b) < 1 {
					return "", badXML
				}
				n = (n&127)<<8 | int(b[0])
				b = b[1:]
			}
		}
		if n > len(b) || !utf8.Valid(b[:n]) {
			return "", badXML
		}
		s = string(b[:n])
	} else {
		if len(b) < 2 {
			return "", badXML
		}
		n := int(little.Uint16(b))
		b = b[2:]
		if n&0x8000 != 0 {
			if len(b) < 2 {
				return "", badXML
			}
			n = (n&0x7fff)<<16 | int(little.Uint16(b))
			b = b[2:]
		}
		if n > len(b)/2 {
			return "", badXML
		}
		units := make([]uint16, n)
		for i := range units {
			units[i] = little.Uint16(b[i*2:])
		}
		s = string(utf16.Decode(units))
	}
	p.cache[i] = s
	return s, nil
}

func apkElement(p *stringPool, b []byte, header int) (element, error) {
	var e element
	if p == nil || len(b)-header < 20 {
		return e, badXML
	}
	attr := b[header:]
	name, err := p.lookup(little.Uint32(attr[4:]))
	if err != nil {
		return e, err
	}
	e = element{name, map[string]string{}}
	start, stride, count := int(little.Uint16(attr[8:])), int(little.Uint16(attr[10:])), int(little.Uint16(attr[12:]))
	if stride < 20 || start < 20 || start > len(attr) || count > (len(attr)-start)/stride {
		return e, badXML
	}
	for i := 0; i < count; i++ {
		a := attr[start+i*stride:]
		ns, err := p.lookup(little.Uint32(a))
		if err != nil {
			return e, err
		}
		if ns != "" && ns != androidNamespace {
			continue
		}
		key, err := p.lookup(little.Uint32(a[4:]))
		if err != nil {
			return e, err
		}
		kind, num := a[15], little.Uint32(a[16:])
		var v string
		switch {
		case kind == 3:
			v, err = p.lookup(num)
		case kind >= 16:
			v = strconv.FormatUint(uint64(num), 10)
		default:
			v, err = p.lookup(little.Uint32(a[8:]))
		}
		if err != nil {
			return e, err
		}
		e.attrs[key] = v
	}
	return e, nil
}

// APKs carry binary Android XML. All chunks, offsets and strides come from
// untrusted input. Check bounds before slicing, including unknown chunks.
func apkElements(b []byte) ([]element, error) {
	if len(b) < 8 || little.Uint16(b) != 3 || int(little.Uint32(b[4:])) != len(b) {
		return nil, badXML
	}
	header := int(little.Uint16(b[2:]))
	if header < 8 || header > len(b) {
		return nil, badXML
	}
	var pool *stringPool
	var result []element
	var err error
	depth := 0
	for b = b[header:]; len(b) > 0; {
		if len(b) < 8 {
			return nil, badXML
		}
		kind, header, size := little.Uint16(b), int(little.Uint16(b[2:])), int(little.Uint32(b[4:]))
		if header < 8 || size < header || size > len(b) {
			return nil, badXML
		}
		chunk := b[:size]
		b = b[size:]
		switch kind {
		case 1:
			pool, err = readPool(chunk, header)
			if err != nil {
				return nil, err
			}
		case 0x102:
			depth++
			if depth > 2 {
				continue
			}
			e, err := apkElement(pool, chunk, header)
			if err != nil {
				return nil, err
			}
			result = append(result, e)
		case 0x103:
			depth--
			if depth < 0 {
				return nil, badXML
			}
		}
	}
	if depth != 0 {
		return nil, badXML
	}
	return result, nil
}
