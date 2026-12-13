// SPDX-License-Identifier: MIT

package win32

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// AllApplicationPackagesSID is S-1-15-2-1 ("ALL APPLICATION PACKAGES").
	AllApplicationPackagesSID = "S-1-15-2-1"

	// appContainerRXMask is FILE_GENERIC_READ | FILE_GENERIC_EXECUTE.
	appContainerRXMask windows.ACCESS_MASK = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE
)

var (
	modAdvapi32           = windows.NewLazySystemDLL("advapi32.dll")
	procGetAclInformation = modAdvapi32.NewProc("GetAclInformation")
	procGetAce            = modAdvapi32.NewProc("GetAce")
)

type aclSizeInformation struct {
	AceCount      uint32
	AclBytesInUse uint32
	AclBytesFree  uint32
}

type aceHeader struct {
	AceType  byte
	AceFlags byte
	AceSize  uint16
}

type accessAllowedAce struct {
	Header   aceHeader
	Mask     windows.ACCESS_MASK
	SidStart uint32
}

const (
	aclSizeInformationClass = 2
	accessAllowedAceType    = 0
)

// ACLResult reports what AppContainer ACL adjustments were applied (or planned).
type ACLResult struct {
	Path      string   `json:"path"`
	AddedSIDs []string `json:"added_sids,omitempty"`
	AlreadyOK bool     `json:"already_ok"`
}

// EnsureAppContainerACL ensures that ALL APPLICATION PACKAGES (S-1-15-2-1) has
// Read & Execute access on path so UWP / AppContainer processes can load the
// TIP DLL.
func EnsureAppContainerACL(path string, dryRun bool) (*ACLResult, error) {
	sd, err := windows.GetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return nil, fmt.Errorf("read DACL for %q: %w", path, err)
	}

	dacl, defaulted, err := sd.DACL()
	if err != nil {
		return nil, fmt.Errorf("extract DACL for %q: %w", path, err)
	}
	_ = defaulted

	targetSIDs := []string{
		AllApplicationPackagesSID,
	}

	var entries []windows.EXPLICIT_ACCESS
	var missing []string

	for _, sidStr := range targetSIDs {
		sid, err := windows.StringToSid(sidStr)
		if err != nil {
			return nil, fmt.Errorf("parse SID %s: %w", sidStr, err)
		}
		if daclHasAllowMask(dacl, sid, appContainerRXMask) {
			continue
		}
		missing = append(missing, sidStr)
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: appContainerRXMask,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		})
	}

	if len(missing) == 0 {
		return &ACLResult{Path: path, AlreadyOK: true}, nil
	}
	if dryRun {
		return &ACLResult{Path: path, AddedSIDs: missing, AlreadyOK: false}, nil
	}

	newDACL, err := windows.ACLFromEntries(entries, dacl)
	if err != nil {
		return nil, fmt.Errorf("build updated DACL for %q: %w", path, err)
	}

	if err := windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION,
		nil,
		nil,
		newDACL,
		nil,
	); err != nil {
		return nil, fmt.Errorf("apply updated DACL to %q: %w", path, err)
	}

	return &ACLResult{
		Path:      path,
		AddedSIDs: missing,
		AlreadyOK: false,
	}, nil
}

func daclHasAllowMask(dacl *windows.ACL, targetSID *windows.SID, required windows.ACCESS_MASK) bool {
	if dacl == nil {
		// A nil DACL grants full access to everyone.
		return true
	}

	var sizeInfo aclSizeInformation
	r1, _, _ := procGetAclInformation.Call(
		uintptr(unsafe.Pointer(dacl)),
		uintptr(unsafe.Pointer(&sizeInfo)),
		unsafe.Sizeof(sizeInfo),
		aclSizeInformationClass,
	)
	if r1 == 0 {
		return false
	}

	for i := uint32(0); i < sizeInfo.AceCount; i++ {
		var acePtr unsafe.Pointer
		r, _, _ := procGetAce.Call(
			uintptr(unsafe.Pointer(dacl)),
			uintptr(i),
			uintptr(unsafe.Pointer(&acePtr)),
		)
		if r == 0 || acePtr == nil {
			continue
		}
		hdr := (*aceHeader)(acePtr)
		if hdr.AceType != accessAllowedAceType {
			continue
		}
		ace := (*accessAllowedAce)(acePtr)
		aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if aceSID.Equals(targetSID) {
			if (ace.Mask&required) == required || (ace.Mask&windows.GENERIC_ALL) != 0 {
				return true
			}
		}
	}
	return false
}
