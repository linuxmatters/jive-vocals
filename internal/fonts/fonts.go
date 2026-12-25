// Package fonts holds the bundled font for the Chinese, Japanese and Korean
// letters that the interface font lacks.
package fonts

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
)

//go:embed NotoSansCJK-VF.otf.ttc.gz
var collection []byte

// CJK unpacks the font with the character forms of zh, ja or ko, or returns
// nil. It needs about 0.2 seconds and 33 MB, so keep the result.
func CJK(code string) []byte {
	index, ok := map[string]int{"ja": 0, "ko": 1, "zh": 2}[code]
	if !ok {
		return nil
	}
	r, err := gzip.NewReader(bytes.NewReader(collection))
	if err != nil {
		panic(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	return member(data, index)
}

// Member copies one font out of a collection, because few readers accept one.
func member(data []byte, index int) []byte {
	be := binary.BigEndian
	header := data[be.Uint32(data[12+4*index:]):]
	n := 12 + 16*int(be.Uint16(header[4:]))
	out := bytes.Clone(header[:n])
	for at := 12; at < n; at += 16 {
		start, length := be.Uint32(out[at+8:]), be.Uint32(out[at+12:])
		be.PutUint32(out[at+8:], uint32(len(out))) // #nosec G115 -- The font has 33 MB.
		out = append(out, data[start:start+length]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}
