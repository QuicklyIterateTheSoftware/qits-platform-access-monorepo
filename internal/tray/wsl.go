package tray

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

// RunResult is the captured output of one external command.
type RunResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// OK reports whether the command exited with code 0.
func (r RunResult) OK() bool { return r.ExitCode == 0 }

// Runner executes external commands (principally wsl.exe).
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (RunResult, error)
}

// DecodeWSLOutput decodes wsl.exe output which on Windows is commonly UTF-16LE
// (with or without BOM), while also accepting UTF-16BE BOM and UTF-8.
func DecodeWSLOutput(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	// UTF-8 BOM
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return strings.ReplaceAll(string(raw[3:]), "\x00", "")
	}
	// UTF-16LE BOM
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16(raw[2:], binary.LittleEndian)
	}
	// UTF-16BE BOM
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16(raw[2:], binary.BigEndian)
	}
	// Heuristic for BOM-less UTF-16LE (standard wsl.exe output on Windows):
	// even length with NUL bytes predominantly in odd byte positions.
	if len(raw) >= 2 && len(raw)%2 == 0 && bytes.IndexByte(raw, 0) >= 0 {
		oddNuls, evenNuls := 0, 0
		for i := 0; i < len(raw); i += 2 {
			if raw[i] == 0 {
				evenNuls++
			}
			if raw[i+1] == 0 {
				oddNuls++
			}
		}
		if oddNuls >= evenNuls {
			return decodeUTF16(raw, binary.LittleEndian)
		}
		return decodeUTF16(raw, binary.BigEndian)
	}
	return strings.ReplaceAll(string(raw), "\x00", "")
}

func decodeUTF16(raw []byte, order binary.ByteOrder) string {
	n := len(raw) / 2
	u16 := make([]uint16, 0, n)
	for i := 0; i < n*2; i += 2 {
		v := order.Uint16(raw[i : i+2])
		if v == 0 {
			continue
		}
		u16 = append(u16, v)
	}
	return string(utf16.Decode(u16))
}

// ParseWSLListOutput extracts running distribution names from `wsl.exe --list --running`
// (or `--list --running --quiet`). It handles UTF-16LE/UTF-8, BOM, NULs, CRLF,
// default markers, and header/empty-status lines.
func ParseWSLListOutput(raw []byte) []string {
	text := DecodeWSLOutput(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var distros []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "windows subsystem for linux") ||
			strings.Contains(lower, "no running distributions") ||
			strings.HasPrefix(lower, "name ") {
			continue
		}
		line = strings.TrimPrefix(line, "*")
		line = strings.TrimSpace(line)
		if idx := strings.Index(strings.ToLower(line), "(default)"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line != "" {
			distros = append(distros, line)
		}
	}
	return distros
}
