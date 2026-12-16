package main

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"fmt"
	"sort"
)

// program is what a compiled program says about itself.
type program struct {
	goos    string
	arches  []string // sorted
	console bool     // Windows only: the program opens a console
}

// inspectProgram reads the format, the processors and, on Windows, the kind of
// a compiled program.
func inspectProgram(data []byte) (program, error) {
	reader := bytes.NewReader(data)

	if fat, err := macho.NewFatFile(reader); err == nil {
		defer fat.Close()
		found := program{goos: "darwin"}
		for _, arch := range fat.Arches {
			name, err := machoArch(arch.Cpu)
			if err != nil {
				return program{}, err
			}
			found.arches = append(found.arches, name)
		}
		sort.Strings(found.arches)
		return found, nil
	}
	if thin, err := macho.NewFile(reader); err == nil {
		defer thin.Close()
		name, err := machoArch(thin.Cpu)
		if err != nil {
			return program{}, err
		}
		return program{goos: "darwin", arches: []string{name}}, nil
	}
	if file, err := elf.NewFile(reader); err == nil {
		defer file.Close()
		switch file.Machine {
		case elf.EM_X86_64:
			return program{goos: "linux", arches: []string{"amd64"}}, nil
		case elf.EM_AARCH64:
			return program{goos: "linux", arches: []string{"arm64"}}, nil
		}
		return program{}, fmt.Errorf("an ELF program for the unexpected processor %s", file.Machine)
	}
	if file, err := pe.NewFile(reader); err == nil {
		defer file.Close()
		found := program{goos: "windows"}
		switch file.Machine {
		case pe.IMAGE_FILE_MACHINE_AMD64:
			found.arches = []string{"amd64"}
		case pe.IMAGE_FILE_MACHINE_ARM64:
			found.arches = []string{"arm64"}
		default:
			return program{}, fmt.Errorf("a Windows program for the unexpected processor %#x", file.Machine)
		}
		header, is64 := file.OptionalHeader.(*pe.OptionalHeader64)
		if !is64 {
			return program{}, errors.New("a Windows program that is not 64-bit")
		}
		switch header.Subsystem {
		case pe.IMAGE_SUBSYSTEM_WINDOWS_CUI:
			found.console = true
		case pe.IMAGE_SUBSYSTEM_WINDOWS_GUI:
			found.console = false
		default:
			return program{}, fmt.Errorf("a Windows program of the unexpected kind %d", header.Subsystem)
		}
		return found, nil
	}
	return program{}, errors.New("not a program for macOS, Linux or Windows")
}

func machoArch(cpu macho.Cpu) (string, error) {
	switch cpu {
	case macho.CpuArm64:
		return "arm64", nil
	case macho.CpuAmd64:
		return "amd64", nil
	}
	return "", fmt.Errorf("a macOS program for the unexpected processor %s", cpu)
}
