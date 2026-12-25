//go:build windows

package fileutil

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func checkPrivatePermissions(file *os.File, _ os.FileInfo) error {
	return checkPrivateWindowsACL(file)
}

func checkPrivateDirectory(file *os.File) error {
	return checkPrivateWindowsACL(file)
}

func checkPrivateWindowsACL(file *os.File) error {
	security, err := windows.GetSecurityInfo(windows.Handle(file.Fd()), windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("fileutil: inspect private file ACL: %w", err)
	}
	return checkPrivateWindowsSecurity(security)
}

// protectPrivatePath keeps an ACL that is already private. It replaces any other ACL and stops the
// inheritance, so an entry that a different program adds to a parent folder has no effect on path.
func protectPrivatePath(path string) error {
	security, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("fileutil: inspect private path ACL: %w", err)
	}
	if err := checkPrivateWindowsSecurity(security); err == nil || !errors.Is(err, ErrNotPrivate) {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("fileutil: inspect private path: %w", err)
	}
	inheritance := ""
	if info.IsDir() {
		inheritance = "OICI"
	}
	operator, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("fileutil: inspect private path operator: %w", err)
	}
	private, err := windows.SecurityDescriptorFromString(fmt.Sprintf(
		"D:P(A;%[1]s;FA;;;%[2]s)(A;%[1]s;FA;;;SY)(A;%[1]s;FA;;;BA)", inheritance, operator.User.Sid.String(),
	))
	if err != nil {
		return fmt.Errorf("fileutil: build private path ACL: %w", err)
	}
	dacl, _, err := private.DACL()
	if err != nil {
		return fmt.Errorf("fileutil: read private path ACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil); err != nil {
		return fmt.Errorf("fileutil: protect private path: %w", err)
	}
	return nil
}

func checkPrivateWindowsSecurity(security *windows.SECURITY_DESCRIPTOR) error {
	operator, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("fileutil: inspect private file operator: %w", err)
	}
	owner, _, err := security.Owner()
	if err != nil {
		return fmt.Errorf("fileutil: inspect private file owner: %w", err)
	}
	if !trustedPrivateFileSID(owner, operator.User.Sid) {
		return fmt.Errorf(
			"%w: private file owner must be the current user, SYSTEM, or Administrators", ErrNotPrivate,
		)
	}
	dacl, _, err := security.DACL()
	if err != nil {
		return fmt.Errorf("fileutil: inspect private file DACL: %w", err)
	}
	if dacl == nil {
		return fmt.Errorf("%w: private file requires a non-null DACL", ErrNotPrivate)
	}
	for index := uint32(0); index < uint32(dacl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, index, &ace); err != nil {
			return fmt.Errorf("fileutil: inspect private file ACE: %w", err)
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("%w: private file ACL contains an unsupported ACE", ErrNotPrivate)
		}
		// GetAce returns a variable-length ACE whose SID begins at SidStart.
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if ace.Mask != 0 && !trustedPrivateFileSID(sid, operator.User.Sid) {
			return fmt.Errorf(
				"%w: private file ACL must restrict access to the current user, SYSTEM, and Administrators",
				ErrNotPrivate,
			)
		}
	}
	return nil
}

func trustedPrivateFileSID(sid, operator *windows.SID) bool {
	return sid != nil && (sid.Equals(operator) || sid.IsWellKnown(windows.WinLocalSystemSid) ||
		sid.IsWellKnown(windows.WinBuiltinAdministratorsSid))
}
