//go:build ignore

// fat joins Mach-O files for several processors into one, like Apple's lipo:
//
//	go run scripts/fat.go out in...
package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"log"
	"os"
)

func main() {
	const align = 14 // 16 KB pages, which Apple silicon insists on
	var head, body bytes.Buffer
	in := os.Args[2:]
	at := uint32(1 << align)
	binary.Write(&head, binary.BigEndian, []uint32{macho.MagicFat, uint32(len(in))})
	for i, p := range in {
		b, err := os.ReadFile(p)
		if err != nil {
			log.Fatal(err)
		}
		f, err := macho.NewFile(bytes.NewReader(b))
		if err != nil {
			log.Fatal(err)
		}
		binary.Write(&head, binary.BigEndian, []uint32{uint32(f.Cpu), f.SubCpu, at, uint32(len(b)), align})
		body.Write(b)
		if i < len(in)-1 { // codesign refuses a file with anything after the last one
			body.Write(make([]byte, -len(b)&(1<<align-1)))
		}
		at = 1<<align + uint32(body.Len())
	}
	head.Write(make([]byte, 1<<align-head.Len()))
	if err := os.WriteFile(os.Args[1], append(head.Bytes(), body.Bytes()...), 0o755); err != nil {
		log.Fatal(err)
	}
	if _, err := macho.OpenFat(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
