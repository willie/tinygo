package builder

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	wasm "github.com/aykevl/go-wasm"
	"github.com/blakesmith/ar"
)

// makeArchive creates an archive for static linking from a list of object files
// given as a parameter. It is equivalent to the following command:
//
//	ar -rcs <archivePath> <objs...>
func makeArchive(arfile *os.File, objs []string) error {
	// Open the archive file.
	arwriter := ar.NewWriter(arfile)
	err := arwriter.WriteGlobalHeader()
	if err != nil {
		return &os.PathError{Op: "write ar header", Path: arfile.Name(), Err: err}
	}

	// Open all object files and read the symbols for the symbol table.
	symbolTable := []struct {
		name      string // symbol name
		fileIndex int    // index into objfiles
	}{}
	archiveOffsets := make([]int32, len(objs))
	machO := make([]bool, len(objs)) // whether each object is a Mach-O file
	for i, objpath := range objs {
		objfile, err := os.Open(objpath)
		if err != nil {
			return err
		}

		// Read the symbols and add them to the symbol table.
		if dbg, err := elf.NewFile(objfile); err == nil {
			symbols, err := dbg.Symbols()
			if err != nil {
				return err
			}
			for _, symbol := range symbols {
				bind := elf.ST_BIND(symbol.Info)
				if bind != elf.STB_GLOBAL && bind != elf.STB_WEAK {
					// Don't include local symbols (STB_LOCAL).
					continue
				}
				if elf.ST_TYPE(symbol.Info) != elf.STT_FUNC && elf.ST_TYPE(symbol.Info) != elf.STT_OBJECT {
					// Not a function.
					continue
				}
				// Include in archive.
				symbolTable = append(symbolTable, struct {
					name      string
					fileIndex int
				}{symbol.Name, i})
			}
		} else if dbg, err := macho.NewFile(objfile); err == nil {
			machO[i] = true
			for _, symbol := range dbg.Symtab.Syms {
				// See mach-o/nlist.h
				if symbol.Type&0x0e != 0xe { // (symbol.Type & N_TYPE) != N_SECT
					continue // undefined symbol
				}
				if symbol.Type&0x01 == 0 { // (symbol.Type & N_EXT) == 0
					continue // internal symbol (static, etc)
				}
				symbolTable = append(symbolTable, struct {
					name      string
					fileIndex int
				}{symbol.Name, i})
			}
		} else if dbg, err := pe.NewFile(objfile); err == nil {
			for _, symbol := range dbg.Symbols {
				if symbol.StorageClass != 2 {
					continue
				}
				if symbol.SectionNumber == 0 {
					continue
				}
				symbolTable = append(symbolTable, struct {
					name      string
					fileIndex int
				}{symbol.Name, i})
			}
		} else if dbg, err := wasm.Parse(objfile); err == nil {
			for _, s := range dbg.Sections {
				switch section := s.(type) {
				case *wasm.SectionLinking:
					for _, symbol := range section.Symbols {
						if symbol.Flags&wasm.LinkingSymbolFlagUndefined != 0 {
							// Don't list undefined functions.
							continue
						}
						if symbol.Flags&wasm.LinkingSymbolFlagBindingLocal != 0 {
							// Don't include local symbols.
							continue
						}
						if symbol.Kind != wasm.LinkingSymbolKindFunction && symbol.Kind != wasm.LinkingSymbolKindData {
							// Link functions and data symbols.
							// Some data symbols need to be included, such as
							// __log_data.
							continue
						}
						// Include in the archive.
						symbolTable = append(symbolTable, struct {
							name      string
							fileIndex int
						}{symbol.Name, i})
					}
				}
			}
		} else {
			return fmt.Errorf("failed to open file %s as WASM, ELF or PE/COFF: %w", objpath, err)
		}

		// Close file, to avoid issues with too many open files (especially on
		// MacOS X).
		objfile.Close()
	}

	// The symbol table has the archive offset of each symbol's file, so it is
	// written again once those are known. https://en.wikipedia.org/wiki/Ar_(Unix)
	darwin := slices.Contains(machO, true)
	tableName := "/"
	if darwin {
		// The Apple linker only reads the BSD variant.
		tableName = "__.SYMDEF"
	}
	table := func() []byte {
		buf := &bytes.Buffer{}
		if darwin {
			binary.Write(buf, binary.LittleEndian, uint32(len(symbolTable)*8))
			nameOffset := uint32(0)
			for _, sym := range symbolTable {
				binary.Write(buf, binary.LittleEndian, nameOffset)
				binary.Write(buf, binary.LittleEndian, archiveOffsets[sym.fileIndex])
				nameOffset += uint32(len(sym.name) + 1)
			}
			binary.Write(buf, binary.LittleEndian, nameOffset)
		} else {
			binary.Write(buf, binary.BigEndian, int32(len(symbolTable)))
			for _, sym := range symbolTable {
				binary.Write(buf, binary.BigEndian, archiveOffsets[sym.fileIndex])
			}
		}
		for _, sym := range symbolTable {
			buf.WriteString(sym.name + "\x00")
		}
		for buf.Len()%2 != 0 {
			// The symbol table must be aligned.
			// This appears to be required by lld.
			buf.WriteByte(0)
		}
		return buf.Bytes()
	}

	// writeHeader starts a new file in the archive and returns the bytes to
	// write before and after its contents.
	writeHeader := func(name string, mode int64, size int) (prefix, padding []byte, err error) {
		if darwin {
			// The Apple linker wants file contents aligned to 8 bytes. The
			// header is 60 bytes, so store the name after it in 20 or more.
			n := 20
			for n < len(name) {
				n += 8
			}
			prefix = make([]byte, n)
			copy(prefix, name)
			name = fmt.Sprintf("#1/%d", len(prefix))
			padding = make([]byte, -size&7)
		}
		err = arwriter.WriteHeader(&ar.Header{
			Name:    name,
			ModTime: time.Unix(0, 0),
			Uid:     0,
			Gid:     0,
			Mode:    mode,
			Size:    int64(len(prefix) + size + len(padding)),
		})
		return prefix, padding, err
	}
	buf := bytes.NewBuffer(table())

	// Write the symbol table.
	prefix, padding, err := writeHeader(tableName, 0, buf.Len())
	if err != nil {
		return err
	}
	if _, err := arfile.Write(prefix); err != nil {
		return err
	}

	// Keep track of the start of the symbol table.
	symbolTableStart, err := arfile.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}

	// Write symbol table contents.
	_, err = arfile.Write(append(buf.Bytes(), padding...))
	if err != nil {
		return err
	}

	// Add all object files to the archive.
	var copyBuf bytes.Buffer
	for i, objpath := range objs {
		objfile, err := os.Open(objpath)
		if err != nil {
			return err
		}
		defer objfile.Close()

		// Store the start index, for when we'll update the symbol table with
		// the correct file start indices.
		offset, err := arfile.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		if int64(int32(offset)) != offset {
			return errors.New("large archives (4GB+) not supported: " + arfile.Name())
		}
		archiveOffsets[i] = int32(offset)

		// Write the file header.
		st, err := objfile.Stat()
		if err != nil {
			return err
		}
		name := filepath.Base(objfile.Name())
		if bitcodeName, ok := strings.CutSuffix(name, ".bc"); ok && machO[i] {
			// The cache names every object as if it were bitcode.
			name = bitcodeName + ".o"
		}
		prefix, padding, err := writeHeader(name, 0644, int(st.Size()))
		if err != nil {
			return err
		}

		// Copy the file contents into the archive.
		// First load all contents into a buffer, then write it all in one go to
		// the archive file. This is a bit complicated, but is necessary because
		// io.Copy can't deal with files that are of an odd size.
		copyBuf.Reset()
		n, err := io.Copy(&copyBuf, objfile)
		if err != nil {
			return fmt.Errorf("could not copy object file into ar file: %w", err)
		}
		if n != st.Size() {
			return errors.New("file modified during ar creation: " + arfile.Name())
		}
		_, err = arwriter.Write(slices.Concat(prefix, copyBuf.Bytes(), padding))
		if err != nil {
			return fmt.Errorf("could not copy object file into ar file: %w", err)
		}

		// File is not needed anymore.
		objfile.Close()
	}

	// Write the symbol table again, now with the file offsets.
	_, err = arfile.WriteAt(table(), symbolTableStart)
	return err
}
