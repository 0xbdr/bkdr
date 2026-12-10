//go:build windows

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	appFolderName = "InnsApp"
	taskName      = "InnsAppStartupTask"
)

// isElevated reports whether the current process token has elevated (administrator) privileges.
func isElevated() bool {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()

	// Windows TOKEN_ELEVATION is a single DWORD (uint32) field: TokenIsElevated.
	var elevation uint32
	var outLen uint32
	err = syscall.GetTokenInformation(
		token,
		syscall.TokenElevation,
		(*byte)(unsafe.Pointer(&elevation)),
		uint32(unsafe.Sizeof(elevation)),
		&outLen,
	)
	return err == nil && elevation != 0
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func createStartupTask(exePath string) error {
	// /SC ONLOGON runs at user sign-in with highest privileges (/RL HIGHEST).
	// For pre-login system boot startup, replace "ONLOGON" with "ONSTART" and add "/RU", "SYSTEM".
	cmd := exec.Command(
		"schtasks.exe",
		"/Create",
		"/F",
		"/TN", taskName,
		"/TR", fmt.Sprintf(`"%s"`, exePath),
		"/SC", "ONLOGON",
		"/RL", "HIGHEST",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks failed (%w): %s", err, string(output))
	}
	return nil
}

func install() int {
	if !isElevated() {
		fmt.Fprintln(os.Stderr, "Installation requires administrator privileges. Please run as administrator.")
		return 1
	}

	currentExe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to resolve executable path: %v\n", err)
		return 1
	}

	programFiles := os.Getenv("ProgramFiles")
	if programFiles == "" {
		fmt.Fprintln(os.Stderr, "ProgramFiles environment variable is not set.")
		return 1
	}

	installDir := filepath.Join(programFiles, appFolderName)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create install directory: %v\n", err)
		return 1
	}

	targetExe := filepath.Join(installDir, filepath.Base(currentExe))
	if !strings.EqualFold(filepath.Clean(currentExe), filepath.Clean(targetExe)) {
		if err := copyFile(currentExe, targetExe); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to copy executable to Program Files: %v\n", err)
			return 1
		}
	}

	if err := createStartupTask(targetExe); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create startup scheduled task: %v\n", err)
		return 1
	}

	fmt.Printf("Installed to %s and registered task %q.\n", targetExe, taskName)
	return 0
}

func main() {
	installFlag := flag.Bool("install", false, "Install to Program Files and create an elevated startup task")
	flag.Parse()

	if *installFlag {
		os.Exit(install())
	}

	// Default startup mode: verify privilege level and exit accordingly.
	if isElevated() {
		os.Exit(0)
	}
	os.Exit(1)
}
