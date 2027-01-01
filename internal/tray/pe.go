// Package tray implements the Windows system tray companion for qits.
//
// The core logic (configuration, PE validation, WSL command parsing, qits node
// actions, and menu model) is OS-independent so it can be unit-tested on Linux.
// The thin Win32 UI files are guarded by //go:build windows.
package tray

import (
	"encoding/binary"
	"fmt"
	"os"
)

const (
	peMachineAMD64            = 0x8664
	peOptionalMagicPE32Plus   = 0x020b
	peSubsystemWindowsGUI     = 2
	peDOSHeaderMinSize        = 64
	peSignatureOffsetField    = 60
	peCOFFHeaderSize          = 20
	peSubsystemOffsetInOptHdr = 68
)

// ValidatePE32PlusGUI checks that data is a valid 64-bit Windows GUI (PE32+,
// subsystem 2) executable. It does not execute the binary.
func ValidatePE32PlusGUI(data []byte) error {
	if len(data) < peDOSHeaderMinSize {
		return fmt.Errorf("file is too short to be a PE executable (%d bytes)", len(data))
	}
	if data[0] != 'M' || data[1] != 'Z' {
		return fmt.Errorf("missing DOS MZ header")
	}
	peOffset := int64(binary.LittleEndian.Uint32(data[peSignatureOffsetField : peSignatureOffsetField+4]))
	optHeaderOffset := peOffset + 4 + peCOFFHeaderSize
	minRequired := optHeaderOffset + peSubsystemOffsetInOptHdr + 2
	if peOffset < peDOSHeaderMinSize || minRequired > int64(len(data)) {
		return fmt.Errorf("invalid PE header offset %d for %d-byte file", peOffset, len(data))
	}
	if string(data[peOffset:peOffset+4]) != "PE\x00\x00" {
		return fmt.Errorf("missing PE signature at offset %d", peOffset)
	}
	machine := binary.LittleEndian.Uint16(data[peOffset+4 : peOffset+6])
	if machine != peMachineAMD64 {
		return fmt.Errorf("unexpected PE machine 0x%04x (want amd64 0x%04x)", machine, peMachineAMD64)
	}
	magic := binary.LittleEndian.Uint16(data[optHeaderOffset : optHeaderOffset+2])
	if magic != peOptionalMagicPE32Plus {
		return fmt.Errorf("unexpected PE optional header magic 0x%04x (want PE32+ 0x%04x)", magic, peOptionalMagicPE32Plus)
	}
	subsystem := binary.LittleEndian.Uint16(data[optHeaderOffset+peSubsystemOffsetInOptHdr : optHeaderOffset+peSubsystemOffsetInOptHdr+2])
	if subsystem != peSubsystemWindowsGUI {
		return fmt.Errorf("unexpected PE subsystem %d (want Windows GUI %d)", subsystem, peSubsystemWindowsGUI)
	}
	return nil
}

// ValidatePE32PlusGUIFile reads path and checks that it is a valid PE32+ Windows
// GUI executable.
func ValidatePE32PlusGUIFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return ValidatePE32PlusGUI(data)
}
