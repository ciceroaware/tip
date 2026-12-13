// SPDX-License-Identifier: MIT

// Package win32 provides thin, safe Go wrappers around Windows TSF, Registry,
// Security ACL, Restart Manager, DLL deployment, and UAC elevation APIs.
package win32

import (
	"fmt"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modMsctf    = windows.NewLazySystemDLL("msctf.dll")
	modOleaut32 = windows.NewLazySystemDLL("oleaut32.dll")

	procTFCreateInputProcessorProfiles = modMsctf.NewProc("TF_CreateInputProcessorProfiles")
	procTFCreateCategoryMgr            = modMsctf.NewProc("TF_CreateCategoryMgr")
	procSysStringLen                   = modOleaut32.NewProc("SysStringLen")
	procSysFreeString                  = modOleaut32.NewProc("SysFreeString")
)

var (
	iidITfInputProcessorProfileMgr = windows.GUID{
		Data1: 0x71C6E74C,
		Data2: 0x0F28,
		Data3: 0x11D8,
		Data4: [8]byte{0xA8, 0x2A, 0x00, 0x06, 0x5B, 0x84, 0x43, 0x5C},
	}
)

const (
	// TF_PROFILETYPE values from msctf.h.
	TFProfileTypeInputProcessor uint32 = 0x0001
	TFProfileTypeKeyboardLayout uint32 = 0x0002

	// TF_IPP_FLAG values from msctf.h.
	TFIppFlagActive      uint32 = 0x00000001
	TFIppFlagEnabled     uint32 = 0x00000002
	TFIppFlagSubstituted uint32 = 0x00000004

	// TF_IPP_CAPS values from msctf.h.
	TFIppCapsDisableOnTransitory uint32 = 0x00000001
	TFIppCapsSecureModeSupport   uint32 = 0x00000002
	TFIppCapsUIElementEnabled    uint32 = 0x00000004
	TFIppCapsComlessSupport      uint32 = 0x00000008
	TFIppCapsWow16Support        uint32 = 0x00000010
	TFIppCapsImmersiveSupport    uint32 = 0x00010000
	TFIppCapsSystraySupport      uint32 = 0x00020000

	// TF_RP flags from msctf.h.
	TFRPHiddenInSettingUI uint32 = 0x00000002

	// TF_URP flags from msctf.h.
	TFURPAllProfiles uint32 = 0x00000002

	sOK    = 0
	sFalse = 1
)

// TFInputProcessorProfile mirrors TF_INPUTPROCESSORPROFILE from msctf.h.
type TFInputProcessorProfile struct {
	ProfileType   uint32
	LangID        uint16
	_             uint16 // explicit alignment padding matching C ABI
	CLSID         windows.GUID
	GUIDProfile   windows.GUID
	CatID         windows.GUID
	HKLSubstitute uintptr
	Caps          uint32
	HKL           uintptr
	Flags         uint32
}

// Raw COM vtable structs verified against Windows SDK msctf.h.

type iTfInputProcessorProfiles struct {
	vtbl *iTfInputProcessorProfilesVtbl
}

type iTfInputProcessorProfilesVtbl struct {
	QueryInterface                 uintptr // 0
	AddRef                         uintptr // 1
	Release                        uintptr // 2
	Register                       uintptr // 3
	Unregister                     uintptr // 4
	AddLanguageProfile             uintptr // 5
	RemoveLanguageProfile          uintptr // 6
	EnumInputProcessorInfo         uintptr // 7
	GetDefaultLanguageProfile      uintptr // 8
	SetDefaultLanguageProfile      uintptr // 9
	ActivateLanguageProfile        uintptr // 10
	GetActiveLanguageProfile       uintptr // 11
	GetLanguageProfileDescription  uintptr // 12
	GetCurrentLanguage             uintptr // 13
	ChangeCurrentLanguage          uintptr // 14
	GetLanguageList                uintptr // 15
	EnumLanguageProfiles           uintptr // 16
	EnableLanguageProfile          uintptr // 17
	IsEnabledLanguageProfile       uintptr // 18
	EnableLanguageProfileByDefault uintptr // 19
	SubstituteKeyboardLayout       uintptr // 20
}

type iTfInputProcessorProfileMgr struct {
	vtbl *iTfInputProcessorProfileMgrVtbl
}

type iTfInputProcessorProfileMgrVtbl struct {
	QueryInterface        uintptr // 0
	AddRef                uintptr // 1
	Release               uintptr // 2
	ActivateProfile       uintptr // 3
	DeactivateProfile     uintptr // 4
	GetProfile            uintptr // 5
	EnumProfiles          uintptr // 6
	ReleaseInputProcessor uintptr // 7
	RegisterProfile       uintptr // 8
	UnregisterProfile     uintptr // 9
	GetActiveProfile      uintptr // 10
}

type iEnumTfInputProcessorProfiles struct {
	vtbl *iEnumTfInputProcessorProfilesVtbl
}

type iEnumTfInputProcessorProfilesVtbl struct {
	QueryInterface uintptr // 0
	AddRef         uintptr // 1
	Release        uintptr // 2
	Clone          uintptr // 3
	Next           uintptr // 4
	Reset          uintptr // 5
	Skip           uintptr // 6
}

type iTfCategoryMgr struct {
	vtbl *iTfCategoryMgrVtbl
}

type iTfCategoryMgrVtbl struct {
	QueryInterface            uintptr // 0
	AddRef                    uintptr // 1
	Release                   uintptr // 2
	RegisterCategory          uintptr // 3
	UnregisterCategory        uintptr // 4
	EnumCategoriesInItem      uintptr // 5
	EnumItemsInCategory       uintptr // 6
	FindClosestCategory       uintptr // 7
	RegisterGUIDDescription   uintptr // 8
	UnregisterGUIDDescription uintptr // 9
	GetGUIDDescription        uintptr // 10
	RegisterGUIDDWORD         uintptr // 11
	UnregisterGUIDDWORD       uintptr // 12
	GetGUIDDWORD              uintptr // 13
	RegisterGUID              uintptr // 14
}

type iEnumGUID struct {
	vtbl *iEnumGUIDVtbl
}

type iEnumGUIDVtbl struct {
	QueryInterface uintptr // 0
	AddRef         uintptr // 1
	Release        uintptr // 2
	Next           uintptr // 3
	Skip           uintptr // 4
	Reset          uintptr // 5
	Clone          uintptr // 6
}

// RegisterProfileParams describes a TSF language profile to register.
type RegisterProfileParams struct {
	GUID              windows.GUID
	LangID            uint16
	Description       string
	IconFile          string
	IconIndex         uint32
	SubstituteHKL     uintptr
	PreferredLayout   uint32
	EnabledByDefault  bool
	HiddenInSettingUI bool
}

// ProfileKey uniquely identifies a registered TSF language profile.
type ProfileKey struct {
	LangID uint16
	GUID   windows.GUID
}

// TSFProfileInfo represents an enumerated TSF profile returned by ListProfiles.
type TSFProfileInfo struct {
	ProfileType   uint32
	LangID        uint16
	CLSID         windows.GUID
	GUIDProfile   windows.GUID
	CatID         windows.GUID
	HKLSubstitute uintptr
	HKL           uintptr
	Caps          uint32
	Flags         uint32
	Description   string
	Categories    []windows.GUID
}

func hresultError(op string, hr uintptr) error {
	code := int32(hr)
	if code >= 0 {
		return nil
	}
	return fmt.Errorf("%s failed: HRESULT 0x%08X", op, uint32(code))
}

func createInputProcessorProfiles() (*iTfInputProcessorProfiles, error) {
	if err := procTFCreateInputProcessorProfiles.Find(); err != nil {
		return nil, fmt.Errorf("load TF_CreateInputProcessorProfiles: %w", err)
	}
	var ptr *iTfInputProcessorProfiles
	hr, _, _ := procTFCreateInputProcessorProfiles.Call(uintptr(unsafe.Pointer(&ptr)))
	if err := hresultError("TF_CreateInputProcessorProfiles", hr); err != nil {
		return nil, err
	}
	if ptr == nil {
		return nil, fmt.Errorf("TF_CreateInputProcessorProfiles returned nil")
	}
	return ptr, nil
}

func createCategoryMgr() (*iTfCategoryMgr, error) {
	if err := procTFCreateCategoryMgr.Find(); err != nil {
		return nil, fmt.Errorf("load TF_CreateCategoryMgr: %w", err)
	}
	var ptr *iTfCategoryMgr
	hr, _, _ := procTFCreateCategoryMgr.Call(uintptr(unsafe.Pointer(&ptr)))
	if err := hresultError("TF_CreateCategoryMgr", hr); err != nil {
		return nil, err
	}
	if ptr == nil {
		return nil, fmt.Errorf("TF_CreateCategoryMgr returned nil")
	}
	return ptr, nil
}

func (p *iTfInputProcessorProfiles) release() {
	if p != nil {
		syscall.SyscallN(p.vtbl.Release, uintptr(unsafe.Pointer(p)))
	}
}

func (p *iTfInputProcessorProfiles) queryProfileMgr() (*iTfInputProcessorProfileMgr, error) {
	var mgr *iTfInputProcessorProfileMgr
	hr, _, _ := syscall.SyscallN(
		p.vtbl.QueryInterface,
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&iidITfInputProcessorProfileMgr)),
		uintptr(unsafe.Pointer(&mgr)),
	)
	if err := hresultError("QueryInterface(ITfInputProcessorProfileMgr)", hr); err != nil {
		return nil, err
	}
	return mgr, nil
}

func (p *iTfInputProcessorProfiles) register(clsid *windows.GUID) error {
	hr, _, _ := syscall.SyscallN(
		p.vtbl.Register,
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(clsid)),
	)
	return hresultError("ITfInputProcessorProfiles::Register", hr)
}

func (p *iTfInputProcessorProfiles) unregister(clsid *windows.GUID) error {
	hr, _, _ := syscall.SyscallN(
		p.vtbl.Unregister,
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(clsid)),
	)
	return hresultError("ITfInputProcessorProfiles::Unregister", hr)
}

func (p *iTfInputProcessorProfiles) getLanguageProfileDescription(clsid *windows.GUID, langID uint16, guidProfile *windows.GUID) (string, error) {
	var bstr *uint16
	hr, _, _ := syscall.SyscallN(
		p.vtbl.GetLanguageProfileDescription,
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(clsid)),
		uintptr(langID),
		uintptr(unsafe.Pointer(guidProfile)),
		uintptr(unsafe.Pointer(&bstr)),
	)
	if err := hresultError("ITfInputProcessorProfiles::GetLanguageProfileDescription", hr); err != nil {
		return "", err
	}
	if bstr == nil {
		return "", nil
	}
	defer procSysFreeString.Call(uintptr(unsafe.Pointer(bstr)))
	n, _, _ := procSysStringLen.Call(uintptr(unsafe.Pointer(bstr)))
	if n == 0 {
		return "", nil
	}
	u16 := unsafe.Slice(bstr, int(n))
	return string(utf16.Decode(u16)), nil
}

func (m *iTfInputProcessorProfileMgr) release() {
	if m != nil {
		syscall.SyscallN(m.vtbl.Release, uintptr(unsafe.Pointer(m)))
	}
}

func (m *iTfInputProcessorProfileMgr) enumProfiles(langID uint16) (*iEnumTfInputProcessorProfiles, error) {
	var enum *iEnumTfInputProcessorProfiles
	hr, _, _ := syscall.SyscallN(
		m.vtbl.EnumProfiles,
		uintptr(unsafe.Pointer(m)),
		uintptr(langID),
		uintptr(unsafe.Pointer(&enum)),
	)
	if err := hresultError("ITfInputProcessorProfileMgr::EnumProfiles", hr); err != nil {
		return nil, err
	}
	return enum, nil
}

func (m *iTfInputProcessorProfileMgr) registerProfile(clsid *windows.GUID, prof RegisterProfileParams) error {
	descU16 := utf16.Encode([]rune(prof.Description))
	descBuf := append(descU16, 0)
	var descPtr uintptr
	if len(descU16) > 0 {
		descPtr = uintptr(unsafe.Pointer(&descBuf[0]))
	}

	var iconPtr uintptr
	var iconLen uintptr
	var iconBuf []uint16
	if prof.IconFile != "" {
		iconU16 := utf16.Encode([]rune(prof.IconFile))
		iconBuf = append(iconU16, 0)
		iconPtr = uintptr(unsafe.Pointer(&iconBuf[0]))
		iconLen = uintptr(len(iconU16))
	}

	var enabled uintptr
	if prof.EnabledByDefault {
		enabled = 1
	}
	var flags uintptr
	if prof.HiddenInSettingUI {
		flags |= uintptr(TFRPHiddenInSettingUI)
	}

	hr, _, _ := syscall.SyscallN(
		m.vtbl.RegisterProfile,
		uintptr(unsafe.Pointer(m)),
		uintptr(unsafe.Pointer(clsid)),
		uintptr(prof.LangID),
		uintptr(unsafe.Pointer(&prof.GUID)),
		descPtr,
		uintptr(len(descU16)),
		iconPtr,
		iconLen,
		uintptr(prof.IconIndex),
		prof.SubstituteHKL,
		uintptr(prof.PreferredLayout),
		enabled,
		flags,
	)
	runtime.KeepAlive(descBuf)
	runtime.KeepAlive(iconBuf)
	return hresultError("ITfInputProcessorProfileMgr::RegisterProfile", hr)
}

func (m *iTfInputProcessorProfileMgr) unregisterProfile(clsid *windows.GUID, langID uint16, guidProfile *windows.GUID, flags uint32) error {
	hr, _, _ := syscall.SyscallN(
		m.vtbl.UnregisterProfile,
		uintptr(unsafe.Pointer(m)),
		uintptr(unsafe.Pointer(clsid)),
		uintptr(langID),
		uintptr(unsafe.Pointer(guidProfile)),
		uintptr(flags),
	)
	return hresultError("ITfInputProcessorProfileMgr::UnregisterProfile", hr)
}

func (e *iEnumTfInputProcessorProfiles) release() {
	if e != nil {
		syscall.SyscallN(e.vtbl.Release, uintptr(unsafe.Pointer(e)))
	}
}

func (e *iEnumTfInputProcessorProfiles) next() (TFInputProcessorProfile, bool, error) {
	var prof TFInputProcessorProfile
	var fetched uint32
	hr, _, _ := syscall.SyscallN(
		e.vtbl.Next,
		uintptr(unsafe.Pointer(e)),
		1,
		uintptr(unsafe.Pointer(&prof)),
		uintptr(unsafe.Pointer(&fetched)),
	)
	code := int32(hr)
	if code < 0 {
		return TFInputProcessorProfile{}, false, hresultError("IEnumTfInputProcessorProfiles::Next", hr)
	}
	if code == sFalse || fetched == 0 {
		return TFInputProcessorProfile{}, false, nil
	}
	return prof, true, nil
}

func (c *iTfCategoryMgr) release() {
	if c != nil {
		syscall.SyscallN(c.vtbl.Release, uintptr(unsafe.Pointer(c)))
	}
}

func (c *iTfCategoryMgr) registerCategory(clsid *windows.GUID, catID *windows.GUID, guid *windows.GUID) error {
	hr, _, _ := syscall.SyscallN(
		c.vtbl.RegisterCategory,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(clsid)),
		uintptr(unsafe.Pointer(catID)),
		uintptr(unsafe.Pointer(guid)),
	)
	return hresultError("ITfCategoryMgr::RegisterCategory", hr)
}

func (c *iTfCategoryMgr) unregisterCategory(clsid *windows.GUID, catID *windows.GUID, guid *windows.GUID) error {
	hr, _, _ := syscall.SyscallN(
		c.vtbl.UnregisterCategory,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(clsid)),
		uintptr(unsafe.Pointer(catID)),
		uintptr(unsafe.Pointer(guid)),
	)
	return hresultError("ITfCategoryMgr::UnregisterCategory", hr)
}

func (c *iTfCategoryMgr) enumCategoriesInItem(guid *windows.GUID) ([]windows.GUID, error) {
	var enum *iEnumGUID
	hr, _, _ := syscall.SyscallN(
		c.vtbl.EnumCategoriesInItem,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(guid)),
		uintptr(unsafe.Pointer(&enum)),
	)
	if err := hresultError("ITfCategoryMgr::EnumCategoriesInItem", hr); err != nil {
		return nil, err
	}
	if enum == nil {
		return nil, nil
	}
	defer enum.release()

	var result []windows.GUID
	for {
		var g windows.GUID
		var fetched uint32
		nhr, _, _ := syscall.SyscallN(
			enum.vtbl.Next,
			uintptr(unsafe.Pointer(enum)),
			1,
			uintptr(unsafe.Pointer(&g)),
			uintptr(unsafe.Pointer(&fetched)),
		)
		code := int32(nhr)
		if code < 0 {
			return nil, hresultError("IEnumGUID::Next", nhr)
		}
		if code == sFalse || fetched == 0 {
			break
		}
		result = append(result, g)
	}
	return result, nil
}

func (e *iEnumGUID) release() {
	if e != nil {
		syscall.SyscallN(e.vtbl.Release, uintptr(unsafe.Pointer(e)))
	}
}

// RegisterTIP registers the TIP CLSID, its language profiles, and its categories
// via COM-less TSF APIs.
func RegisterTIP(clsid windows.GUID, profiles []RegisterProfileParams, categories []windows.GUID) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ipp, err := createInputProcessorProfiles()
	if err != nil {
		return err
	}
	defer ipp.release()

	mgr, err := ipp.queryProfileMgr()
	if err != nil {
		return err
	}
	defer mgr.release()

	if err := ipp.register(&clsid); err != nil {
		return err
	}

	for i, prof := range profiles {
		if err := mgr.registerProfile(&clsid, prof); err != nil {
			return fmt.Errorf("register profile[%d] (%s): %w", i, prof.GUID.String(), err)
		}
	}

	if len(categories) > 0 {
		catMgr, err := createCategoryMgr()
		if err != nil {
			return err
		}
		defer catMgr.release()

		for _, cat := range categories {
			c := cat
			if err := catMgr.registerCategory(&clsid, &c, &clsid); err != nil {
				return fmt.Errorf("register category %s: %w", c.String(), err)
			}
		}
	}

	return nil
}

// UnregisterTIP unregisters categories, language profiles, and the TIP CLSID.
// If profiles or categories are empty, currently registered entries for clsid
// are discovered automatically and removed.
func UnregisterTIP(clsid windows.GUID, profiles []ProfileKey, categories []windows.GUID) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	catMgr, err := createCategoryMgr()
	if err != nil {
		return err
	}
	defer catMgr.release()

	if len(categories) == 0 {
		if discovered, err := catMgr.enumCategoriesInItem(&clsid); err == nil {
			categories = discovered
		}
	}
	for _, cat := range categories {
		c := cat
		_ = catMgr.unregisterCategory(&clsid, &c, &clsid)
	}

	ipp, err := createInputProcessorProfiles()
	if err != nil {
		return err
	}
	defer ipp.release()

	mgr, err := ipp.queryProfileMgr()
	if err != nil {
		return err
	}
	defer mgr.release()

	if len(profiles) == 0 {
		if enum, err := mgr.enumProfiles(0); err == nil && enum != nil {
			for {
				p, ok, nextErr := enum.next()
				if nextErr != nil || !ok {
					break
				}
				if p.ProfileType == TFProfileTypeInputProcessor && p.CLSID == clsid {
					profiles = append(profiles, ProfileKey{
						LangID: p.LangID,
						GUID:   p.GUIDProfile,
					})
				}
			}
			enum.release()
		}
	}

	for _, pk := range profiles {
		g := pk.GUID
		_ = mgr.unregisterProfile(&clsid, pk.LangID, &g, 0)
	}

	// Best-effort unregister of the TIP root key; returns error only if unexpected.
	if err := ipp.unregister(&clsid); err != nil {
		// If the TIP was already unregistered, some Windows versions return E_FAIL.
		// Treat as non-fatal only when no profiles were found.
		if len(profiles) > 0 {
			return err
		}
	}

	return nil
}

// ListProfiles enumerates registered TSF profiles (langID == 0 lists all languages).
func ListProfiles(langID uint16, includeKeyboardLayouts bool) ([]TSFProfileInfo, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ipp, err := createInputProcessorProfiles()
	if err != nil {
		return nil, err
	}
	defer ipp.release()

	mgr, err := ipp.queryProfileMgr()
	if err != nil {
		return nil, err
	}
	defer mgr.release()

	catMgr, err := createCategoryMgr()
	if err != nil {
		return nil, err
	}
	defer catMgr.release()

	enum, err := mgr.enumProfiles(langID)
	if err != nil {
		return nil, err
	}
	if enum == nil {
		return nil, nil
	}
	defer enum.release()

	catCache := make(map[windows.GUID][]windows.GUID)
	var out []TSFProfileInfo

	for {
		p, ok, err := enum.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if !includeKeyboardLayouts && p.ProfileType != TFProfileTypeInputProcessor {
			continue
		}

		info := TSFProfileInfo{
			ProfileType:   p.ProfileType,
			LangID:        p.LangID,
			CLSID:         p.CLSID,
			GUIDProfile:   p.GUIDProfile,
			CatID:         p.CatID,
			HKLSubstitute: p.HKLSubstitute,
			HKL:           p.HKL,
			Caps:          p.Caps,
			Flags:         p.Flags,
		}

		if p.ProfileType == TFProfileTypeInputProcessor {
			clsid := p.CLSID
			guid := p.GUIDProfile
			if desc, err := ipp.getLanguageProfileDescription(&clsid, p.LangID, &guid); err == nil {
				info.Description = desc
			}
			cats, cached := catCache[clsid]
			if !cached {
				if discovered, err := catMgr.enumCategoriesInItem(&clsid); err == nil {
					cats = discovered
				}
				catCache[clsid] = cats
			}
			info.Categories = cats
		}

		out = append(out, info)
	}

	return out, nil
}
